package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ─── INSTALL HELPER FOR THE WRM SSH CA ───────────────
//
// The helper logs in with the connection's current credentials (through its
// jump hosts), writes /etc/ssh/wrm_user_ca.pub and the sshd drop-in
// /etc/ssh/sshd_config.d/50-wrm-ca.conf (or a marked block in sshd_config when
// there is no Include), runs sshd -t and only then reloads sshd. On any failure
// it restores the previous files.

var (
	sshCAInstallDir = "/etc/ssh"

	// Test seams: a fake SSH host runs a POSIX sh on the test machine, so the
	// tests point these at a temporary directory and a simulated sshd.
	sshCAInstallPrivilege  = `if [ "$(id -u)" = 0 ]; then SU=; elif command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then SU="sudo -n"; else echo "WRM_CA_NEED_ROOT: root or passwordless sudo is needed to write the sshd configuration" >&2; exit 1; fi`
	sshCAInstallSSHDTest   = `if command -v sshd >/dev/null 2>&1; then sshd -t; elif [ -x /usr/sbin/sshd ]; then /usr/sbin/sshd -t; elif [ -x /usr/local/sbin/sshd ]; then /usr/local/sbin/sshd -t; else echo "sshd binary not found" >&2; exit 127; fi`
	sshCAInstallSSHDReload = `if command -v systemctl >/dev/null 2>&1; then systemctl reload sshd 2>/dev/null || systemctl reload ssh 2>/dev/null || systemctl reload openssh-server; elif command -v service >/dev/null 2>&1; then service ssh reload 2>/dev/null || service sshd reload 2>/dev/null; elif command -v rc-service >/dev/null 2>&1; then rc-service sshd reload; else echo "no ssh service manager found" >&2; exit 1; fi`
)

func sshCAInstallPaths() (root, pub, dropinDir, dropin, cfg string) {
	root = strings.TrimRight(strings.TrimSpace(sshCAInstallDir), "/")
	if root == "" {
		root = "/etc/ssh"
	}
	pub = root + "/wrm_user_ca.pub"
	dropinDir = root + "/sshd_config.d"
	dropin = dropinDir + "/50-wrm-ca.conf"
	cfg = root + "/sshd_config"
	return
}

func sshCATrustedFingerprints() []string {
	keys, err := loadSSHCAKeys()
	if err != nil {
		return nil
	}
	out := []string{}
	for _, k := range keys {
		if k.State == sshCAStateActive || k.State == sshCAStateTrusted {
			out = append(out, k.Fingerprint)
		}
	}
	return out
}

type sshCAInstallResult struct {
	OK        bool     `json:"ok"`
	ConnID    int      `json:"conn_id"`
	Conn      string   `json:"conn"`
	Mode      string   `json:"mode"`
	Message   string   `json:"message"`
	Output    string   `json:"output,omitempty"`
	Commands  []string `json:"commands,omitempty"`
	PublicKey string   `json:"trusted_keys,omitempty"`
}

func sshCAInstallPlan(connID int) (sshCAInstallResult, error) {
	c, err := loadConnectionRaw(connID)
	if err != nil {
		return sshCAInstallResult{}, err
	}
	if !isSSHProtocol(c) {
		return sshCAInstallResult{}, errors.New("the WRM SSH CA works with SSH and SFTP connections")
	}
	keys, err := loadSSHCAKeys()
	if err != nil {
		return sshCAInstallResult{}, err
	}
	active := false
	for _, k := range keys {
		if k.State == sshCAStateActive {
			active = true
			break
		}
	}
	if !active {
		return sshCAInstallResult{}, errors.New("create a WRM SSH CA key first")
	}
	trusted, err := sshCATrustedKeysText()
	if err != nil {
		return sshCAInstallResult{}, err
	}
	_, pub, _, dropin, cfg := sshCAInstallPaths()
	keysText := strings.TrimRight(trusted, "\n")
	commands := []string{
		"sudo tee " + pub + " <<'WRM_CA_PUB'\n" + keysText + "\nWRM_CA_PUB",
		"sudo tee " + dropin + " <<'WRM_CA_CONF'\n# Managed by WRM SSH certificate authority\nTrustedUserCAKeys " + pub + "\nWRM_CA_CONF",
		"# when " + cfg + " has no Include line for sshd_config.d, WRM appends this marked block instead:",
		"# BEGIN WRM SSH CA\nTrustedUserCAKeys " + pub + "\n# END WRM SSH CA",
		"sudo sshd -t",
		"sudo systemctl reload sshd   # or: sudo service ssh reload",
	}
	return sshCAInstallResult{
		OK: true, ConnID: c.ID, Conn: c.Name, Mode: "preview",
		Message:   "WRM writes the trusted CA keys, the sshd drop-in (or the marked sshd_config block), checks sshd -t and only then reloads sshd; on failure it restores the previous files.",
		Commands:  commands,
		PublicKey: keysText,
	}, nil
}

func sshCAInstallScript() string {
	_, pub, dir, dropin, cfg := sshCAInstallPaths()
	var b strings.Builder
	fmt.Fprintf(&b, `set -u
PUB=%s
INC=%s
DIR=%s
CFG=%s
SSHD_TEST_CMD=%s
SSHD_RELOAD_CMD=%s
%s
TMP=$(mktemp -d 2>/dev/null || mktemp -d -t wrm-ca) || { echo "WRM_CA_TEMP_FAILED" >&2; exit 1; }
cleanup() { rm -rf "$TMP"; }
trap cleanup EXIT
HAD_PUB=0; HAD_INC=0; HAD_CFG=0
if $SU test -f "$PUB" 2>/dev/null; then
  $SU cat "$PUB" > "$TMP/pub" 2>/dev/null || { echo "WRM_CA_BACKUP_FAILED" >&2; exit 1; }
  HAD_PUB=1
fi
if $SU test -f "$INC" 2>/dev/null; then
  $SU cat "$INC" > "$TMP/inc" 2>/dev/null || { echo "WRM_CA_BACKUP_FAILED" >&2; exit 1; }
  HAD_INC=1
fi
if $SU test -f "$CFG" 2>/dev/null; then
  $SU cat "$CFG" > "$TMP/cfg" 2>/dev/null || { echo "WRM_CA_BACKUP_FAILED" >&2; exit 1; }
  HAD_CFG=1
fi
MODE=block
if $SU test -f "$CFG" 2>/dev/null && $SU grep -Eq '^[[:space:]]*Include[[:space:]]+[^#]*sshd_config\.d' "$CFG" 2>/dev/null; then
  MODE=dropin
fi
restore() {
  if [ "$HAD_PUB" = 1 ]; then $SU tee "$PUB" >/dev/null < "$TMP/pub" 2>/dev/null || true; else $SU rm -f "$PUB" 2>/dev/null || true; fi
  if [ "$MODE" = "dropin" ]; then
    if [ "$HAD_INC" = 1 ]; then $SU tee "$INC" >/dev/null < "$TMP/inc" 2>/dev/null || true; else $SU rm -f "$INC" 2>/dev/null || true; fi
  else
    if [ "$HAD_CFG" = 1 ]; then $SU tee "$CFG" >/dev/null < "$TMP/cfg" 2>/dev/null || true; else $SU rm -f "$CFG" 2>/dev/null || true; fi
  fi
}
cat > "$TMP/pub.new" || { echo "WRM_CA_STDIN_FAILED" >&2; exit 1; }
[ -s "$TMP/pub.new" ] || { echo "WRM_CA_EMPTY_KEYS" >&2; exit 1; }
$SU mkdir -p "$(dirname "$PUB")" || { echo "WRM_CA_MKDIR_FAILED" >&2; exit 1; }
if [ "$MODE" = "dropin" ]; then
  $SU mkdir -p "$DIR" || { echo "WRM_CA_MKDIR_FAILED" >&2; exit 1; }
fi
if ! $SU tee "$PUB" >/dev/null < "$TMP/pub.new"; then
  restore
  echo "WRM_CA_WRITE_FAILED: $PUB" >&2
  exit 1
fi
if [ "$MODE" = "dropin" ]; then
  printf '# Managed by WRM SSH certificate authority\nTrustedUserCAKeys %%s\n' "$PUB" > "$TMP/inc.new"
  if ! $SU tee "$INC" >/dev/null < "$TMP/inc.new"; then
    restore
    echo "WRM_CA_WRITE_FAILED: $INC" >&2
    exit 1
  fi
else
  if ! $SU grep -q '# BEGIN WRM SSH CA' "$CFG" 2>/dev/null; then
    if $SU test -f "$CFG" 2>/dev/null; then
      $SU cat "$CFG" > "$TMP/cfg.new" 2>/dev/null || : > "$TMP/cfg.new"
    else
      : > "$TMP/cfg.new"
    fi
    if [ -s "$TMP/cfg.new" ] && [ -n "$(tail -c 1 "$TMP/cfg.new")" ]; then
      printf '\n' >> "$TMP/cfg.new"
    fi
    printf '# BEGIN WRM SSH CA\nTrustedUserCAKeys %%s\n# END WRM SSH CA\n' "$PUB" >> "$TMP/cfg.new"
    if ! $SU tee "$CFG" >/dev/null < "$TMP/cfg.new"; then
      restore
      echo "WRM_CA_WRITE_FAILED: $CFG" >&2
      exit 1
    fi
  fi
fi
if ! out=$($SU sh -c "$SSHD_TEST_CMD" 2>&1); then
  restore
  echo "WRM_CA_SSHD_TEST_FAILED: $out" >&2
  exit 1
fi
if ! out=$($SU sh -c "$SSHD_RELOAD_CMD" 2>&1); then
  restore
  echo "WRM_CA_SSHD_RELOAD_FAILED: $out" >&2
  exit 1
fi
echo "WRM_CA_INSTALLED $MODE"
`, shellQuote(pub), shellQuote(dropin), shellQuote(dir), shellQuote(cfg),
		shellQuote(sshCAInstallSSHDTest), shellQuote(sshCAInstallSSHDReload), sshCAInstallPrivilege)
	return b.String()
}

func sshCAInstallOnConnection(connID int, actor *sshCAActor) (sshCAInstallResult, error) {
	c, err := loadConnection(connID)
	if err != nil {
		return sshCAInstallResult{}, errors.New("connection not found")
	}
	if !isSSHProtocol(c) {
		return sshCAInstallResult{}, errors.New("the WRM SSH CA works with SSH and SFTP connections")
	}
	trusted, err := sshCATrustedKeysText()
	if err != nil {
		return sshCAInstallResult{}, err
	}
	if strings.TrimSpace(trusted) == "" {
		return sshCAInstallResult{}, errors.New("create a WRM SSH CA key first")
	}
	c.caActor, c.by = actor, &liveAccess{UserID: actor.UserID} // an administrator, also on connections of others
	cl, err := dialSSH(c, nil)
	if err != nil {
		return sshCAInstallResult{}, err
	}
	defer cl.Close()
	out, err := runRemoteScript(cl, sshCAInstallScript(), trusted, 2*time.Minute)
	if err != nil {
		return sshCAInstallResult{}, err
	}
	mode := "configured"
	switch {
	case strings.Contains(out, "WRM_CA_INSTALLED dropin"):
		mode = "drop-in"
	case strings.Contains(out, "WRM_CA_INSTALLED block"):
		mode = "block"
	}
	return sshCAInstallResult{
		OK: true, ConnID: c.ID, Conn: c.Name, Mode: mode,
		Message: "The WRM SSH CA is trusted by sshd on this server",
		Output:  truncateStr(strings.TrimSpace(out), 1000),
	}, nil
}

// sshCATestLogin connects once with auth method WRM_CA before the connection is switched.
func sshCATestLogin(connID int, actor *sshCAActor) error {
	c, err := loadConnectionRaw(connID)
	if err != nil {
		return errors.New("connection not found")
	}
	if !isSSHProtocol(c) {
		return errors.New("the WRM SSH CA works with SSH and SFTP connections")
	}
	c.AuthMethod = "WRM_CA"
	c.Password, c.PrivateKey, c.KeyPath = "", "", ""
	c.KeyID, c.CredentialID = nil, nil
	c.authErr, c.keyCert, c.usedKeyID, c.usedCredID = "", "", 0, 0
	c.caActor, c.by = actor, &liveAccess{UserID: actor.UserID} // an administrator, also on connections of others
	cl, err := dialSSH(c, nil)
	if err != nil {
		return err
	}
	cl.Close()
	return nil
}

func sshCAInstallAPI(w http.ResponseWriter, r *http.Request, adminID int) {
	switch r.Method {
	case http.MethodGet:
		raw := strings.TrimSpace(r.URL.Query().Get("conn_id"))
		if raw == "" {
			raw = strings.TrimSpace(r.URL.Query().Get("id"))
		}
		connID, _ := strconv.Atoi(raw)
		if connID <= 0 {
			jsonError(w, "conn_id is required", 400)
			return
		}
		plan, err := sshCAInstallPlan(connID)
		if err != nil {
			code := 400
			if _, lerr := loadConnectionRaw(connID); lerr != nil {
				code = 404
			}
			jsonError(w, err.Error(), code)
			return
		}
		jsonOK(w, plan)
	case http.MethodPost:
		if !requireStepUp(w, r, "ssh_ca_install") {
			return
		}
		var in struct {
			ConnID int `json:"conn_id"`
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.ConnID <= 0 {
			jsonError(w, "conn_id is required", 400)
			return
		}
		c, err := loadConnectionRaw(in.ConnID)
		if err != nil {
			jsonError(w, "Connection not found", 404)
			return
		}
		if _, ok := jitRequire(w, r, adminID, c.ID, "ssh_ca"); !ok {
			return
		}
		actor := sshCAActorForUser(adminID, sshCAAuthSessionID(r))
		res, err := sshCAInstallOnConnection(in.ConnID, actor)
		if err != nil {
			auditLog(r, adminID, "ssh_ca.install_failed", c.Name, map[string]interface{}{
				"conn_id": c.ID, "error": truncateStr(err.Error(), 300)})
			jsonError(w, "Install failed: "+err.Error(), 502)
			return
		}
		auditLog(r, adminID, "ssh_ca.install", c.Name, map[string]interface{}{
			"conn_id": c.ID, "mode": res.Mode, "ca_fingerprints": sshCATrustedFingerprints()})
		jsonOK(w, res)
	default:
		jsonError(w, "Method not allowed", 405)
	}
}
