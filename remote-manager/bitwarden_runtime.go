package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Managed Bitwarden runtime (v14.39.0).
//
// Bitwarden's official CLI is the only supported way to unlock a personal vault and read its
// native SSH key items. Docker images bundle it; native builds provision it once, without
// the user installing anything: WRM downloads the pinned official Node.js archive (verified
// against its pinned SHA-256), extracts only node and npm, installs the pinned @bitwarden/cli
// with exactly the packages of bitwarden_cli/package-lock.json (npm checks the SHA-512 of each
// one) and with scripts disabled, verifies the CLI starts, and keeps everything in the
// private <DB>.bitwarden/runtime folder. WRM_BITWARDEN_CLI and a system bw on PATH still win.
const (
	bitwardenNodeVersion = "26.15.1"
	bitwardenCLIVersion  = "2026.9.1"
)

// bitwardenLockFiles name every package the CLI needs, with version and checksum. The CLI pins
// some that have known faults; "overrides" in package.json takes the repaired versions. Change
// them with "npm install --package-lock-only --ignore-scripts" in that folder.
//
//go:embed bitwarden_cli/package.json bitwarden_cli/package-lock.json
var bitwardenLockFiles embed.FS

// bitwardenLockSum tells an installation with other packages from the one WRM would make now.
var bitwardenLockSum = sync.OnceValue(func() string {
	b, _ := bitwardenLockFiles.ReadFile("bitwarden_cli/package-lock.json")
	return sha256Hex(string(b))
})

var bitwardenNodeDistBase = "https://nodejs.org/dist"

type bitwardenNodeAsset struct {
	name    string
	sha256  string
	prefix  string
	exeRel  string
	npmRel  string
	npmPref string
	zip     bool
}

func bitwardenNodeAssetFor(goos, goarch string) (bitwardenNodeAsset, bool) {
	if goos != "linux" && goos != "darwin" && goos != "windows" {
		return bitwardenNodeAsset{}, false
	}
	if goarch != "amd64" && goarch != "arm64" {
		return bitwardenNodeAsset{}, false
	}
	arch := goarch
	if arch == "amd64" {
		arch = "x64"
	}
	plat := goos + "-" + arch
	if goos == "windows" {
		plat = "win-" + arch
	}
	asset := bitwardenNodeAsset{prefix: "node-v" + bitwardenNodeVersion + "-" + plat + "/"}
	switch plat {
	case "linux-x64":
		asset.name, asset.sha256 = "node-v26.15.1-linux-x64.tar.gz", "1866b4e5a0116e006cdffd40c32980429760613406df18fa5e8900efd0a662cd"
	case "linux-arm64":
		asset.name, asset.sha256 = "node-v26.15.1-linux-arm64.tar.gz", "445cbe20f8dd106dabd470c81bcb0f7758684dac81dc2b68dffcb8af6de927b5"
	case "darwin-x64":
		asset.name, asset.sha256 = "node-v26.15.1-darwin-x64.tar.gz", "e03baed9ebdf74d98987bff133984d3546488ace517fe6669c6e995ff0c61a32"
	case "darwin-arm64":
		asset.name, asset.sha256 = "node-v26.15.1-darwin-arm64.tar.gz", "61736b6519adcc3142aba5a7cffe0763cd750f96b58a27ea4c95f109d9fe6515"
	case "win-x64":
		asset.name, asset.sha256, asset.zip = "node-v26.15.1-win-x64.zip", "d2547f11d5f9b9d227c73ae32ce7c47ea9acfdf1fe77421268909c5e0c37de1e", true
	case "win-arm64":
		asset.name, asset.sha256, asset.zip = "node-v26.15.1-win-arm64.zip", "41319cc1ed09ff2ec785fcc23343867d03e9479c5ebed3546a7fa50fb220729a", true
	default:
		return bitwardenNodeAsset{}, false
	}
	if goos == "windows" {
		asset.exeRel = "node.exe"
		asset.npmRel = "node_modules/npm/bin/npm-cli.js"
		asset.npmPref = "node_modules/npm/"
	} else {
		asset.exeRel = "bin/node"
		asset.npmRel = "lib/node_modules/npm/bin/npm-cli.js"
		asset.npmPref = "lib/node_modules/npm/"
	}
	return asset, true
}

func bitwardenRuntimeSupported() bool {
	_, ok := bitwardenNodeAssetFor(runtime.GOOS, runtime.GOARCH)
	return ok
}

func bitwardenRuntimeRoot() string {
	p, _ := filepath.Abs(resolveDBPath())
	return filepath.Join(p+".bitwarden", "runtime")
}

type bitwardenRuntimeState struct {
	NodeVersion string `json:"node_version"`
	CLIVersion  string `json:"cli_version"`
	NodePath    string `json:"node_path"`
	BWJSPath    string `json:"bw_js_path"`
	ArchiveSHA  string `json:"archive_sha256"`
	LockSHA     string `json:"lock_sha256"`
	InstalledAt string `json:"installed_at"`
	InstalledBy string `json:"installed_by"`
}

type bitwardenRuntimeProgress struct {
	sync.Mutex
	running  bool
	err      string
	log      []string
	started  time.Time
	finished time.Time
	phase    string
	done     int64
	total    int64
}

var bitwardenRT bitwardenRuntimeProgress

func bitwardenRTPhase(phase string) {
	bitwardenRT.Lock()
	bitwardenRT.phase = phase
	bitwardenRT.Unlock()
}

func bitwardenRTProgress(done, total int64) {
	bitwardenRT.Lock()
	bitwardenRT.done, bitwardenRT.total = done, total
	bitwardenRT.Unlock()
}

func bitwardenRTLogf(format string, a ...interface{}) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, a...)
	bitwardenRT.Lock()
	bitwardenRT.log = append(bitwardenRT.log, line)
	if len(bitwardenRT.log) > 200 {
		bitwardenRT.log = bitwardenRT.log[len(bitwardenRT.log)-200:]
	}
	bitwardenRT.Unlock()
}

// bitwardenRuntimeLoad returns the installed runtime when its files are there. One that an earlier
// WRM prepared goes on working: connections with Bitwarden keys must not stop with an upgrade.
func bitwardenRuntimeLoad() (bitwardenRuntimeState, bool) {
	var st bitwardenRuntimeState
	root := bitwardenRuntimeRoot()
	b, err := os.ReadFile(filepath.Join(root, "installed.json")) // #nosec G304 -- fixed state file under the private runtime folder
	if err != nil || json.Unmarshal(b, &st) != nil {
		return st, false
	}
	if !filepath.IsLocal(st.NodePath) || !filepath.IsLocal(st.BWJSPath) {
		return st, false
	}
	nodeAbs, bwAbs := filepath.Join(root, st.NodePath), filepath.Join(root, st.BWJSPath)
	if fi, err := os.Stat(nodeAbs); err != nil || fi.IsDir() {
		return st, false
	}
	if fi, err := os.Stat(bwAbs); err != nil || fi.IsDir() {
		return st, false
	}
	return st, true
}

// outdated: this WRM would prepare other versions, or other packages of the same versions.
func (st bitwardenRuntimeState) outdated() bool {
	return st.NodeVersion != bitwardenNodeVersion || st.CLIVersion != bitwardenCLIVersion || st.LockSHA != bitwardenLockSum()
}

func bitwardenRuntimeCommand() (string, string, bool) {
	st, ok := bitwardenRuntimeLoad()
	if !ok {
		return "", "", false
	}
	root := bitwardenRuntimeRoot()
	return filepath.Join(root, st.NodePath), filepath.Join(root, st.BWJSPath), true
}

// bitwardenCommand resolves the executable and arguments used to run the Bitwarden CLI:
// explicit override, then a bw on PATH (including bundled Docker images), then the managed
// Node + @bitwarden/cli runtime.
func bitwardenCommand(args []string) (string, []string, string, error) {
	if p := strings.TrimSpace(os.Getenv("WRM_BITWARDEN_CLI")); p != "" {
		return p, args, "env", nil
	}
	if p, err := exec.LookPath("bw"); err == nil {
		return p, args, "system", nil
	}
	if node, js, ok := bitwardenRuntimeCommand(); ok {
		return node, append([]string{js}, args...), "managed", nil
	}
	return "", nil, "", errors.New("the Bitwarden runtime is not prepared yet")
}

func bitwardenRuntimeStatus() map[string]interface{} {
	out := map[string]interface{}{
		"supported":    bitwardenRuntimeSupported(),
		"installed":    false,
		"cli_version":  bitwardenCLIVersion,
		"node_version": bitwardenNodeVersion,
	}
	if st, ok := bitwardenRuntimeLoad(); ok {
		out["installed"], out["installed_at"], out["outdated"], out["installed_cli_version"] = true, st.InstalledAt, st.outdated(), st.CLIVersion
	}
	bitwardenRT.Lock()
	out["installing"], out["error"] = bitwardenRT.running, bitwardenRT.err
	out["phase"], out["done_bytes"], out["total_bytes"] = bitwardenRT.phase, bitwardenRT.done, bitwardenRT.total
	if !bitwardenRT.started.IsZero() {
		out["started_at"] = bitwardenRT.started.UTC().Format(time.RFC3339)
	}
	if !bitwardenRT.finished.IsZero() {
		out["finished_at"] = bitwardenRT.finished.UTC().Format(time.RFC3339)
	}
	out["log"] = append([]string{}, bitwardenRT.log...)
	bitwardenRT.Unlock()
	return onThisNode(out)
}

// bitwardenRuntimeStart begins automatic preparation in the background; repeated calls while
// it is running are harmless.
func bitwardenRuntimeStart(by int) error {
	if !bitwardenRuntimeSupported() {
		return fmt.Errorf("automatic Bitwarden runtime is not available for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	bitwardenRT.Lock()
	if bitwardenRT.running {
		bitwardenRT.Unlock()
		return nil
	}
	bitwardenRT.running, bitwardenRT.err, bitwardenRT.log = true, "", nil
	bitwardenRT.started, bitwardenRT.finished, bitwardenRT.phase = time.Now(), time.Time{}, "starting"
	bitwardenRT.done, bitwardenRT.total = 0, 0
	bitwardenRT.Unlock()
	go func() {
		err := bitwardenRuntimeInstall(context.Background(), usernameOf(by))
		bitwardenRT.Lock()
		bitwardenRT.running = false
		bitwardenRT.finished = time.Now()
		if err != nil {
			bitwardenRT.err = err.Error()
		} else {
			bitwardenRT.phase = "done"
		}
		bitwardenRT.Unlock()
		if err != nil {
			bitwardenRTLogf("Automatic Bitwarden runtime preparation failed: %v", err)
			auditLog(nil, by, "bitwarden.runtime_failed", "", map[string]interface{}{"cli_version": bitwardenCLIVersion, "error": truncateStr(err.Error(), 300)})
			return
		}
		auditLog(nil, by, "bitwarden.runtime_installed", "", map[string]interface{}{"cli_version": bitwardenCLIVersion, "node_version": bitwardenNodeVersion})
	}()
	return nil
}

func bitwardenRuntimeInstall(ctx context.Context, by string) error {
	asset, ok := bitwardenNodeAssetFor(runtime.GOOS, runtime.GOARCH)
	if !ok {
		return fmt.Errorf("no managed Bitwarden runtime for %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	root := bitwardenRuntimeRoot()
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("cannot create Bitwarden runtime folder: %v", err)
	}
	bitwardenRTLogf("Preparing Bitwarden runtime %s (Node.js %s, %s/%s)", bitwardenCLIVersion, bitwardenNodeVersion, runtime.GOOS, runtime.GOARCH)
	tmpArchive := filepath.Join(root, asset.name+".download")
	defer os.Remove(tmpArchive)
	bitwardenRTPhase("download")
	bitwardenRTProgress(0, 0)
	if err := bitwardenRuntimeDownload(ctx, asset, tmpArchive); err != nil {
		return err
	}
	bitwardenRTPhase("verify")
	bitwardenRTLogf("Official Node.js archive verified (SHA-256)")
	bitwardenRTPhase("extract")

	nodeDir := filepath.Join(root, "node-v"+bitwardenNodeVersion+"-"+runtime.GOOS+"-"+runtime.GOARCH)
	partNode := nodeDir + ".part"
	_ = os.RemoveAll(partNode)
	if err := os.MkdirAll(partNode, 0o700); err != nil {
		return fmt.Errorf("cannot create Node.js runtime folder: %v", err)
	}
	if err := bitwardenExtractNode(tmpArchive, asset, partNode); err != nil {
		_ = os.RemoveAll(partNode)
		return err
	}
	_ = os.RemoveAll(nodeDir)
	if err := os.Rename(partNode, nodeDir); err != nil {
		return fmt.Errorf("cannot place Node.js runtime: %v", err)
	}
	nodeExe, npmCLI := filepath.Join(nodeDir, filepath.FromSlash(asset.exeRel)), filepath.Join(nodeDir, filepath.FromSlash(asset.npmRel))
	if runtime.GOOS != "windows" {
		_ = os.Chmod(nodeExe, 0o755) // #nosec G302 -- extracted Node executable in the owner-only runtime folder must be executable
	}
	bitwardenRTLogf("Node.js extracted; installing @bitwarden/cli@%s", bitwardenCLIVersion)
	bitwardenRTPhase("npm")
	bwDir := filepath.Join(root, "bw-"+bitwardenCLIVersion+"-"+runtime.GOOS+"-"+runtime.GOARCH)
	partBW := bwDir + ".part"
	_ = os.RemoveAll(partBW)
	if err := os.MkdirAll(partBW, 0o700); err != nil {
		return fmt.Errorf("cannot create Bitwarden CLI folder: %v", err)
	}
	if err := bitwardenRuntimeNPM(ctx, nodeDir, nodeExe, npmCLI, partBW); err != nil {
		_ = os.RemoveAll(partBW)
		return err
	}
	bwJS := filepath.Join(partBW, "node_modules", "@bitwarden", "cli", "build", "bw.js")
	if fi, err := os.Stat(bwJS); err != nil || fi.IsDir() {
		_ = os.RemoveAll(partBW)
		return fmt.Errorf("npm finished but @bitwarden/cli/build/bw.js is missing")
	}
	bitwardenRTPhase("verify_cli")
	if err := bitwardenRuntimeCheckCLI(ctx, nodeExe, bwJS); err != nil {
		_ = os.RemoveAll(partBW)
		return err
	}
	_ = os.RemoveAll(bwDir)
	if err := os.Rename(partBW, bwDir); err != nil {
		return fmt.Errorf("cannot place Bitwarden CLI: %v", err)
	}
	// Final paths are stored relative to the runtime root.
	finalNode := filepath.Join(root, "node-v"+bitwardenNodeVersion+"-"+runtime.GOOS+"-"+runtime.GOARCH, filepath.FromSlash(asset.exeRel))
	finalJS := filepath.Join(root, "bw-"+bitwardenCLIVersion+"-"+runtime.GOOS+"-"+runtime.GOARCH, "node_modules", "@bitwarden", "cli", "build", "bw.js")
	st := bitwardenRuntimeState{
		NodeVersion: bitwardenNodeVersion, CLIVersion: bitwardenCLIVersion,
		NodePath:   filepath.ToSlash(strings.TrimPrefix(finalNode, root+string(filepath.Separator))),
		BWJSPath:   filepath.ToSlash(strings.TrimPrefix(finalJS, root+string(filepath.Separator))),
		ArchiveSHA: asset.sha256, LockSHA: bitwardenLockSum(), InstalledAt: nowRFC(), InstalledBy: by,
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	tmp := filepath.Join(root, "installed.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("cannot save Bitwarden runtime state: %v", err)
	}
	if err := os.Rename(tmp, filepath.Join(root, "installed.json")); err != nil {
		return fmt.Errorf("cannot save Bitwarden runtime state: %v", err)
	}
	_ = os.RemoveAll(filepath.Join(root, "npm-cache"))
	bitwardenRTLogf("Bitwarden runtime %s is ready", bitwardenCLIVersion)
	return nil
}

func bitwardenRuntimeDownload(ctx context.Context, asset bitwardenNodeAsset, dst string) error {
	u := strings.TrimRight(bitwardenNodeDistBase, "/") + "/v" + bitwardenNodeVersion + "/" + asset.name
	if err := guardEgressURL(u); err != nil {
		return err
	}
	client := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: bitwardenSafeRedirect}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "WRM-PRO/"+AppVersion)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("cannot download Node.js runtime: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Node.js download answered HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- fixed download path in the private runtime folder
	if err != nil {
		return fmt.Errorf("cannot save Node.js download: %v", err)
	}
	total := resp.ContentLength
	if total < 0 {
		total = 0
	}
	bitwardenRTProgress(0, total)
	h := sha256.New()
	pw := &bwProgressWriter{total: total}
	n, err := io.Copy(io.MultiWriter(f, h, pw), io.LimitReader(resp.Body, 250<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("Node.js download failed: %v", err)
	}
	bitwardenRTProgress(n, total)
	bitwardenRTLogf("Downloaded Node.js archive (%d MB)", n>>20)
	if got := hex.EncodeToString(h.Sum(nil)); got != asset.sha256 {
		_ = os.Remove(dst)
		return fmt.Errorf("Node.js archive checksum mismatch; nothing was installed")
	}
	return nil
}

type bwProgressWriter struct {
	done  int64
	total int64
	last  int64
}

func (w *bwProgressWriter) Write(p []byte) (int, error) {
	w.done += int64(len(p))
	if w.done-w.last >= 64<<10 || (w.total > 0 && w.done >= w.total) {
		w.last = w.done
		bitwardenRTProgress(w.done, w.total)
	}
	return len(p), nil
}

func bitwardenSafeRedirect(req *http.Request, via []*http.Request) error {
	if err := guardEgressURL(req.URL.String()); err != nil {
		return err
	}
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("redirect from HTTPS to HTTP is not allowed")
	}
	return nil
}

func bitwardenExtractNode(archive string, asset bitwardenNodeAsset, dst string) error {
	if asset.zip {
		return bitwardenExtractZip(archive, asset, dst)
	}
	return bitwardenExtractTarGz(archive, asset, dst)
}

func bitwardenWantedRel(asset bitwardenNodeAsset, raw string) (string, bool) {
	if !strings.HasPrefix(raw, asset.prefix) {
		return "", false
	}
	rel := strings.TrimPrefix(raw, asset.prefix)
	if rel == "" {
		return "", false
	}
	for _, part := range strings.Split(strings.ReplaceAll(rel, "\\", "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	rel = filepath.FromSlash(rel)
	if !filepath.IsLocal(rel) {
		return "", false
	}
	slash := filepath.ToSlash(rel)
	if slash == asset.exeRel || strings.HasPrefix(slash, asset.npmPref) {
		return rel, true
	}
	return "", false
}

func bitwardenWriteFile(dst, rel string, r io.Reader, mode os.FileMode) error {
	target := filepath.Join(dst, rel)
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	if mode&0o111 != 0 {
		mode = 0o755
	} else {
		mode = 0o644
	}
	f, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode) // #nosec G304 -- target is cleaned with filepath.IsLocal and kept under the private runtime folder
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(r, 200<<20))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func bitwardenExtractTarGz(archive string, asset bitwardenNodeAsset, dst string) error {
	f, err := os.Open(archive) // #nosec G304 -- verified download in the private runtime folder, path built by WRM
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("the Node.js archive is damaged: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hd, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the Node.js archive is damaged: %v", err)
		}
		if hd.Typeflag != tar.TypeReg {
			continue
		}
		rel, ok := bitwardenWantedRel(asset, strings.TrimPrefix(hd.Name, "./"))
		if !ok {
			continue
		}
		if err := bitwardenWriteFile(dst, rel, tr, hd.FileInfo().Mode()); err != nil {
			return fmt.Errorf("cannot unpack Node.js runtime: %v", err)
		}
	}
}

func bitwardenExtractZip(archive string, asset bitwardenNodeAsset, dst string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("the Node.js archive is damaged: %v", err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel, ok := bitwardenWantedRel(asset, f.Name)
		if !ok {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("cannot unpack Node.js runtime: %v", err)
		}
		err = bitwardenWriteFile(dst, rel, rc, f.Mode())
		rc.Close()
		if err != nil {
			return fmt.Errorf("cannot unpack Node.js runtime: %v", err)
		}
	}
	return nil
}

func bitwardenRuntimeEnv(nodeDir string, extra ...string) []string {
	env := []string{}
	keep := map[string]bool{"HOME": true, "USERPROFILE": true, "SYSTEMROOT": true, "WINDIR": true, "TMP": true, "TEMP": true, "TMPDIR": true,
		"LANG": true, "LD_LIBRARY_PATH": true, "NODE_EXTRA_CA_CERTS": true, "SSL_CERT_FILE": true, "SSL_CERT_DIR": true,
		"APPDATA": true, "LOCALAPPDATA": true, "COMSPEC": true, "PATHEXT": true, "PROGRAMFILES": true, "PROGRAMFILES(X86)": true,
		"PROGRAMDATA": true, "PROCESSOR_ARCHITECTURE": true, "NUMBER_OF_PROCESSORS": true,
		"HTTPS_PROXY": true, "https_proxy": true, "HTTP_PROXY": true, "http_proxy": true, "NO_PROXY": true, "no_proxy": true}
	path := os.Getenv("PATH")
	if nodeBin := filepath.Join(nodeDir, "bin"); runtime.GOOS != "windows" {
		path = nodeBin + string(os.PathListSeparator) + path
		if fi, err := os.Stat(nodeBin); err == nil && fi.IsDir() {
			env = append(env, "PATH="+path)
		} else {
			env = append(env, "PATH="+nodeDir+string(os.PathListSeparator)+path)
		}
	} else {
		env = append(env, "PATH="+nodeDir+string(os.PathListSeparator)+path)
	}
	env = append(env, inheritEnv(func(n string) bool { return keep[n] })...)
	return append(env, extra...)
}

func bitwardenRuntimeNPM(ctx context.Context, nodeDir, nodeExe, npmCLI, prefix string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	cache := filepath.Join(bitwardenRuntimeRoot(), "npm-cache")
	extra := []string{
		"NPM_CONFIG_CACHE=" + cache,
		"NPM_CONFIG_UPDATE_NOTIFIER=false",
		"NPM_CONFIG_FUND=false",
		"NPM_CONFIG_AUDIT=false",
	}
	if reg := strings.TrimSpace(os.Getenv("WRM_BITWARDEN_NPM_REGISTRY")); reg != "" {
		extra = append(extra, "NPM_CONFIG_REGISTRY="+reg)
	}
	for _, name := range []string{"package.json", "package-lock.json"} {
		b, err := bitwardenLockFiles.ReadFile("bitwarden_cli/" + name)
		if err == nil {
			err = os.WriteFile(filepath.Join(prefix, name), b, 0o600)
		}
		if err != nil {
			return fmt.Errorf("cannot write %s for the Bitwarden CLI: %v", name, err)
		}
	}
	args := []string{npmCLI, "ci", "--prefix", prefix, "--omit=dev", "--no-audit", "--no-fund", "--ignore-scripts", "--loglevel=error"}
	cmd := childCommand(ctx, nodeExe, args...) // nodeExe and npmCLI are fixed files inside the verified managed runtime; args are constants
	cmd.Env = bitwardenRuntimeEnv(nodeDir, extra...)
	var out boundedCLIOutput
	out.max = 1 << 20
	cmd.Stdout, cmd.Stderr = &out, &out
	runErr := cmd.Run()
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			bitwardenRTLogf("npm: %s", truncateStr(line, 240))
		}
	}
	if runErr != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("npm install timed out or was canceled")
		}
		return fmt.Errorf("npm install @bitwarden/cli@%s failed: %v", bitwardenCLIVersion, runErr)
	}
	return nil
}

func bitwardenRuntimeCheckCLI(ctx context.Context, nodeExe, bwJS string) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := childCommand(ctx, nodeExe, bwJS, "--version") // nodeExe and bwJS are fixed files inside the verified managed runtime; fixed --version arg
	// The CLI makes its data folder even for this, and says so in its first lines.
	data, err := os.MkdirTemp(bitwardenRuntimeRoot(), "check-")
	if err != nil {
		return fmt.Errorf("cannot create a folder to try the Bitwarden CLI: %v", err)
	}
	defer os.RemoveAll(data)
	cmd.Env = bitwardenRuntimeEnv(filepath.Dir(nodeExe), "BITWARDENCLI_APPDATA_DIR="+data)
	var out, errOut boundedCLIOutput
	out.max, errOut.max = 1<<20, 1<<20
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("the installed Bitwarden CLI does not start: %v", err)
	}
	if v := strings.TrimSpace(out.String()); v != "" {
		bitwardenRTLogf("Bitwarden CLI version: %s", truncateStr(v, 80))
	}
	return nil
}
