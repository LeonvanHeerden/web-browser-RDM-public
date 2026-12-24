package main

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// ─── SECURITY POSTURE ────────────────────────────────
//
// Admin → Security grades this installation against the chosen level: one check per item,
// ok / warn / bad (or info), with the value found and what the level requires. The browser
// adds the explanation and the exact fix in the user's language, and exports the same data as
// a report for auditors (JSON, or printed to PDF).

type postureCheck struct {
	ID        string             `json:"id"`
	Kind      string             `json:"kind"` // rule (a level setting) or check
	Status    string             `json:"status"`
	Value     string             `json:"value,omitempty"`
	Required  string             `json:"required,omitempty"`
	Env       string             `json:"env,omitempty"`
	Count     int                `json:"count,omitempty"`
	Recommend bool               `json:"recommended,omitempty"` // Required is only a recommendation at this level
	Deviation *securityDeviation `json:"deviation,omitempty"`
}

func securityPosture(r *http.Request) map[string]interface{} {
	level := securityLevel()
	li := levelIndex(level)
	strict := li > 0 // Business or Enterprise: missing protections are errors, not hints
	bad := func(ok bool) string {
		if ok {
			return "ok"
		}
		if strict {
			return "bad"
		}
		return "warn"
	}
	devs := securityDeviations()
	checks := []postureCheck{}

	// HTTPS for this browser. Plain HTTP is a critical finding at every level.
	tr := "http"
	if isHTTPS(r) {
		tr = "https"
	} else if requestFromLoopback(r) {
		tr = "localhost"
	}
	checks = append(checks, postureCheck{ID: "transport", Kind: "check", Status: map[bool]string{true: "ok", false: "bad"}[tr != "http"], Value: tr})
	// Plain HTTP on a non-loopback listener, with a one-click self-signed HTTPS fix.
	tlsVal, tlsStatus := "https", "ok"
	if !tlsConfigured() {
		tlsVal = "loopback"
		if listenerNeedsHTTPS() {
			tlsVal, tlsStatus = "http", "bad"
		}
	}
	checks = append(checks, postureCheck{ID: "https_listener", Kind: "check", Status: tlsStatus, Value: tlsVal})

	// Access model (v14.46.0): installation profile, optional personal share
	// listener and server access mode. access_mode is also a level rule below.
	profile := installProfile()
	checks = append(checks, postureCheck{ID: "install_profile", Kind: "check", Status: "ok", Value: profile})
	if profile == installProfilePersonal {
		sl := postureCheck{ID: "share_listener", Kind: "check", Status: "ok", Value: "off"}
		if a := shareListenAddr(); a != "" {
			if err := validateListenAddr(a); err != nil {
				sl.Status, sl.Value = "bad", "invalid"
			} else {
				sl.Value = a
			}
		}
		checks = append(checks, sl)
	}
	switch accessMode() {
	case accessModeAllowlist:
		ac := postureCheck{ID: "access_allowlist", Kind: "check", Status: "ok", Value: "ok"}
		nets, err := accessAllowlistNets()
		if err != nil {
			ac.Status, ac.Value = "bad", "invalid"
		} else if len(nets) == 0 {
			ac.Status, ac.Value = bad(false), "empty"
		}
		ac.Count = len(nets)
		checks = append(checks, ac)
	case accessModeProxy:
		pc := postureCheck{ID: "proxy_access", Kind: "check", Status: "ok", Value: "ready", Count: len(trustedProxyNets)}
		switch {
		case trustedProxyErr != nil:
			pc.Status, pc.Value = "bad", "invalid"
		case trustAnyProxy():
			pc.Status, pc.Value = "bad", "trust_any"
		case len(trustedProxyNets) == 0:
			pc.Status, pc.Value = "bad", "missing"
		}
		checks = append(checks, pc)
		cf := postureCheck{ID: "cf_access", Kind: "check", Status: "info", Value: "off"}
		cfg, err := cfAccessConfiguration()
		switch {
		case err != nil || cfg.incomplete:
			cf.Status, cf.Value = "bad", "incomplete"
		case cfg.enabled:
			cf.Status, cf.Value = "ok", "on"
		}
		checks = append(checks, cf)
	}

	// The level's settings.
	for _, rule := range levelRules {
		c := postureCheck{ID: rule.Key, Kind: "rule", Value: getSetting(rule.Key), Required: rule.Need[li]}
		if rule.Key == "access_mode" && !accessModeRuleApplies() {
			c.Required, c.Status = "", "info"
			checks = append(checks, c)
			continue
		}
		switch {
		case c.Required == "" && rule.Rec != "":
			c.Required, c.Recommend = rule.Rec, true
			c.Status = map[bool]string{true: "ok", false: "warn"}[levelMeets(rule.Key, c.Value, rule.Rec)]
		case c.Required == "":
			c.Status = "info"
		case levelMeets(rule.Key, c.Value, c.Required):
			c.Status = "ok"
		case settingLocked(rule.Key):
			c.Status = "bad"
			_, c.Env = settingEnv(rule.Key)
		default:
			c.Status = "bad"
			if d, ok := devs[rule.Key]; ok {
				d := d
				c.Status, c.Deviation = "warn", &d
			}
		}
		checks = append(checks, c)
	}

	// Two-factor authentication actually set up.
	var admins, adminsNo2FA, usersNo2FA int
	db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN `+noSecondFactorSQL()+` THEN 1 ELSE 0 END),0) FROM users WHERE disabled=0 AND is_admin=1`).Scan(&admins, &adminsNo2FA)
	db.QueryRow(`SELECT COUNT(*) FROM users WHERE disabled=0 AND ` + noSecondFactorSQL()).Scan(&usersNo2FA)
	checks = append(checks, postureCheck{ID: "admins_2fa", Kind: "check", Status: bad(adminsNo2FA == 0), Count: adminsNo2FA})
	if getSetting("require_2fa") == "all" || li > 0 {
		st := "ok"
		if usersNo2FA > 0 {
			st = "warn"
		}
		checks = append(checks, postureCheck{ID: "users_2fa", Kind: "check", Status: st, Count: usersNo2FA})
	}

	// WinRM connections that would send an NTLM answer to an unverified server.
	if settingBool("ai_windows") {
		n, domain := winrmInsecureConnections()
		st := "ok"
		if n > 0 {
			st = "warn"
		}
		if domain > 0 {
			st = "bad"
		}
		checks = append(checks, postureCheck{ID: "winrm_insecure", Kind: "check", Status: st, Count: n, Value: strconv.Itoa(domain)})
	}

	// RDP connections that send the password to whoever answers.
	rdp := postureCheck{ID: "rdp_any_cert", Kind: "check", Status: "ok", Count: rdpConnectionsUnchecked()}
	if rdp.Count > 0 {
		rdp.Status = map[bool]string{true: "warn", false: "info"}[li >= levelIndex("business")]
	}
	checks = append(checks, rdp)

	// Just-in-time access: on Business and Enterprise production-tagged connections should
	// be covered by an access rule (plan A1).
	if strict {
		n := jitProductionUncovered()
		st := "ok"
		if n > 0 {
			st = "warn"
		}
		checks = append(checks, postureCheck{ID: "jit_production", Kind: "check", Status: st, Count: n})
	}

	// WRM SSH certificate authority: with it enabled, SSH connections that still
	// log in with a static password or key are counted (a finding on Business and
	// Enterprise, a warning on Home).
	caCheck := postureCheck{ID: "ssh_static_secrets", Kind: "check", Status: "info", Value: "off"}
	if settingBool("ssh_ca_enabled") {
		var staticSSH int
		db.QueryRow(`SELECT COUNT(*) FROM connections WHERE UPPER(protocol) IN ('SSH','SFTP') AND UPPER(COALESCE(auth_method,'')) <> 'WRM_CA'`).Scan(&staticSSH)
		caCheck.Count = staticSSH
		caCheck.Value = strconv.Itoa(staticSSH)
		caCheck.Status = "ok"
		if staticSSH > 0 {
			caCheck.Status = bad(false)
		}
	}
	checks = append(checks, caCheck)

	// The key that encrypts stored secrets.
	checks = append(checks, encryptionKeyPosture(li))

	// The service data directory: writable by accounts other than the service and
	// administrators is a critical finding (plan P1).
	if systemServiceActive() {
		sc := postureCheck{ID: "service_data_dir", Kind: "check", Status: "ok"}
		if issue := serviceDataPermissionIssue(); issue != "" {
			sc.Status, sc.Value = "bad", issue
		}
		checks = append(checks, sc)
	}

	checks = append(checks, databasePosture(r.Context(), li)...)
	checks = append(checks, nodesPosture(strict)...)

	// Protected backups: fresh, not deletable, immutable, and proven to restore.
	checks = append(checks, backupPosture(strict, time.Now())...)
	checks = append(checks, recoveryPosture()...)
	checks = append(checks, fileStoragePosture(strict, time.Now())...)

	// Cross-origin requests.
	checks = append(checks, postureCheck{ID: "any_origin", Kind: "check", Status: map[bool]string{true: "bad", false: "ok"}[os.Getenv("WRM_ALLOW_ANY_ORIGIN") == "1"]})

	// Guest links that never expire.
	var openLinks int
	db.QueryRow(`SELECT COUNT(*) FROM share_links WHERE active=1 AND access_mode='link' AND expires_at=''`).Scan(&openLinks)
	linkSt := "ok"
	if openLinks > 0 {
		linkSt = "warn"
	}
	checks = append(checks, postureCheck{ID: "open_links", Kind: "check", Status: linkSt, Count: openLinks})

	// Tunnels that listen on the network instead of on this machine only. A dynamic (SOCKS)
	// tunnel on 0.0.0.0 is an open proxy into the remote network for everyone who reaches
	// the WRM host; a local tunnel publishes one remote service the same way.
	var exposedTun, exposedSocks int
	if rows, err := db.Query(`SELECT kind, bind_host FROM connection_tunnels WHERE kind IN ('local','dynamic')`); err == nil {
		for rows.Next() {
			var kind, bind string
			if rows.Scan(&kind, &bind) == nil && !isLoopbackHost(bind) {
				exposedTun++
				if kind == "dynamic" {
					exposedSocks++
				}
			}
		}
		rows.Close()
	}
	tunSt := "ok"
	switch {
	case exposedSocks > 0:
		tunSt = bad(false)
	case exposedTun > 0:
		tunSt = "warn"
	}
	checks = append(checks, postureCheck{ID: "exposed_tunnels", Kind: "check", Status: tunSt, Count: exposedTun, Value: strconv.Itoa(exposedSocks)})

	// Reverse proxy headers: only from listed proxies (WRM_TRUSTED_PROXIES).
	if trustProxy || trustedProxyErr != nil {
		st := "ok"
		if trustedProxyErr != nil {
			st = "warn"
		} else if trustAnyProxy() {
			st = bad(false)
		}
		checks = append(checks, postureCheck{ID: "trusted_proxies", Kind: "check", Status: st, Count: len(trustedProxyNets)})
	}

	if c, ok := signInTimeCheck(li); ok {
		checks = append(checks, c)
	}
	// Device trust through the identity provider (plan A4): see deviceTrustCheck.
	if c, ok := deviceTrustCheck(li); ok {
		checks = append(checks, c)
	}

	// Signed updates and the current version.
	checks = append(checks, postureCheck{ID: "update_signature", Kind: "check", Status: map[bool]string{true: "ok", false: "warn"}[len(releaseTrustedKeys()) > 0], Count: len(releaseTrustedKeys())})
	ver := postureCheck{ID: "version", Kind: "check", Status: "ok", Value: AppVersion}
	if !settingBool("update_check") {
		ver.Status = "info"
	} else if info := lastUpdateInfo(); updateAvailable(info) {
		ver.Status, ver.Required = "warn", info.Latest
	}
	checks = append(checks, ver)

	// The audit log's hash chain.
	av := verifyAuditChain()
	checks = append(checks, postureCheck{ID: "audit_chain", Kind: "check", Status: map[bool]string{true: "ok", false: "bad"}[av.OK], Count: av.Checked, Value: strconv.Itoa(av.BrokenAt)})

	sum := map[string]int{"ok": 0, "warn": 0, "bad": 0, "info": 0}
	for _, c := range checks {
		sum[c.Status]++
	}
	devList := []securityDeviation{}
	for _, rule := range levelRules {
		if d, ok := devs[rule.Key]; ok {
			devList = append(devList, d)
		}
	}
	rules := []map[string]interface{}{}
	for _, rule := range levelRules {
		rules = append(rules, map[string]interface{}{"key": rule.Key, "need": rule.Need, "rec": rule.Rec})
	}
	_, levelEnv := settingEnv("security_level")
	host, _ := os.Hostname()
	return map[string]interface{}{
		"level": level, "level_locked": settingLocked("security_level"), "level_env": levelEnv, "levels": securityLevels,
		"rules": rules, "deviations": devList, "checks": checks, "summary": sum,
		"version": AppVersion, "host": strings.TrimSpace(host), "node": clusterNodeName(), "generated_at": time.Now().UTC().Format(time.RFC3339),
	}
}

// encryptionKeyPosture grades where the data key is stored. Enterprise expects a key store:
// there a plain key on the server is a warning wherever the file lies.
func encryptionKeyPosture(li int) postureCheck {
	c := postureCheck{ID: "encryption_key", Kind: "check", Status: "ok"}
	k := currentDataKey
	if k == nil {
		return c
	}
	onServer := map[bool]string{true: "warn", false: "ok"}[li == len(securityLevels)-1]
	switch {
	case k.Kind == keyKindKeystore:
		c.Value = "keystore"
		if left := plainKeyLeftovers(k.Key); len(left) > 0 {
			c.Value, c.Count = "keystore_plain_left", len(left)
			c.Status = map[bool]string{true: "warn", false: "info"}[li > 0]
		}
	case k.Kind == keyKindEnvironment:
		// An installed service reads its environment from a file in the data directory.
		c.Value = "environment"
		if systemServiceActive() {
			c.Value, c.Status = "environment_file", onServer
		}
		if weakEnvironmentKey(k) {
			c.Value, c.Status = "weak", "warn"
		}
	case os.Getenv("ENCRYPTION_KEY_FILE") != "" && k.Path == os.Getenv("ENCRYPTION_KEY_FILE"):
		c.Value, c.Status = "separate", onServer
	default:
		c.Value = "next_to_database"
		c.Status = map[bool]string{true: "warn", false: "info"}[li > 0]
	}
	return c
}

// signInTimeCheck reports whether a confirmation through the directory proves a new sign-in: the
// provider sends auth_time and WRM insists on it. Count is the number of providers the value is about.
func signInTimeCheck(li int) (postureCheck, bool) {
	enabled := oidcProviders(true)
	missing, accepted, unknown := 0, 0, 0
	for _, p := range enabled {
		switch {
		case p.AcceptNoAuthTime:
			accepted++
		case p.AuthTimeSeen == "no":
			missing++
		case p.AuthTimeSeen == "":
			unknown++
		}
	}
	c := postureCheck{ID: "sign_in_time", Kind: "check", Status: "ok", Value: "sent"}
	switch {
	case missing > 0: // confirmations are refused
		c.Value, c.Count, c.Status = "missing", missing, "warn"
	case accepted > 0:
		c.Value, c.Count, c.Status = "accepted", accepted, map[bool]string{true: "warn", false: "info"}[li > 0]
	case unknown > 0:
		c.Value, c.Count, c.Status = "unknown", unknown, "info"
	}
	return c, len(enabled) > 0
}

// deviceTrustCheck reports whether directory sign-in can limit WRM to managed devices.
// WRM does not check devices itself. A provider counts when its token must carry one of the
// listed authentication context values (RequireContext): its policy for that context can then
// demand a compliant device. Asking for the context is not enough, because the request goes
// through the user's browser. An access proxy counts when WRM accepts requests from it only
// (access_mode=proxy); whether that proxy checks devices is outside WRM's sight.
// A provider covers only its own sign-ins: passwords of WRM accounts and of LDAP directories
// work from any device, so with one of them open the check says "bypass".
// The check is left out on Home without directory sign-in. Missing device trust is a hint on
// Home and Business and a warning on Enterprise; Count is the number of enabled providers
// without the requirement.
func deviceTrustCheck(li int) (postureCheck, bool) {
	enabled := oidcProviders(true)
	dirs, _ := ldapDirectories(true)
	limited, _ := localLoginLimited()
	passwords := len(dirs) > 0 || !limited
	if len(enabled) == 0 && len(dirs) == 0 && li < levelIndex("business") {
		return postureCheck{}, false
	}
	without := 0
	for _, p := range enabled {
		if !p.RequireMFA || !p.RequireContext || len(splitList(p.MFAValues)) == 0 {
			without++
		}
	}
	c := postureCheck{ID: "device_trust", Kind: "check", Status: "ok", Count: without}
	switch {
	case accessMode() == accessModeProxy && trustedProxyErr == nil && len(trustedProxyNets) > 0:
		c.Value = "proxy" // covers every way to sign in
	case len(enabled) == 0:
		c.Value = "none"
	case without > 0:
		c.Value = "missing"
	case passwords:
		c.Value = "bypass"
	default:
		c.Value = "idp"
	}
	if c.Value != "proxy" && c.Value != "idp" {
		c.Status = "info"
		if li >= levelIndex("enterprise") {
			c.Status = "warn"
		}
	}
	return c, true
}
