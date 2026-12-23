package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// Tests of the external key store (keystore.go, keystore_providers.go) and the key rotation
// (keyrotation.go).
//
// Starts and commands run in a child process, the worker, which does what serve() does up to
// the encryption key and calls the functions behind the flags. It is one process for many
// requests, because this program needs seconds to start under the race detector; the tests
// that need main(), log.Fatal or a killed process start their own. The fake key stores answer
// for the real host names (kms.<region>.amazonaws.com, demo.vault.azure.net, …) with
// certificates of a test CA, which WRM must be given with WRM_KEYSTORE_CA_FILE like any
// private CA.

// ─── the child process ───────────────────────────────

const v1452HelperEnv = "WRM_V1452_HELPER"

func init() {
	mode := os.Getenv(v1452HelperEnv)
	if mode == "" {
		return
	}
	keystoreBackoff = 5 * time.Millisecond
	keystoreProxy = nil
	if mode == "worker" {
		v1452Worker()
	} else { // the arguments of main
		keystoreDial = v1452Dial(os.Getenv("WRM_V1452_TLS"), os.Getenv("WRM_V1452_HTTP"))
		os.Args = append(os.Args[:1], strings.Fields(mode)...)
		main()
	}
	os.Exit(0)
}

type v1452Request struct {
	Mode  string
	Env   []string
	Steps bool // stop at every rotationStep until the test answers
}

type v1452Reply struct {
	Step string // set: the rotation is at this step and waits
	Code int
	Out  string
}

func v1452Worker() {
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var req v1452Request
		if in.Decode(&req) != nil {
			return
		}
		for _, kv := range req.Env {
			k, v, _ := strings.Cut(kv, "=")
			os.Setenv(k, v)
		}
		keystoreDial = v1452Dial(os.Getenv("WRM_V1452_TLS"), os.Getenv("WRM_V1452_HTTP"))
		rotationStep = func(step string) {
			if req.Steps {
				var ack string
				out.Encode(v1452Reply{Step: step})
				in.Decode(&ack)
			}
		}
		var b bytes.Buffer
		log.SetOutput(&b)
		run := func(cmd func(io.Writer) error) int {
			if err := cmd(&b); err != nil {
				fmt.Fprintln(&b, err)
				return 1
			}
			return 0
		}
		code := 0
		switch req.Mode {
		case "schema":
			initDB()
			db.Close()
		case "start":
			code = run(v1452Start)
		case "wrap":
			code = run(keystoreWrapCLI)
		case "rotate":
			code = run(rotateEncryptionKeyCLI)
		case "newkey":
			code = run(newEncryptionKeyCLI)
		case "doctor":
			b.Reset()
			code = runDoctor(&b, true)
		default:
			code = 2
		}
		for _, kv := range req.Env {
			k, _, _ := strings.Cut(kv, "=")
			os.Unsetenv(k)
		}
		out.Encode(v1452Reply{Code: code, Out: b.String()})
	}
}

// v1452Dial sends every connection to the fakes: port 80 to the plain HTTP one.
func v1452Dial(tlsAddr, httpAddr string) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, _ := net.SplitHostPort(addr)
		target := tlsAddr
		if port == "80" {
			target = httpAddr
		}
		if target == "" {
			return nil, fmt.Errorf("dial %s: connection refused", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, target)
	}
}

type v1452Report struct {
	Source   string            `json:"source"`
	Kind     string            `json:"kind"`
	Check    string            `json:"check"`
	Values   map[string]string `json:"values"`
	Files    map[string]string `json:"files"`
	Audit    auditVerifyResult `json:"audit"`
	Previous string            `json:"previous"`
	Posture  postureCheck      `json:"posture"`
}

// v1452Start does what serve() does up to the key and prints what can be read then. serve()
// ends with the same error text; TestV1452ServeRefusesToStart runs the real one.
func v1452Start(w io.Writer) error {
	encryptionKey, encryptionKeySource, currentDataKey = nil, "", nil
	auditChain.loaded = false
	initDB()
	defer db.Close()
	loadAppSettings()
	initServerSecret()
	if err := startEncryptionKey(); err != nil {
		return err
	}
	encryptionKey, encryptionKeySource, currentDataKey = nil, "", nil
	initEncryptionKey()
	auditLogAs(nil, 0, "v1452", "admin.v1452_start", "", nil)
	r := v1452Report{Source: encryptionKeySource, Kind: currentDataKey.Kind, Check: keyCheckValue(encryptionKey), Values: map[string]string{}, Files: map[string]string{},
		Audit: verifyAuditChain(), Previous: getInternal(previousKeysSetting), Posture: encryptionKeyPosture(2)}
	for name, q := range v1452Canaries {
		var v string
		db.QueryRow(q).Scan(&v)
		r.Values[name] = decryptValue(v)
	}
	var options string
	db.QueryRow(`SELECT options FROM connections WHERE name='v1452-json'`).Scan(&options)
	var o struct{ BMC struct{ Password string } }
	json.Unmarshal([]byte(options), &o)
	r.Values["json"] = decryptValue(o.BMC.Password)
	r.Values["nested"] = decryptValue(strings.TrimPrefix(r.Values["outer"], "inner="))
	delete(r.Values, "outer")
	for _, k := range encryptedFileKinds() {
		b, _ := os.ReadFile(filepath.Join(k.root, "7", k.name))
		r.Files[k.name] = decryptValue(string(b))
	}
	fmt.Fprintf(w, "REPORT %s\n", jsonMarshal(r))
	return nil
}

var v1452Canaries = map[string]string{
	"password":    `SELECT password FROM connections WHERE name='v1452-plain'`,
	"private_key": `SELECT private_key FROM connections WHERE name='v1452-plain'`,
	"diff":        `SELECT diff FROM file_edits WHERE username='v1452'`,
	"setting":     `SELECT value FROM app_settings WHERE key='v1452'`,
	"outer":       `SELECT config FROM monitor_profiles WHERE conn_id=7450`,
}

// v1452Expected is what every start must be able to read.
var v1452Expected = map[string]string{"password": "pw-canary", "private_key": "key-canary", "diff": "diff-canary", "setting": "setting-canary",
	"json": "bmc-canary", "nested": "nested-canary", "data.json.enc": "bitwarden-canary", "preferences.enc": "medium-canary"}

// v1452Env is an installation in its own directory.
type v1452Env struct {
	t   *testing.T
	dir string
	db  string
	env []string
}

func newV1452Env(t *testing.T, env ...string) *v1452Env {
	t.Helper()
	dir := t.TempDir()
	e := &v1452Env{t: t, dir: dir, db: filepath.Join(dir, "wrm.db"), env: env}
	v1452Schema.Do(func() { // an empty database, created once and copied: the schema takes seconds
		if code, out := e.run("schema"); code != 0 {
			t.Fatal(out)
		}
		v1452SchemaDB, _ = os.ReadFile(e.db)
	})
	if err := os.WriteFile(e.db, v1452SchemaDB, 0o600); err != nil {
		t.Fatal(err)
	}
	return e
}

var (
	v1452Schema   sync.Once
	v1452SchemaDB []byte
)

// v1452Proc is the running worker of the tests.
var v1452Proc struct {
	sync.Mutex
	cmd *exec.Cmd
	in  *json.Encoder
	out *json.Decoder
}

func v1452Environ(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(k, "WRM_") && !strings.HasPrefix(k, "AWS_") && !strings.HasPrefix(k, "ENCRYPTION_KEY") && !strings.HasPrefix(k, "IDENTITY_") && k != "DB_PATH" {
			env = append(env, kv)
		}
	}
	return append(env, extra...)
}

// run sends one request to the worker: start, wrap, rotate or doctor.
func (e *v1452Env) run(mode string, extra ...string) (code int, out string) {
	e.t.Helper()
	return e.request(mode, nil, extra...)
}

// request runs a mode; atStep is called at every step of a rotation, while it waits. When it
// returns false the worker is killed there.
func (e *v1452Env) request(mode string, atStep func(step string) bool, extra ...string) (code int, out string) {
	e.t.Helper()
	p := &v1452Proc
	p.Lock()
	defer p.Unlock()
	end := func() {
		p.cmd.Process.Kill()
		p.cmd.Wait()
		p.cmd = nil
	}
	if p.cmd == nil {
		cmd := exec.Command(os.Args[0])
		cmd.Env, cmd.Stderr = v1452Environ(v1452HelperEnv+"=worker"), os.Stderr
		in, _ := cmd.StdinPipe() // closed when the tests end; the worker ends then
		o, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			e.t.Fatal(err)
		}
		p.cmd, p.in, p.out = cmd, json.NewEncoder(in), json.NewDecoder(o)
	}
	req := v1452Request{Mode: mode, Env: append(append([]string{"DB_PATH=" + e.db}, e.env...), extra...), Steps: atStep != nil}
	if err := p.in.Encode(req); err != nil {
		end()
		e.t.Fatal(err)
	}
	for {
		var r v1452Reply
		if err := p.out.Decode(&r); err != nil {
			end()
			e.t.Fatalf("%s: the worker ended: %v", mode, err)
		}
		if r.Step == "" {
			return r.Code, r.Out
		}
		if !atStep(r.Step) {
			end()
			return -1, ""
		}
		p.in.Encode("go on")
	}
}

// main runs the program in its own process with these arguments.
func (e *v1452Env) main(args string, extra ...string) (code int, out string) {
	e.t.Helper()
	cmd := e.command(args, extra...)
	b, err := cmd.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), string(b)
	} else if err != nil {
		e.t.Fatal(err)
	}
	return 0, string(b)
}

func (e *v1452Env) command(args string, extra ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Dir = e.dir
	cmd.Env = append(append(v1452Environ("DB_PATH="+e.db, v1452HelperEnv+"="+args), e.env...), extra...)
	return cmd
}

// start runs the start sequence and returns its report; it fails the test when WRM refuses.
func (e *v1452Env) start(extra ...string) v1452Report {
	e.t.Helper()
	code, out := e.run("start", extra...)
	_, js, ok := strings.Cut(out, "REPORT ")
	var r v1452Report
	if code != 0 || !ok || json.Unmarshal([]byte(strings.SplitN(js, "\n", 2)[0]), &r) != nil {
		e.t.Fatalf("start: exit %d\n%s", code, out)
	}
	return r
}

func (e *v1452Env) refuses(what, want string, extra ...string) string {
	e.t.Helper()
	code, out := e.run("start", extra...)
	if code == 0 || strings.Contains(out, "REPORT ") || !strings.Contains(out, want) {
		e.t.Fatalf("%s: the start must refuse with %q; exit %d\n%s", what, want, code, out)
	}
	return out
}

func (e *v1452Env) open() *sql.DB {
	e.t.Helper()
	d, err := sql.Open("sqlite", e.db)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { d.Close() })
	return d
}

func v1452Exec(t *testing.T, d *sql.DB, q string, args ...interface{}) {
	t.Helper()
	if _, err := d.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", truncateStr(q, 100), err)
	}
}

func v1452Encrypt(t *testing.T, key []byte, v string) string {
	t.Helper()
	enc, err := encryptWith(key, v)
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

// seed creates the database with a first start and writes one secret of every shape.
func (e *v1452Env) seed(key []byte) {
	t := e.t
	t.Helper()
	d := e.open()
	enc := func(v string) string { return v1452Encrypt(t, key, v) }
	v1452Exec(t, d, `INSERT INTO connections (name, host, password, private_key) VALUES ('v1452-plain','192.0.2.1',?,?)`, enc("pw-canary"), enc("key-canary"))
	v1452Exec(t, d, `INSERT INTO connections (name, host, options) VALUES ('v1452-json','192.0.2.2',?)`, `{"bmc":{"type":"redfish","password":"`+enc("bmc-canary")+`"},"domain":"DEMO"}`)
	v1452Exec(t, d, `INSERT INTO app_settings (key, value) VALUES ('v1452', ?)`, enc("setting-canary"))
	v1452Exec(t, d, `INSERT INTO monitor_profiles (conn_id, user_id, config, updated_at) VALUES (7450, 0, ?, '')`, enc("inner="+enc("nested-canary")))
	v1452Exec(t, d, `INSERT INTO file_edits (ts, username, source, conn_id, conn_name, host, path, diff) VALUES (?, 'v1452', 'editor', 1, '', '', '/etc/demo', ?)`, nowRFC(), enc("diff-canary"))
	d.Close()
	for f, v := range map[string]string{"wrm.db.bitwarden/7/data.json.enc": "bitwarden-canary", "wrm.db.medium/users/7/preferences.enc": "medium-canary"} {
		p := filepath.Join(e.dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(enc(v)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func v1452FileKey(t *testing.T, path string) []byte {
	t.Helper()
	k, err := readPlainKey(path, true)
	if err != nil || k == nil {
		t.Fatalf("no key in %s: %v", path, err)
	}
	return k.Key
}

// wantReadable checks that a start read every secret and the audit chain.
func (e *v1452Env) wantReadable(what string, r v1452Report) {
	e.t.Helper()
	got := map[string]string{}
	for k, v := range r.Values {
		got[k] = v
	}
	for k, v := range r.Files {
		got[k] = v
	}
	for k, v := range v1452Expected {
		if got[k] != v {
			e.t.Errorf("%s: %s = %q, want %q", what, k, got[k], v)
		}
	}
	if !r.Audit.OK || r.Audit.Checked == 0 {
		e.t.Errorf("%s: audit chain %+v", what, r.Audit)
	}
}

// ─── fake network ────────────────────────────────────

// fakeCloud answers for every host name over TLS and plain HTTP.
type fakeCloud struct {
	t       *testing.T
	ca      string // PEM file
	tlsSrv  *httptest.Server
	httpSrv *httptest.Server
	mu      sync.Mutex
	hosts   map[string]http.HandlerFunc // "https://host" or "http://host"
	log     []string
	down    bool // every request answers 503
}

func newFakeCloud(t *testing.T) *fakeCloud {
	t.Helper()
	c := &fakeCloud{t: t, hosts: map[string]http.HandlerFunc{}}
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "demo test CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	c.ca = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(c.ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	handler := func(scheme string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := r.Host
			c.mu.Lock()
			c.log = append(c.log, r.Method+" "+scheme+"://"+host+r.URL.Path)
			h, down := c.hosts[scheme+"://"+host], c.down
			c.mu.Unlock()
			if down {
				http.Error(w, "starting", http.StatusServiceUnavailable)
				return
			}
			if h == nil {
				t.Errorf("request to an unexpected host: %s %s://%s%s", r.Method, scheme, host, r.URL)
				http.Error(w, "no such host", http.StatusBadGateway)
				return
			}
			h(w, r)
		})
	}
	c.tlsSrv = httptest.NewUnstartedServer(handler("https"))
	c.tlsSrv.Config.ErrorLog = log.New(io.Discard, "", 0) // handshakes the tests refuse on purpose
	c.tlsSrv.TLS = &tls.Config{GetCertificate: func(hi *tls.ClientHelloInfo) (*tls.Certificate, error) {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		tpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: hi.ServerName}, NotBefore: caTpl.NotBefore, NotAfter: caTpl.NotAfter,
			DNSNames: []string{hi.ServerName}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		der, err := x509.CreateCertificate(rand.Reader, tpl, caTpl, &k.PublicKey, caKey)
		return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}, err
	}}
	c.tlsSrv.StartTLS()
	c.httpSrv = httptest.NewServer(handler("http"))
	t.Cleanup(c.tlsSrv.Close)
	t.Cleanup(c.httpSrv.Close)
	return c
}

// use makes this process talk to the fakes.
func (c *fakeCloud) use() {
	dial, proxy, backoff := keystoreDial, keystoreProxy, keystoreBackoff
	c.t.Cleanup(func() { keystoreDial, keystoreProxy, keystoreBackoff = dial, proxy, backoff })
	keystoreDial, keystoreProxy, keystoreBackoff = v1452Dial(c.tlsSrv.Listener.Addr().String(), c.httpSrv.Listener.Addr().String()), nil, time.Millisecond
}

// env is what a child process needs to talk to the fakes.
func (c *fakeCloud) env() []string {
	return []string{"WRM_V1452_TLS=" + c.tlsSrv.Listener.Addr().String(), "WRM_V1452_HTTP=" + c.httpSrv.Listener.Addr().String(), "WRM_KEYSTORE_CA_FILE=" + c.ca}
}

func (c *fakeCloud) handle(origin string, h http.HandlerFunc) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hosts[origin] = h
}

func (c *fakeCloud) setDown(v bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.down = v
}

// requests returns and clears the log.
func (c *fakeCloud) requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.log
	c.log = nil
	return l
}

func v1452JSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// clearKeystoreEnv removes every variable a provider reads.
func clearKeystoreEnv(t *testing.T) {
	for _, n := range append(append([]string{"ENCRYPTION_KEY", "ENCRYPTION_KEY_FILE", "IDENTITY_ENDPOINT", "IDENTITY_HEADER", "AWS_WEB_IDENTITY_TOKEN_FILE",
		"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI", "AWS_CONTAINER_AUTHORIZATION_TOKEN", "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"},
		keystoreEnvNames...), keystoreAWSEnvNames...) {
		t.Setenv(n, "")
	}
}

func setenvs(t *testing.T, kv ...string) {
	for _, e := range kv {
		k, v, _ := strings.Cut(e, "=")
		t.Setenv(k, v)
	}
}

func v1452Random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

// v1452Seal / v1452Open are the cipher of the fake Vault and KMS.
func v1452Seal(key, plain, aad []byte) []byte {
	block, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(block)
	nonce := v1452Random(g.NonceSize())
	return g.Seal(nonce, nonce, plain, aad)
}

func v1452Open(key, data, aad []byte) ([]byte, error) {
	block, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(block)
	if len(data) < g.NonceSize() {
		return nil, fmt.Errorf("short")
	}
	return g.Open(nil, data[:g.NonceSize()], data[g.NonceSize():], aad)
}

// roundTrip wraps and unwraps a key with the configured provider.
func v1452RoundTrip(t *testing.T) *wrappedKey {
	t.Helper()
	c, err := keystoreFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	key := v1452Random(32)
	data, err := c.wrap(key)
	if err != nil {
		t.Fatalf("wrap: %v", err)
	}
	for _, form := range []string{hex.EncodeToString(key), base64.StdEncoding.EncodeToString(key), base64.RawURLEncoding.EncodeToString(key)} {
		if bytes.Contains(data, []byte(form)) {
			t.Fatal("the wrapped key file contains the plain key")
		}
	}
	var w wrappedKey
	if err := json.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	back, err := c.unwrap(&w, 1)
	if err != nil || !bytes.Equal(back, key) {
		t.Fatalf("unwrap: %v", err)
	}
	return &w
}

func v1452WrapError(t *testing.T) string {
	t.Helper()
	c, err := keystoreFromEnv()
	if err == nil {
		_, err = c.wrap(v1452Random(32))
	}
	if err == nil {
		t.Fatal("wrap must fail")
	}
	return err.Error()
}

// ─── HashiCorp Vault ─────────────────────────────────

const (
	fakeVaultToken    = "hvs.demo-static-token"
	fakeVaultSecretID = "demo-secret-id-0001"
	fakeVaultRoleID   = "demo-role-id-0001"
)

type fakeVault struct {
	mu      sync.Mutex
	key     []byte
	tokens  map[string]bool
	revoked int
	mount   string
	ns      string
}

func newFakeVault(c *fakeCloud, origin string) *fakeVault {
	v := &fakeVault{key: v1452Random(32), tokens: map[string]bool{fakeVaultToken: true}, mount: "transit"}
	c.handle(origin, v.serve)
	return v
}

func (v *fakeVault) serve(w http.ResponseWriter, r *http.Request) {
	v.mu.Lock()
	defer v.mu.Unlock()
	fail := func(code int, msg string) { v1452JSON(w, code, map[string]interface{}{"errors": []string{msg}}) }
	if r.Method != http.MethodPost {
		fail(405, "unsupported operation")
		return
	}
	if r.Header.Get("X-Vault-Namespace") != v.ns {
		fail(404, "no handler for route")
		return
	}
	var in map[string]string
	if b, _ := io.ReadAll(r.Body); len(b) > 0 {
		if r.Header.Get("Content-Type") != "application/json" || json.Unmarshal(b, &in) != nil {
			fail(400, "failed to parse JSON input")
			return
		}
	}
	if r.URL.Path == "/v1/auth/approle/login" {
		if r.Header.Get("X-Vault-Token") != "" || in["role_id"] != fakeVaultRoleID || in["secret_id"] != fakeVaultSecretID {
			fail(400, "invalid role or secret ID: "+in["secret_id"]) // echoes the secret on purpose
			return
		}
		tok := "hvb." + hex.EncodeToString(v1452Random(8))
		v.tokens[tok] = true
		v1452JSON(w, 200, map[string]interface{}{"auth": map[string]interface{}{"client_token": tok, "lease_duration": 1200, "renewable": true}, "data": nil})
		return
	}
	tok := r.Header.Get("X-Vault-Token")
	if !v.tokens[tok] {
		fail(403, "permission denied for "+tok) // echoes the token on purpose
		return
	}
	switch r.URL.Path {
	case "/v1/auth/token/revoke-self":
		delete(v.tokens, tok)
		v.revoked++
		w.WriteHeader(204)
	case "/v1/" + v.mount + "/encrypt/wrm":
		plain, err := base64.StdEncoding.DecodeString(in["plaintext"])
		if err != nil || len(plain) == 0 {
			fail(400, "plaintext is not base64")
			return
		}
		v1452JSON(w, 200, map[string]interface{}{"data": map[string]interface{}{"ciphertext": "vault:v1:" + base64.StdEncoding.EncodeToString(v1452Seal(v.key, plain, nil)), "key_version": 1}})
	case "/v1/" + v.mount + "/decrypt/wrm":
		raw, ok := strings.CutPrefix(in["ciphertext"], "vault:v1:")
		data, err := base64.StdEncoding.DecodeString(raw)
		if ok && err == nil {
			var plain []byte
			if plain, err = v1452Open(v.key, data, nil); err == nil {
				v1452JSON(w, 200, map[string]interface{}{"data": map[string]string{"plaintext": base64.StdEncoding.EncodeToString(plain)}})
				return
			}
		}
		fail(400, "cipher: message authentication failed")
	default:
		fail(403, "permission denied")
	}
}

const fakeVaultOrigin = "https://vault.example.com:8200"

func vaultEnv(dir string, extra ...string) []string {
	tok := filepath.Join(dir, "vault-token")
	os.WriteFile(tok, []byte(fakeVaultToken+"\n"), 0o600)
	return append([]string{"WRM_KEYSTORE=vault-transit", "WRM_KEYSTORE_URL=" + fakeVaultOrigin + "/", "WRM_KEYSTORE_KEY=wrm", "WRM_KEYSTORE_TOKEN_FILE=" + tok}, extra...)
}

func TestV1452VaultTransit(t *testing.T) {
	clearKeystoreEnv(t)
	c := newFakeCloud(t)
	c.use()
	v := newFakeVault(c, fakeVaultOrigin)
	setenvs(t, vaultEnv(t.TempDir(), "WRM_KEYSTORE_CA_FILE="+c.ca)...)

	w := v1452RoundTrip(t)
	if !strings.HasPrefix(w.Ciphertext, "vault:v1:") || w.Provider != "vault-transit" || w.Key != "wrm" {
		t.Fatalf("wrapped: %+v", w)
	}
	if got, want := c.requests(), []string{"POST " + fakeVaultOrigin + "/v1/transit/encrypt/wrm", "POST " + fakeVaultOrigin + "/v1/transit/decrypt/wrm"}; !slices.Equal(got, want) {
		t.Fatalf("requests: %v", got)
	}

	// AppRole in a namespace and another mount: the token is used and given back.
	v.mount, v.ns = "team/transit", "admin"
	secretFile := filepath.Join(t.TempDir(), "secret-id")
	os.WriteFile(secretFile, []byte(fakeVaultSecretID), 0o600)
	setenvs(t, "WRM_KEYSTORE_TOKEN_FILE=", "WRM_KEYSTORE_ROLE_ID="+fakeVaultRoleID, "WRM_KEYSTORE_SECRET_ID_FILE="+secretFile, "WRM_KEYSTORE_MOUNT=team/transit", "WRM_KEYSTORE_NAMESPACE=admin")
	v1452RoundTrip(t)
	if len(v.tokens) != 1 || v.revoked != 2 {
		t.Fatalf("AppRole tokens left: %d, revoked: %d", len(v.tokens), v.revoked)
	}

	// Secrets never appear in errors, also when the server repeats them.
	os.WriteFile(secretFile, []byte("wrong-secret-id-9"), 0o600)
	if e := v1452WrapError(t); strings.Contains(e, "wrong-secret-id-9") || !strings.Contains(e, "invalid role or secret ID") || !strings.Contains(e, "HTTP 400") {
		t.Fatalf("AppRole error: %s", e)
	}
	setenvs(t, "WRM_KEYSTORE_ROLE_ID=", "WRM_KEYSTORE_SECRET_ID_FILE=", "WRM_KEYSTORE_TOKEN=hvs.wrong-token-9")
	c.requests()
	if e := v1452WrapError(t); strings.Contains(e, "hvs.wrong-token-9") || !strings.Contains(e, "permission denied") {
		t.Fatalf("token error: %s", e)
	}
	if n := len(c.requests()); n != 1 {
		t.Fatalf("a refusal was sent %d times", n)
	}
	setenvs(t, "WRM_KEYSTORE_TOKEN=hvs.two\nlines")
	if e := v1452WrapError(t); strings.Contains(e, "hvs.two") {
		t.Fatalf("malformed token: %s", e)
	}
	setenvs(t, "WRM_KEYSTORE_TOKEN="+fakeVaultToken)

	// A busy or starting key store is tried again, then given up.
	c.setDown(true)
	c.requests()
	if e := v1452WrapError(t); !strings.Contains(e, "503") || len(c.requests()) != keystoreAttempts {
		t.Fatalf("unavailable: %s", e)
	}
	c.setDown(false)

	// A redirect would carry the token to another host.
	c.handle(fakeVaultOrigin, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://other.example.com/", http.StatusTemporaryRedirect)
	})
	c.requests()
	if e := v1452WrapError(t); !strings.Contains(e, "redirect") || len(c.requests()) != 1 {
		t.Fatalf("redirect: %s", e)
	}
	// TLS is verified: without the CA the server is not trusted, and nothing was sent.
	setenvs(t, "WRM_KEYSTORE_CA_FILE=")
	c.requests()
	if e := v1452WrapError(t); !strings.Contains(e, "certificate") || len(c.requests()) != 0 {
		t.Fatalf("unknown CA: %s", e)
	}
}

func TestV1452KeystoreConfigurationErrors(t *testing.T) {
	base := map[string][]string{
		"vault": {"WRM_KEYSTORE=vault-transit", "WRM_KEYSTORE_URL=https://vault.example.com", "WRM_KEYSTORE_KEY=wrm"},
		"azure": {"WRM_KEYSTORE=azure-keyvault", "WRM_KEYSTORE_URL=https://demo.vault.azure.net", "WRM_KEYSTORE_KEY=wrm"},
		"aws":   {"WRM_KEYSTORE=aws-kms", "WRM_KEYSTORE_KEY=alias/wrm", "WRM_KEYSTORE_REGION=eu-central-1"},
	}
	for name, env := range base {
		clearKeystoreEnv(t)
		setenvs(t, env...)
		if c, err := keystoreFromEnv(); err != nil || c == nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, tc := range []struct{ base, change string }{
		{"vault", "WRM_KEYSTORE=vault"},
		{"vault", "WRM_KEYSTORE_KEY="},
		{"vault", "WRM_KEYSTORE_KEY=../sys/seal"},
		{"vault", "WRM_KEYSTORE_MOUNT=transit/../sys"},
		{"vault", "WRM_KEYSTORE_URL="},
		{"vault", "WRM_KEYSTORE_URL=http://vault.example.com"},
		{"vault", "WRM_KEYSTORE_URL=http://127.0.0.1:8200"},
		{"vault", "WRM_KEYSTORE_URL=https://user:pw@vault.example.com"},
		{"vault", "WRM_KEYSTORE_URL=https://vault.example.com/?a=b"},
		{"vault", "WRM_KEYSTORE_CA_FILE=/nonexistent/ca.pem"},
		{"azure", "WRM_KEYSTORE_URL=https://demo.vault.azure.net.example.com"},
		{"azure", "WRM_KEYSTORE_URL=https://a.b.vault.azure.net"},
		{"azure", "WRM_KEYSTORE_URL=https://vault.azure.net"},
		{"azure", "WRM_KEYSTORE_AUTHORITY=http://login.example.com"},
		{"azure", "WRM_KEYSTORE_KEY=wrm/../x"},
		{"azure", "WRM_KEYSTORE_TENANT_ID=a/b"},
		{"aws", "WRM_KEYSTORE_KEY=arn:aws:s3:::bucket"},
		{"aws", "WRM_KEYSTORE_REGION="},
		{"aws", "WRM_KEYSTORE_REGION=eu.example.com/"},
		{"aws", "WRM_KEYSTORE_URL=http://kms.eu-central-1.amazonaws.com"},
	} {
		clearKeystoreEnv(t)
		setenvs(t, base[tc.base]...)
		setenvs(t, tc.change)
		if c, err := keystoreFromEnv(); err == nil || c != nil {
			t.Errorf("%s with %s must be an error", tc.base, tc.change)
		}
	}
	clearKeystoreEnv(t)
	if c, err := keystoreFromEnv(); err != nil || c != nil {
		t.Fatalf("without WRM_KEYSTORE: %v %v", c, err)
	}
}

// ─── Azure Key Vault ─────────────────────────────────

const (
	fakeAzureSecret  = "demo~client-secret+with/signs="
	fakeAzureTenant  = "00000000-1111-2222-3333-444444444444"
	fakeAzureClient  = "55555555-6666-7777-8888-999999999999"
	fakeAzureVersion = "0698c2156c1a4e1da5b6bab6f6422fd6"
	fakeAzureToken   = "eyJ-demo-access-token"
)

// newFakeAzure uses a real RSA key, so the algorithm and the base64url encoding are checked
// by decryption and not only by comparing strings.
func newFakeAzure(t *testing.T, c *fakeCloud) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://demo.vault.azure.net"
	token := map[string]interface{}{"token_type": "Bearer", "expires_in": 3599, "access_token": fakeAzureToken}
	c.handle("https://login.microsoftonline.com", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f := r.PostForm
		if r.Method != "POST" || r.URL.Path != "/"+fakeAzureTenant+"/oauth2/v2.0/token" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" ||
			f.Get("grant_type") != "client_credentials" || f.Get("scope") != "https://vault.azure.net/.default" || f.Get("client_id") != fakeAzureClient || f.Get("client_secret") != fakeAzureSecret {
			v1452JSON(w, 401, map[string]interface{}{"error": "invalid_client", "error_description": "AADSTS7000215: Invalid client secret provided: " + f.Get("client_secret")})
			return
		}
		v1452JSON(w, 200, token)
	})
	identity := func(r *http.Request, w http.ResponseWriter, ok bool) {
		if !ok || r.Method != "GET" || r.URL.Query().Get("resource") != "https://vault.azure.net" {
			v1452JSON(w, 400, map[string]string{"error": "invalid_request", "error_description": "bad identity request"})
			return
		}
		v1452JSON(w, 200, map[string]string{"access_token": fakeAzureToken, "expires_in": "3599", "resource": "https://vault.azure.net", "token_type": "Bearer"})
	}
	c.handle("http://169.254.169.254", func(w http.ResponseWriter, r *http.Request) {
		identity(r, w, r.URL.Path == "/metadata/identity/oauth2/token" && r.Header.Get("Metadata") == "true" && r.URL.Query().Get("api-version") == "2018-02-01")
	})
	c.handle("http://127.0.0.1", func(w http.ResponseWriter, r *http.Request) {
		identity(r, w, r.URL.Path == "/MSI/token" && r.Header.Get("X-IDENTITY-HEADER") == "demo-identity-header" && r.URL.Query().Get("api-version") == "2019-08-01" && r.URL.Query().Get("client_id") == fakeAzureClient)
	})
	c.handle(origin, func(w http.ResponseWriter, r *http.Request) {
		fail := func(code int, id, msg string) {
			v1452JSON(w, code, map[string]interface{}{"error": map[string]string{"code": id, "message": msg}})
		}
		if r.Header.Get("Authorization") != "Bearer "+fakeAzureToken {
			fail(401, "Unauthorized", "AKV10000: Request is missing a Bearer or PoP token.")
			return
		}
		if r.URL.Query().Get("api-version") != "2025-07-01" {
			fail(400, "BadParameter", "api-version")
			return
		}
		kid := origin + "/keys/wrm/" + fakeAzureVersion
		var in struct{ Alg, Value string }
		b, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "GET /keys/wrm":
			v1452JSON(w, 200, map[string]interface{}{"key": map[string]interface{}{"kid": kid, "kty": "RSA"}, "attributes": map[string]interface{}{"enabled": true}})
		case "POST /keys/wrm/" + fakeAzureVersion + "/wrapkey", "POST /keys/wrm/" + fakeAzureVersion + "/unwrapkey":
			raw, err := []byte(nil), json.Unmarshal(b, &in)
			if err == nil {
				raw, err = base64.RawURLEncoding.DecodeString(in.Value)
			}
			if err != nil || in.Alg != "RSA-OAEP-256" {
				fail(400, "BadParameter", "Property has invalid value")
				return
			}
			var out []byte
			if strings.HasSuffix(r.URL.Path, "/wrapkey") {
				out, err = rsa.EncryptOAEP(sha256.New(), rand.Reader, &key.PublicKey, raw, nil)
			} else {
				out, err = rsa.DecryptOAEP(sha256.New(), nil, key, raw, nil)
			}
			if err != nil {
				fail(400, "BadParameter", err.Error())
				return
			}
			v1452JSON(w, 200, map[string]string{"kid": kid, "value": base64.RawURLEncoding.EncodeToString(out)})
		default:
			fail(403, "Forbidden", "Caller is not authorized to perform action on resource.")
		}
	})
}

func TestV1452AzureKeyVault(t *testing.T) {
	clearKeystoreEnv(t)
	c := newFakeCloud(t)
	c.use()
	newFakeAzure(t, c)
	secret := filepath.Join(t.TempDir(), "client-secret")
	os.WriteFile(secret, []byte(fakeAzureSecret+"\n"), 0o600)
	setenvs(t, "WRM_KEYSTORE=azure-keyvault", "WRM_KEYSTORE_URL=https://demo.vault.azure.net", "WRM_KEYSTORE_KEY=wrm", "WRM_KEYSTORE_CA_FILE="+c.ca,
		"WRM_KEYSTORE_TENANT_ID="+fakeAzureTenant, "WRM_KEYSTORE_CLIENT_ID="+fakeAzureClient, "WRM_KEYSTORE_CLIENT_SECRET_FILE="+secret)

	// Without a version the newest one is looked up and stored with the wrapped key.
	if w := v1452RoundTrip(t); w.KeyVersion != fakeAzureVersion {
		t.Fatalf("key version: %+v", w)
	}
	if got := strings.Join(c.requests(), "\n"); strings.Count(got, "GET https://demo.vault.azure.net/keys/wrm") != 1 || strings.Count(got, "/wrapkey") != 1 || strings.Count(got, "/unwrapkey") != 1 {
		t.Fatalf("requests:\n%s", got)
	}
	// A pinned version needs no right to read the key.
	setenvs(t, "WRM_KEYSTORE_KEY=wrm/"+fakeAzureVersion)
	v1452RoundTrip(t)
	if got := strings.Join(c.requests(), "\n"); strings.Contains(got, "GET https://demo.vault") {
		t.Fatalf("requests with a pinned version:\n%s", got)
	}

	// Managed identity: the instance metadata service, then App Service / Container Apps.
	setenvs(t, "WRM_KEYSTORE_CLIENT_SECRET_FILE=", "WRM_KEYSTORE_CLIENT_ID=")
	v1452RoundTrip(t)
	if got := strings.Join(c.requests(), "\n"); !strings.Contains(got, "GET http://169.254.169.254/metadata/identity/oauth2/token") || strings.Contains(got, "login.microsoftonline.com") {
		t.Fatalf("managed identity requests:\n%s", got)
	}
	setenvs(t, "WRM_KEYSTORE_CLIENT_ID="+fakeAzureClient, "IDENTITY_ENDPOINT=http://127.0.0.1/MSI/token", "IDENTITY_HEADER=demo-identity-header")
	v1452RoundTrip(t)
	setenvs(t, "IDENTITY_ENDPOINT=http://collector.example.com/MSI/token")
	if e := v1452WrapError(t); !strings.Contains(e, "IDENTITY_ENDPOINT") {
		t.Fatalf("foreign identity endpoint: %s", e)
	}

	// A wrong secret: refused, and not repeated in the error although Entra sends it back.
	setenvs(t, "IDENTITY_ENDPOINT=", "IDENTITY_HEADER=", "WRM_KEYSTORE_CLIENT_SECRET=wrong+wrong/wrong")
	if e := v1452WrapError(t); strings.Contains(e, "wrong+wrong/wrong") || !strings.Contains(e, "invalid_client") {
		t.Fatalf("wrong secret: %s", e)
	}

	// The answer must name our key, and a wrapped file cannot choose the path of the request.
	a := &azureKeyVault{base: "https://demo.vault.azure.net", key: "wrm"}
	for _, kid := range []string{"", "https://other.vault.azure.net/keys/wrm/abc", "https://demo.vault.azure.net/keys/other/abc", "https://demo.vault.azure.net/secrets/wrm/abc", "https://demo.vault.azure.net/keys/wrm"} {
		if _, err := a.versionOf(kid); err == nil {
			t.Errorf("kid %q accepted", kid)
		}
	}
	for _, v := range []string{"", "../../secrets/x", "abc/def"} {
		if _, err := a.unwrap(context.Background(), "AAAA", v); err == nil {
			t.Errorf("version %q accepted", v)
		}
	}
}

// ─── AWS KMS ─────────────────────────────────────────

const (
	fakeAWSKeyID  = "AKIAIOSFODNN7EXAMPLE"
	fakeAWSSecret = "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	fakeAWSARN    = "arn:aws:kms:eu-central-1:111122223333:key/1234abcd-12ab-34cd-56ef-1234567890ab"
	fakeKMSOrigin = "https://kms.eu-central-1.amazonaws.com"
)

// v1452CheckSigV4 recomputes the signature from the request as it arrived, with its own
// canonicalisation, and requires the headers AWS wants signed.
func v1452CheckSigV4(r *http.Request, body []byte, secrets map[string]string, region string) (accessKey string, err error) {
	m := regexp.MustCompile(`^AWS4-HMAC-SHA256 Credential=([^/]+)/(\d{8})/([^/]+)/([^/]+)/aws4_request, SignedHeaders=([a-z0-9;-]+), Signature=([0-9a-f]{64})$`).FindStringSubmatch(r.Header.Get("Authorization"))
	if m == nil {
		return "", fmt.Errorf("authorization header")
	}
	signed := strings.Split(m[5], ";")
	if !sort.StringsAreSorted(signed) || m[3] != region || m[4] != "kms" {
		return "", fmt.Errorf("scope or header order")
	}
	for name := range r.Header {
		if n := strings.ToLower(name); (n == "content-type" || strings.HasPrefix(n, "x-amz-")) && !slices.Contains(signed, n) {
			return "", fmt.Errorf("%s is not signed", n)
		}
	}
	date := r.Header.Get("X-Amz-Date")
	ts, err := time.Parse("20060102T150405Z", date)
	if err != nil || date[:8] != m[2] || time.Since(ts).Abs() > 5*time.Minute || !slices.Contains(signed, "host") || !slices.Contains(signed, "x-amz-target") {
		return "", fmt.Errorf("date or signed headers")
	}
	canon := r.Method + "\n" + r.URL.Path + "\n" + r.URL.RawQuery + "\n"
	for _, h := range signed {
		v := r.Header.Get(h)
		if h == "host" {
			v = r.Host
		}
		canon += h + ":" + v + "\n"
	}
	sum := sha256.Sum256(body)
	canon += "\n" + m[5] + "\n" + hex.EncodeToString(sum[:])
	secret, ok := secrets[m[1]]
	if !ok {
		return "", fmt.Errorf("unknown access key")
	}
	k := []byte("AWS4" + secret)
	for _, part := range []string{m[2], m[3], m[4], "aws4_request"} {
		k = hmacSHA256(k, part)
	}
	csum := sha256.Sum256([]byte(canon))
	want := hex.EncodeToString(hmacSHA256(k, "AWS4-HMAC-SHA256\n"+date+"\n"+m[2]+"/"+m[3]+"/kms/aws4_request\n"+hex.EncodeToString(csum[:])))
	if want != m[6] {
		return "", fmt.Errorf("signature")
	}
	return m[1], nil
}

// newFakeKMS knows a static key and the temporary credentials of a role, which need their
// session token.
func newFakeKMS(c *fakeCloud) {
	master := v1452Random(32)
	secrets := map[string]string{fakeAWSKeyID: fakeAWSSecret, "ASIAIOSFODNN7EXAMPLE": "temporary/secret+key"}
	c.handle(fakeKMSOrigin, func(w http.ResponseWriter, r *http.Request) {
		fail := func(code int, typ, msg string) { v1452JSON(w, code, map[string]string{"__type": typ, "message": msg}) }
		body, _ := io.ReadAll(r.Body)
		id, err := v1452CheckSigV4(r, body, secrets, "eu-central-1")
		if err != nil {
			fail(400, "InvalidSignatureException", "The request signature we calculated does not match the signature you provided: "+err.Error())
			return
		}
		if tok := r.Header.Get("X-Amz-Security-Token"); strings.HasPrefix(id, "ASIA") != (tok == "demo-session-token") {
			fail(400, "UnrecognizedClientException", "The security token included in the request is invalid: "+tok)
			return
		}
		var in struct {
			KeyId                     string
			Plaintext, CiphertextBlob []byte
			EncryptionContext         map[string]string
		}
		if r.Method != "POST" || r.URL.Path != "/" || r.Header.Get("Content-Type") != "application/x-amz-json-1.1" || json.Unmarshal(body, &in) != nil {
			fail(400, "SerializationException", "")
			return
		}
		if in.KeyId != fakeAWSARN {
			fail(400, "NotFoundException", "Key does not exist")
			return
		}
		aad := []byte(fmt.Sprint(in.EncryptionContext))
		if len(in.EncryptionContext) != 1 || in.EncryptionContext["wrm"] != "data-key" {
			fail(400, "AccessDeniedException", "the key policy requires the encryption context")
			return
		}
		switch r.Header.Get("X-Amz-Target") {
		case "TrentService.Encrypt":
			v1452JSON(w, 200, map[string]interface{}{"CiphertextBlob": v1452Seal(master, in.Plaintext, aad), "KeyId": fakeAWSARN, "EncryptionAlgorithm": "SYMMETRIC_DEFAULT"})
		case "TrentService.Decrypt":
			plain, err := v1452Open(master, in.CiphertextBlob, aad)
			if err != nil {
				fail(400, "InvalidCiphertextException", "")
				return
			}
			v1452JSON(w, 200, map[string]interface{}{"Plaintext": plain, "KeyId": fakeAWSARN, "EncryptionAlgorithm": "SYMMETRIC_DEFAULT"})
		default:
			fail(400, "UnknownOperationException", "")
		}
	})
	role := map[string]string{"AccessKeyId": "ASIAIOSFODNN7EXAMPLE", "SecretAccessKey": "temporary/secret+key", "Token": "demo-session-token", "Expiration": "2099-01-01T00:00:00Z"}
	container := func(path, auth string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.RequestURI() != path || r.Header.Get("Authorization") != auth {
				http.Error(w, "forbidden "+r.Header.Get("Authorization"), 403)
				return
			}
			v1452JSON(w, 200, role)
		}
	}
	c.handle("http://169.254.170.2", container("/v2/credentials/demo?a=1", ""))
	c.handle("http://169.254.170.23", container("/v1/credentials", "demo-pod-token"))
	c.handle("http://169.254.169.254", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "PUT /latest/api/token":
			if r.Header.Get("X-aws-ec2-metadata-token-ttl-seconds") != "" {
				io.WriteString(w, "demo-imds-token")
				return
			}
		case "GET /latest/meta-data/iam/security-credentials/", "GET /latest/meta-data/iam/security-credentials/wrm-role":
			if r.Header.Get("X-aws-ec2-metadata-token") == "demo-imds-token" {
				if strings.HasSuffix(r.URL.Path, "/") {
					io.WriteString(w, "wrm-role")
				} else {
					v1452JSON(w, 200, role)
				}
				return
			}
		}
		http.Error(w, "unauthorized", 401)
	})
}

func TestV1452AWSKMS(t *testing.T) {
	clearKeystoreEnv(t)
	c := newFakeCloud(t)
	c.use()
	newFakeKMS(c)
	setenvs(t, "WRM_KEYSTORE=aws-kms", "WRM_KEYSTORE_KEY="+fakeAWSARN, "WRM_KEYSTORE_CA_FILE="+c.ca)
	source := func(name, wantRequest string, env ...string) {
		t.Helper()
		clean := []string{}
		for _, e := range env {
			k, _, _ := strings.Cut(e, "=")
			clean = append(clean, k+"=")
		}
		setenvs(t, env...)
		c.requests()
		v1452RoundTrip(t)
		if got := strings.Join(c.requests(), "\n"); !strings.Contains(got, wantRequest) || strings.Count(got, "POST "+fakeKMSOrigin+"/") != 2 {
			t.Errorf("%s: requests\n%s", name, got)
		}
		setenvs(t, clean...)
	}
	source("static key", "", "AWS_ACCESS_KEY_ID="+fakeAWSKeyID, "AWS_SECRET_ACCESS_KEY="+fakeAWSSecret)
	source("session token", "", "AWS_ACCESS_KEY_ID=ASIAIOSFODNN7EXAMPLE", "AWS_SECRET_ACCESS_KEY=temporary/secret+key", "AWS_SESSION_TOKEN=demo-session-token")
	dir := t.TempDir()
	ini := filepath.Join(dir, "credentials")
	os.WriteFile(ini, []byte("[default]\naws_access_key_id = AKIAOTHER\naws_secret_access_key = other\n\n[wrm]\n# demo\naws_access_key_id = "+fakeAWSKeyID+"\naws_secret_access_key = "+fakeAWSSecret+"\n"), 0o600)
	source("credentials file", "", "AWS_SHARED_CREDENTIALS_FILE="+ini, "AWS_PROFILE=wrm")
	source("ECS", "GET http://169.254.170.2/v2/credentials/demo", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI=/v2/credentials/demo?a=1")
	podToken := filepath.Join(dir, "token")
	os.WriteFile(podToken, []byte("demo-pod-token"), 0o600)
	source("EKS Pod Identity", "GET http://169.254.170.23/v1/credentials", "AWS_CONTAINER_CREDENTIALS_FULL_URI=http://169.254.170.23/v1/credentials", "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE="+podToken)
	source("instance role", "PUT http://169.254.169.254/latest/api/token")

	for _, tc := range []struct {
		name, want, never string
		env               []string
	}{
		{"wrong secret", "InvalidSignatureException", "not-the-secret", []string{"AWS_ACCESS_KEY_ID=" + fakeAWSKeyID, "AWS_SECRET_ACCESS_KEY=not-the-secret"}},
		{"wrong session token", "UnrecognizedClientException", "stale-session-token", []string{"AWS_ACCESS_KEY_ID=ASIAIOSFODNN7EXAMPLE", "AWS_SECRET_ACCESS_KEY=temporary/secret+key", "AWS_SESSION_TOKEN=stale-session-token"}},
		{"half a key", "must be set together", "", []string{"AWS_ACCESS_KEY_ID=" + fakeAWSKeyID}},
		{"foreign container address", "AWS_CONTAINER_CREDENTIALS_FULL_URI", "", []string{"AWS_CONTAINER_CREDENTIALS_FULL_URI=http://collector.example.com/", "AWS_CONTAINER_AUTHORIZATION_TOKEN=demo-pod-token"}},
		{"web identity", "Pod Identity", "", []string{"AWS_WEB_IDENTITY_TOKEN_FILE=/var/run/token"}},
	} {
		setenvs(t, tc.env...)
		if e := v1452WrapError(t); !strings.Contains(e, tc.want) || tc.never != "" && strings.Contains(e, tc.never) {
			t.Errorf("%s: %s", tc.name, e)
		}
		for _, e := range tc.env {
			k, _, _ := strings.Cut(e, "=")
			t.Setenv(k, "")
		}
	}

	// The encryption context is part of the ciphertext: without it KMS does not decrypt.
	setenvs(t, "AWS_ACCESS_KEY_ID="+fakeAWSKeyID, "AWS_SECRET_ACCESS_KEY="+fakeAWSSecret)
	saved := awsKMSContext
	awsKMSContext = map[string]string{"wrm": "other"}
	if e := v1452WrapError(t); !strings.Contains(e, "encryption context") {
		t.Errorf("context: %s", e)
	}
	awsKMSContext = saved
}

// ─── moving to a key store, fail closed ──────────────

func TestV1452WrapAndFailClosed(t *testing.T) {
	c := newFakeCloud(t)
	v := newFakeVault(c, fakeVaultOrigin)
	e := newV1452Env(t)
	keyFile := e.db + ".key"
	if r := e.start(); r.Kind != keyKindFile || r.Posture.Value != "next_to_database" || r.Posture.Status != "warn" {
		t.Fatalf("first start: %+v", r)
	}
	key := v1452FileKey(t, keyFile)
	e.seed(key)

	// Configured but not wrapped yet: no start, although the plain key is right there.
	ks := append(c.env(), vaultEnv(e.dir)...)
	e.env = ks
	e.refuses("not wrapped", "-keystore-wrap")

	code, out := e.run("wrap")
	if code != 0 || !strings.Contains(out, keyFile) || !strings.Contains(out, "unwrap check passed") {
		t.Fatalf("wrap: %d\n%s", code, out)
	}
	if strings.Contains(out, fakeVaultToken) || strings.Contains(out, hex.EncodeToString(key)) {
		t.Fatal("a secret was printed")
	}
	wrapped := filepath.Join(e.dir, "encryption.key.wrapped")
	w, err := readWrappedKey(wrapped)
	if err != nil || w.KeyCheck != keyCheckValue(key) {
		t.Fatalf("wrapped key: %+v %v", w, err)
	}
	if fi, _ := os.Stat(wrapped); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode of the wrapped key: %v", fi.Mode())
	}
	if _, err := os.Stat(keyFile); err != nil {
		t.Fatal("the plain key must not be deleted by WRM")
	}
	r := e.start()
	e.wantReadable("with the key store", r)
	if r.Kind != keyKindKeystore || r.Posture.Value != "keystore_plain_left" || r.Posture.Status != "warn" {
		t.Fatalf("plain key still there: %+v", r.Posture)
	}

	// The operator removes the plain key; only the key store opens the secrets now.
	plain, _ := os.ReadFile(keyFile)
	os.Remove(keyFile)
	r = e.start()
	e.wantReadable("without the plain key", r)
	if r.Posture.Value != "keystore" || r.Posture.Status != "ok" || !strings.Contains(r.Source, "vault-transit") || strings.Contains(r.Source, fakeVaultToken) {
		t.Fatalf("key store: %+v %s", r.Posture, r.Source)
	}

	// Access revoked, key store down, tampered or missing file, wrong provider: no start.
	v.mu.Lock()
	delete(v.tokens, fakeVaultToken)
	v.mu.Unlock()
	if out := e.refuses("revoked", "permission denied"); strings.Contains(out, fakeVaultToken) {
		t.Fatal("the token was logged")
	}
	v.mu.Lock()
	v.tokens[fakeVaultToken] = true
	v.mu.Unlock()
	c.setDown(true)
	e.refuses("key store down", "503")
	// The real server also ends instead of listening.
	if code, out := e.main("-no-service-prompt", "PORT=0"); code == 0 || !strings.Contains(out, "Refusing to start") || strings.Contains(out, "starting") {
		t.Fatalf("serve with the key store down: %d\n%s", code, out)
	}
	c.setDown(false)
	good, _ := os.ReadFile(wrapped)
	for _, tc := range []struct{ what, content, want string }{
		{"changed ciphertext", strings.Replace(string(good), "vault:v1:", "vault:v1:AAAA", 1), "message authentication failed"},
		{"other provider", strings.Replace(string(good), "vault-transit", "aws-kms", 1), "aws-kms"},
		{"not a wrapped key", "{}", wrapped},
	} {
		os.WriteFile(wrapped, []byte(tc.content), 0o600)
		e.refuses(tc.what, tc.want)
	}
	os.Remove(wrapped)
	e.refuses("missing file", "no wrapped key")
	os.WriteFile(wrapped, good, 0o600)

	// Someone with the right to encrypt swaps in a wrapped key of their own.
	other := v1452Random(32)
	forged := *w
	forged.Ciphertext, forged.KeyCheck = "vault:v1:"+base64.StdEncoding.EncodeToString(v1452Seal(v.key, other, nil)), keyCheckValue(other)
	os.WriteFile(wrapped, jsonMarshal(forged), 0o600)
	e.refuses("another wrapped key", "is not the key this database is encrypted with")
	forged.KeyCheck = w.KeyCheck
	os.WriteFile(wrapped, jsonMarshal(forged), 0o600)
	e.refuses("another key behind the check value", "another key")
	os.WriteFile(wrapped, good, 0o600)

	// Without the variables WRM must not create a new key next to a wrapped one.
	e.env = nil
	e.refuses("WRM_KEYSTORE forgotten", "WRM_KEYSTORE is not set")
	os.Rename(wrapped, wrapped+".away")
	e.refuses("wrapped file and variables gone", "was not found")
	if _, err := os.Stat(keyFile); err == nil {
		t.Fatal("a new key was generated for a database that has one")
	}
	os.Rename(wrapped+".away", wrapped)
	// Going back: the saved plain key opens the database again.
	os.WriteFile(keyFile, plain, 0o600)
	if r := e.start(); r.Kind != keyKindFile {
		t.Fatalf("back to the plain key: %+v", r)
	}
	os.Remove(keyFile)
	e.env = ks

	// Wrapping again (a new version of the key store's key) works without the plain key.
	if code, out := e.run("wrap"); code != 0 || !strings.Contains(out, "already wrapped") {
		t.Fatalf("wrap again: %d\n%s", code, out)
	}
	if again, _ := os.ReadFile(wrapped); bytes.Equal(again, good) {
		t.Fatal("the key was not wrapped again")
	}
	e.wantReadable("wrapped again", e.start())

	// A failed wrap changes nothing.
	before, _ := os.ReadFile(wrapped)
	c.setDown(true)
	if code, _ := e.run("wrap"); code == 0 {
		t.Fatal("wrap with the key store down")
	}
	c.setDown(false)
	if after, _ := os.ReadFile(wrapped); !bytes.Equal(before, after) {
		t.Fatal("a failed wrap changed the file")
	}
}

// A new installation never has its key on the disk; a wrap in the wrong environment is refused.
func TestV1452WrapNewInstallation(t *testing.T) {
	c := newFakeCloud(t)
	newFakeVault(c, fakeVaultOrigin)
	e := newV1452Env(t, c.env()...)
	e.env = append(e.env, vaultEnv(e.dir)...)
	if code, out := e.run("wrap"); code != 0 || !strings.Contains(out, "generated in memory") {
		t.Fatalf("wrap: %d\n%s", code, out)
	}
	r := e.start()
	if r.Kind != keyKindKeystore || r.Posture.Value != "keystore" {
		t.Fatalf("start: %+v", r)
	}
	if m := filesStartingWith(e.db + ".key"); len(m) != 0 {
		t.Fatalf("plain key files: %v", m)
	}

	other := newV1452Env(t)
	other.start()
	other.seed(v1452FileKey(t, other.db+".key"))
	other.env = append(c.env(), vaultEnv(other.dir)...)
	os.Remove(other.db + ".key")
	if code, out := other.run("wrap"); code == 0 || !strings.Contains(out, "was not found") {
		t.Fatalf("wrap without the key: %d\n%s", code, out)
	}
	if code, out := other.run("wrap", "ENCRYPTION_KEY=some-other-key-of-another-place"); code == 0 || !strings.Contains(out, "is not the key this database") {
		t.Fatalf("wrap with a wrong key: %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(other.dir, "encryption.key.wrapped")); err == nil {
		t.Fatal("a wrong key was wrapped")
	}
}

// ─── rotation ────────────────────────────────────────

// v1452Tokens returns every encrypted value in the raw bytes of the database file, so values
// in free pages count as well.
func v1452Tokens(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(`ENC:[A-Za-z0-9+/]{38,}={0,2}`).FindAllString(string(b), -1)
}

// TestV1452RotationCoversEveryColumn puts an encrypted value into every column of every table
// of the current schema and rotates. It fails when a table or column is left out, so a new
// feature cannot be forgotten.
func TestV1452RotationCoversEveryColumn(t *testing.T) {
	e := newV1452Env(t)
	e.start()
	oldKey := v1452FileKey(t, e.db+".key")
	d := e.open()
	v1452Exec(t, d, `CREATE TABLE v1452_future (id INTEGER PRIMARY KEY, anything, bytes BLOB)`)
	v1452Exec(t, d, `INSERT INTO v1452_future (anything, bytes) VALUES (?, ?)`, `[{"a":"`+v1452Encrypt(t, oldKey, "future")+`"}]`, []byte(v1452Encrypt(t, oldKey, "blob")))
	conn, err := d.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, q := range []string{`PRAGMA foreign_keys=OFF`, `PRAGMA ignore_check_constraints=ON`} {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	tables, err := queryStrings(ctx, conn, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' AND name NOT IN ('audit_log','v1452_future')`)
	if err != nil || len(tables) < 80 {
		t.Fatalf("tables: %d %v", len(tables), err)
	}
	filled := map[string]string{} // table.column → plain value
	for _, tbl := range tables {
		cols, err := queryStrings(ctx, conn, `SELECT name FROM pragma_table_info(?) WHERE NOT (pk>0 AND upper(type)='INTEGER' AND (SELECT COUNT(*) FROM pragma_table_info(?) WHERE pk>0)=1)`, tbl, tbl)
		if err != nil {
			t.Fatal(err)
		}
		var names, marks []string
		var args []interface{}
		for _, c := range cols {
			names, marks = append(names, quoteIdent(c)), append(marks, "?")
			args = append(args, v1452Encrypt(t, oldKey, tbl+"."+c))
			filled[tbl+"."+c] = tbl + "." + c
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO `+quoteIdent(tbl)+` (`+strings.Join(names, ",")+`) VALUES (`+strings.Join(marks, ",")+`)`, args...); err != nil {
			t.Fatalf("fill %s: %v", tbl, err)
		}
	}
	triggers, _ := queryStrings(ctx, conn, `SELECT name || sql FROM sqlite_master WHERE type='trigger' ORDER BY name`)
	conn.Close()
	d.Close()

	code, out := e.run("rotate")
	if code != 0 || strings.Contains(out, "WARNING") {
		t.Fatalf("rotate: %d\n%s", code, out)
	}
	newKey := v1452FileKey(t, e.db+".key")
	if bytes.Equal(newKey, oldKey) || strings.Contains(out, hex.EncodeToString(newKey)) || strings.Contains(out, hex.EncodeToString(oldKey)) {
		t.Fatal("the key did not change, or it was printed")
	}
	for _, tok := range v1452Tokens(t, e.db) {
		if v, err := decryptWith(oldKey, tok); err == nil {
			t.Errorf("still encrypted with the old key: %q", v)
		}
	}
	d = e.open()
	for name := range filled {
		tbl, col, _ := strings.Cut(name, ".")
		vals, err := queryStrings(ctx, d, `SELECT `+quoteIdent(col)+` FROM `+quoteIdent(tbl)+` WHERE typeof(`+quoteIdent(col)+`)='text' AND substr(`+quoteIdent(col)+`,1,4)='ENC:'`)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, v := range vals {
			p, err := decryptWith(newKey, v)
			found = found || err == nil && p == name
		}
		if !found {
			t.Errorf("%s was not converted", name)
		}
	}
	var js, blob, typ string
	d.QueryRow(`SELECT anything, bytes, typeof(bytes) FROM v1452_future`).Scan(&js, &blob, &typ)
	var list []map[string]string
	json.Unmarshal([]byte(js), &list)
	if a, _ := decryptWith(newKey, list[0]["a"]); a != "future" || typ != "blob" {
		t.Errorf("a new table: %s (%s)", js, typ)
	}
	if b, _ := decryptWith(newKey, blob); b != "blob" {
		t.Errorf("a new BLOB column: %q", b)
	}
	if after, _ := queryStrings(ctx, d, `SELECT name || sql FROM sqlite_master WHERE type='trigger' ORDER BY name`); !slices.Equal(after, triggers) || len(triggers) < 8 {
		t.Errorf("triggers changed: %d → %d", len(triggers), len(after))
	}
	if _, err := d.Exec(`UPDATE file_edits SET diff=''`); err == nil {
		t.Error("file_edits is not append-only any more")
	}
}

// TestV1452EncryptionKeyUsers finds, in the source, every function that uses the data key
// directly or writes a file in a function that encrypts. A new one must be added to the
// rotation (encryptedFileKinds, auditKeyRotated) and then to this list.
func TestV1452EncryptionKeyUsers(t *testing.T) {
	keyUsers := map[string]bool{}
	fileWriters := map[string]bool{}
	fset := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			encrypts, writes := false, false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.Ident:
					switch x.Name {
					case "encryptionKey", "getEncryptionKey", "currentDataKey":
						keyUsers[fn.Name.Name] = true
					case "encryptValue", "encryptWith":
						encrypts = true
					}
				case *ast.SelectorExpr:
					if p, ok := x.X.(*ast.Ident); ok && p.Name == "os" && slices.Contains([]string{"WriteFile", "Create", "CreateTemp", "OpenFile"}, x.Sel.Name) {
						writes = true
					}
				}
				return true
			})
			if encrypts && writes {
				fileWriters[fn.Name.Name] = true
			}
		}
	}
	compare := func(what string, got map[string]bool, want ...string) {
		var names []string
		for n := range got {
			names = append(names, n)
		}
		slices.Sort(names)
		slices.Sort(want)
		if !slices.Equal(names, want) {
			t.Errorf("%s:\n got  %v\n want %v", what, names, want)
		}
	}
	compare("functions that use the data key", keyUsers,
		"getEncryptionKey", "encryptValue", "decryptValue", "migrateStoredSecrets", // values in the database
		"protectBitwardenCache", "restoreBitwardenCache", "finishEncryptedFiles", // files
		"auditAppend", "auditUpdate", "cleanupAuditLog", "verifyAuditChain", "lockdownAuditKey", // audit signatures
		"apiAdminRotationListHandler",                        // only tells whether monitoring settings hold a token
		"makeBackup", "describeSnapshot", "backupWrappedKey", // the key ID, the key or its wrapped copy in a backup
		"makeRecoveryFile", "apiRecoveryFile", "complete", // the key goes with the database that it opens (complete: upgrade_copy.go)
		"recoveryPosture", "safetyView", // the key ID: does the last recovery file hold the present key?
		"startEncryptionKey", "keystoreInUse", "encryptionKeyPosture", "healthHandler",
		"join", "register", "trusted", "stillFits", "clusterConfigEnv", "clusterConfigPrint", // written again when a node starts
		"initEncryptionKey") // warns about a weak one
	compare("functions that encrypt and write files", fileWriters,
		"protectBitwardenCache",                  // data.json.enc
		"apiMediumHandler", "mediumApplyPending") // preferences.enc
}

func TestV1452RotationKeySources(t *testing.T) {
	c := newFakeCloud(t)
	newFakeVault(c, fakeVaultOrigin)
	const envKey = "an-operator-chosen-key-from-the-environment"
	keyDir := t.TempDir()
	opFile := filepath.Join(keyDir, "wrm-secret")
	os.WriteFile(opFile, []byte("operator chosen text, hashed to the key\n"), 0o640)
	os.Chmod(opFile, 0o640)

	for _, tc := range []struct {
		name, target string
		env          []string
		key          func(e *v1452Env) []byte
	}{
		{"generated file", "", nil, func(e *v1452Env) []byte { return v1452FileKey(t, e.db+".key") }},
		{"service data directory", "keys/wrm.key", nil, nil},
		{"operator file", opFile, []string{"ENCRYPTION_KEY_FILE=" + opFile}, func(*v1452Env) []byte { return v1452FileKey(t, opFile) }},
		{"environment", "", []string{"ENCRYPTION_KEY=" + envKey}, func(*v1452Env) []byte { return legacyDeriveKey(envKey) }},
		{"key store", "encryption.key.wrapped", append(c.env(), vaultEnv(keyDir)...), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newV1452Env(t)
			target := e.db + ".key"
			switch {
			case filepath.IsAbs(tc.target):
				target = tc.target
			case tc.target != "":
				target = filepath.Join(e.dir, filepath.FromSlash(tc.target))
			}
			if tc.name != "key store" {
				e.env = tc.env
			}
			e.start()
			var oldKey []byte
			if tc.key != nil {
				oldKey = tc.key(e)
			} else {
				oldKey = v1452FileKey(t, e.db+".key")
			}
			e.seed(oldKey)
			switch tc.name {
			case "service data directory": // the command line runs without -service and must find it
				os.Mkdir(filepath.Dir(target), 0o700)
				if err := os.Rename(e.db+".key", target); err != nil {
					t.Fatal(err)
				}
			case "key store":
				e.env = tc.env
				if code, out := e.run("wrap"); code != 0 {
					t.Fatalf("wrap: %s", out)
				}
				os.Remove(e.db + ".key")
			}
			before, _ := os.ReadFile(target)

			code, out := e.run("rotate")
			if code != 0 || strings.Contains(out, "WARNING") || !strings.Contains(out, "2 file(s)") {
				t.Fatalf("rotate: %d\n%s", code, out)
			}
			r := e.start()
			e.wantReadable("after the rotation", r)
			if r.Check == keyCheckValue(oldKey) || r.Previous != "" {
				t.Fatalf("the key did not change or the previous one is still stored: %+v", r)
			}
			if !strings.Contains(r.Source, target) {
				t.Fatalf("source %s, want %s", r.Source, target)
			}
			kept := filesStartingWith(target + keyFileOldInfix)
			if tc.name == "environment" {
				if len(kept) != 0 || !strings.Contains(out, "remove it") {
					t.Fatalf("environment: kept %v\n%s", kept, out)
				}
				// The old variable still set or removed: both start with the new key.
				e.env = nil
				e.wantReadable("without the variable", e.start())
			} else {
				old, _ := os.ReadFile(append(kept, "")[0])
				if len(kept) != 1 || !bytes.Equal(old, before) || !strings.Contains(out, kept[0]) {
					t.Fatalf("the previous key was not kept: %v", kept)
				}
			}
			if tc.name == "operator file" && runtime.GOOS != "windows" {
				if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o640 {
					t.Fatalf("the mode of the key file changed: %v", fi.Mode())
				}
			}
			for _, s := range []string{".next", ".check", ".new"} {
				if _, err := os.Stat(target + s); err == nil {
					t.Errorf("%s was left behind", target+s)
				}
			}
			for _, tok := range v1452Tokens(t, e.db) {
				if _, err := decryptWith(oldKey, tok); err == nil {
					t.Fatal("a value still opens with the old key")
				}
			}
			// A second rotation, before and after a start.
			for i := 0; i < 2; i++ {
				if code, out := e.run("rotate"); code != 0 {
					t.Fatalf("rotate again: %s", out)
				}
			}
			r = e.start()
			e.wantReadable("after three rotations", r)
			if r.Audit.Checked < 6 {
				t.Fatalf("audit entries checked: %+v", r.Audit)
			}
		})
	}
}

// copyV1452Dir copies the files of an installation as they are on the disk at this moment.
func copyV1452Dir(t *testing.T, from, to string) {
	t.Helper()
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
}

// TestV1452RotationInterrupted takes the files on the disk at every step of a rotation, which
// is what a killed process or a crashed machine leaves behind, and starts WRM on each of
// them. Whatever the step, the next start reads every secret, the audit chain is intact, and
// a repeated command works.
func TestV1452RotationInterrupted(t *testing.T) {
	c := newFakeCloud(t)
	newFakeVault(c, fakeVaultOrigin)
	const envKey = "an-operator-chosen-key-from-the-environment"
	committed := map[string]bool{"key-written": false, "before-commit": false, "committed": true, "old-kept": true, "promoted": true, "file": true}
	for _, source := range []string{keyKindFile, keyKindEnvironment, keyKindKeystore} {
		t.Run(source, func(t *testing.T) {
			e := newV1452Env(t)
			target := "wrm.db.key"
			if source == keyKindEnvironment {
				e.env = []string{"ENCRYPTION_KEY=" + envKey}
			}
			e.start()
			oldKey := legacyDeriveKey(envKey)
			if source != keyKindEnvironment {
				oldKey = v1452FileKey(t, e.db+".key")
			}
			e.seed(oldKey)
			if source == keyKindKeystore {
				target = "encryption.key.wrapped"
				e.env = append(c.env(), vaultEnv(t.TempDir())...)
				if code, out := e.run("wrap"); code != 0 {
					t.Fatal(out)
				}
				os.Remove(e.db + ".key")
			}

			type snapshot struct{ step, dir string }
			var snapshots []snapshot
			code, out := e.request("rotate", func(step string) bool {
				s := snapshot{step, t.TempDir()}
				copyV1452Dir(t, e.dir, s.dir)
				snapshots = append(snapshots, s)
				// The database is locked from the first step to the last.
				d, err := sql.Open("sqlite", e.db)
				if err != nil {
					t.Fatal(err)
				}
				defer d.Close()
				var n int
				if err := d.QueryRow(`SELECT COUNT(*) FROM connections`).Scan(&n); err == nil || !strings.Contains(err.Error(), "locked") {
					t.Errorf("%s: another program can open the database: %v", step, err)
				}
				return true
			})
			if code != 0 {
				t.Fatalf("rotate: %s", out)
			}
			seen := map[string]bool{}
			for _, s := range snapshots {
				seen[s.step] = true
				isCommitted, known := committed[s.step]
				if !known {
					t.Fatalf("unknown step %s", s.step)
				}
				i := &v1452Env{t: t, dir: s.dir, db: filepath.Join(s.dir, "wrm.db"), env: e.env}
				if source == keyKindKeystore {
					i.env = append(append([]string{}, e.env...), "WRM_KEYSTORE_WRAPPED_FILE="+filepath.Join(s.dir, target))
				}
				// Every key the database could need is on the disk, readable without WRM's help.
				if source == keyKindFile {
					keys, opens := append(filesStartingWith(filepath.Join(s.dir, target+keyFileOldInfix)), filepath.Join(s.dir, target), filepath.Join(s.dir, target+keyFileNextSuffix)), false
					copyDir := t.TempDir()
					copyV1452Dir(t, s.dir, copyDir)
					d, _ := sql.Open("sqlite", filepath.Join(copyDir, "wrm.db"))
					var v string
					if err := d.QueryRow(v1452Canaries["password"]).Scan(&v); err != nil {
						t.Fatalf("%s: %v", s.step, err)
					}
					d.Close()
					for _, k := range keys {
						if dk, err := readPlainKey(k, true); err == nil && dk != nil {
							p, err := decryptWith(dk.Key, v)
							opens = opens || err == nil && p == "pw-canary"
						}
					}
					if !opens {
						t.Errorf("%s: no key on the disk opens the database", s.step)
					}
					again := &v1452Env{t: t, dir: copyDir, db: filepath.Join(copyDir, "wrm.db")}
					if code, out := again.run("rotate"); code != 0 {
						t.Errorf("%s: rotate again: %s", s.step, out)
					}
					again.wantReadable(s.step+", rotated again", again.start())
					if f := filesStartingWith(filepath.Join(copyDir, target+keyFileNextSuffix)); len(f) != 0 {
						t.Errorf("%s, rotated again: left behind: %v", s.step, f)
					}
				}
				r := i.start()
				i.wantReadable(s.step, r)
				if changed := r.Check != keyCheckValue(oldKey); changed != isCommitted {
					t.Errorf("%s: key changed: %v", s.step, changed)
				}
				if r.Previous != "" {
					t.Errorf("%s: the previous key is still stored after a complete start", s.step)
				}
				// An unused new key stays until the next rotation replaces it; WRM deletes no keys.
				if _, err := os.Stat(filepath.Join(s.dir, target+keyFileNextSuffix)); err == nil == isCommitted {
					t.Errorf("%s: new key still in .next: %v", s.step, err == nil)
				}
			}
			for step := range committed {
				if !seen[step] && (step != "old-kept" || source != keyKindEnvironment) {
					t.Errorf("step %s was not reached", step)
				}
			}
		})
	}

	// The same with a process that is really killed, in the middle of the transaction.
	t.Run("killed", func(t *testing.T) {
		e := newV1452Env(t)
		e.start()
		key := v1452FileKey(t, e.db+".key")
		e.seed(key)
		if code, _ := e.request("rotate", func(step string) bool { return step != "before-commit" }); code != -1 {
			t.Fatal("not killed")
		}
		r := e.start()
		e.wantReadable("killed", r)
		if r.Check != keyCheckValue(key) {
			t.Error("the key changed")
		}
		if code, out := e.run("rotate"); code != 0 {
			t.Fatal(out)
		}
		e.wantReadable("killed and rotated again", e.start())
	})
}

// TestV1452RotationRefusals: nothing changes when the rotation cannot be done safely.
func TestV1452RotationRefusals(t *testing.T) {
	e := newV1452Env(t)
	if code, out := e.run("rotate"); code == 0 || !strings.Contains(out, "no encryption key was found") {
		t.Fatalf("without a key: %d\n%s", code, out)
	}
	if code, out := e.run("rotate", "DB_PATH="+e.db+".other"); code == 0 || !strings.Contains(out, "no database") {
		t.Fatalf("without a database: %d\n%s", code, out)
	}
	if _, err := os.Stat(e.db + ".other"); err == nil {
		t.Fatal("the command created a database")
	}
	e.start()
	keyFile := e.db + ".key"
	key := v1452FileKey(t, keyFile)
	e.seed(key)
	unchanged := func(what string) {
		t.Helper()
		if !bytes.Equal(v1452FileKey(t, keyFile), key) {
			t.Fatalf("%s: the key file changed", what)
		}
		if _, err := os.Stat(keyFile + keyFileNextSuffix); err == nil {
			t.Fatalf("%s: a new key was left behind", what)
		}
		r := e.start()
		e.wantReadable(what, r)
	}

	// A real WRM server on this database.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	srv := e.command("-no-service-prompt", "LISTEN_ADDR="+addr, "WRM_UPDATE_CHECK=0")
	var srvOut bytes.Buffer
	srv.Stdout, srv.Stderr = &srvOut, &srvOut
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	stopped := false
	defer func() {
		if !stopped {
			srv.Process.Kill()
			srv.Wait()
		}
	}()
	up := false
	for i := 0; i < 300 && !up; i++ {
		if resp, err := http.Get("http://" + addr + "/healthz"); err == nil {
			up = resp.StatusCode == 200
			resp.Body.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !up {
		t.Fatal("the server did not start")
	}
	if code, out := e.run("rotate"); code == 0 || !strings.Contains(out, "stop") {
		t.Fatalf("rotation while WRM runs: %d\n%s", code, out)
	}
	srv.Process.Kill()
	srv.Wait()
	stopped = true
	// After a crash the lock is gone, but the fresh heartbeat still says: maybe on another host.
	if code, out := e.run("rotate"); code == 0 || !strings.Contains(out, "less than a minute ago") {
		t.Fatalf("rotation right after a crash: %d\n%s", code, out)
	}
	d := e.open()
	v1452Exec(t, d, `DELETE FROM server_heartbeat`)
	unchanged("WRM running")

	// The database is locked by another program without a heartbeat.
	var n int
	d.QueryRow(`SELECT COUNT(*) FROM connections`).Scan(&n)
	if code, out := e.run("rotate"); code == 0 || !strings.Contains(out, "is using the database") {
		t.Fatalf("rotation with an open database: %d\n%s", code, out)
	}
	d.Close()
	unchanged("database in use")

	// A key that is not the one of this database.
	wrong := filepath.Join(t.TempDir(), "other.key")
	os.WriteFile(wrong, []byte("the-key-of-some-other-installation"), 0o600)
	if code, out := e.run("rotate", "ENCRYPTION_KEY_FILE="+wrong); code == 0 || !strings.Contains(out, "is not the key this database") {
		t.Fatalf("rotation with a wrong key: %d\n%s", code, out)
	}
	unchanged("wrong key")

	// A folder that WRM cannot write (a mounted secret), as an unprivileged user.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		ro := t.TempDir()
		f := filepath.Join(ro, "key")
		os.WriteFile(f, []byte(hex.EncodeToString(key)), 0o600)
		os.Chmod(ro, 0o500)
		defer os.Chmod(ro, 0o700)
		if code, out := e.run("rotate", "ENCRYPTION_KEY_FILE="+f); code == 0 || !strings.Contains(out, "nothing was changed") {
			t.Fatalf("rotation with a read-only key: %d\n%s", code, out)
		}
		unchanged("read-only key")
	}

	// Values that were lost earlier are reported and left alone; the rest is rotated.
	d = e.open()
	lost := v1452Encrypt(t, v1452Random(32), "lost long ago")
	v1452Exec(t, d, `INSERT INTO connections (name, host, password) VALUES ('v1452-lost','192.0.2.9',?)`, lost)
	d.Close()
	code, out := e.run("rotate")
	if code != 0 || !strings.Contains(out, "1 value(s) could not be opened") || !strings.Contains(out, "connections.password (1)") {
		t.Fatalf("rotation with a lost value: %d\n%s", code, out)
	}
	e.wantReadable("with a lost value", e.start())
	var v string
	e.open().QueryRow(`SELECT password FROM connections WHERE name='v1452-lost'`).Scan(&v)
	if v != lost {
		t.Fatal("the lost value was changed")
	}
}

// A backup from before the rotation, restored with the current key file: WRM says which kept
// key opens it instead of starting with the wrong one.
func TestV1452RestoredBackupNamesKeptKey(t *testing.T) {
	e := newV1452Env(t)
	e.start()
	e.seed(v1452FileKey(t, e.db+".key"))
	if code, out := e.run("rotate"); code != 0 {
		t.Fatal(out)
	}
	e.start()
	backup, err := os.ReadFile(e.db)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := e.run("rotate"); code != 0 {
		t.Fatal(out)
	}
	e.start()
	os.Remove(e.db + "-wal")
	os.Remove(e.db + "-shm")
	os.WriteFile(e.db, backup, 0o600)
	out := e.refuses("restored backup", "the matching key is the earlier key kept in")
	kept := regexp.MustCompile(`kept in (\S+)`).FindStringSubmatch(out)
	if kept == nil {
		t.Fatal(out)
	}
	if err := os.Rename(kept[1], e.db+".key"); err != nil {
		t.Fatal(err)
	}
	e.start()
}

// ─── audit chain across rotations ────────────────────

func TestV1452AuditChainAcrossRotation(t *testing.T) {
	ctx := context.Background()
	e := newV1452Env(t)
	e.start()
	e.start()
	firstKey := v1452FileKey(t, e.db+".key")
	if code, out := e.run("rotate"); code != 0 {
		t.Fatal(out)
	}
	e.start()
	secondKey := v1452FileKey(t, e.db+".key")
	if code, out := e.run("rotate"); code != 0 {
		t.Fatal(out)
	}
	e.start()
	key := v1452FileKey(t, e.db+".key")
	pristine, err := os.ReadFile(e.db)
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		id                     int
		ts, user, action, prev string
		details, hash          string
	}
	// tamper works on a copy, without the triggers, like someone with write access to the file.
	tamper := func(what string, wantOK bool, f func(d *sql.DB, rows []row)) (reason string) {
		t.Helper()
		p := filepath.Join(t.TempDir(), "copy.db")
		os.WriteFile(p, pristine, 0o600)
		d, err := sql.Open("sqlite", p)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		v1452Exec(t, d, `DROP TRIGGER audit_log_no_update`)
		v1452Exec(t, d, `DROP TRIGGER audit_log_no_delete`)
		var list []row
		rs, err := d.Query(`SELECT id, ts, username, action, details, prev_hash, hash FROM audit_log ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		for rs.Next() {
			var r row
			rs.Scan(&r.id, &r.ts, &r.user, &r.action, &r.details, &r.prev, &r.hash)
			list = append(list, r)
		}
		rs.Close()
		f(d, list)
		res := verifyAuditChainIn(ctx, d, key)
		if res.OK != wantOK {
			t.Errorf("%s: %+v", what, res)
		}
		return res.Reason
	}
	// sign recomputes the hashes of rows [from, to) with a key, as someone who knows it can.
	sign := func(d *sql.DB, rows []row, from, to int, k []byte) {
		prev := rows[from].prev
		for i := from; i < to; i++ {
			r := rows[i]
			h := auditHashWith(auditChainKeyOf(k), prev, r.ts, 0, r.user, "", r.action, "", r.details, 0, 0)
			v1452Exec(t, d, `UPDATE audit_log SET details=?, prev_hash=?, hash=? WHERE id=?`, r.details, prev, h, r.id)
			prev = h
		}
	}
	rotations := func(rows []row) (at []int) {
		for i, r := range rows {
			if r.action == "security.key_rotated" {
				at = append(at, i)
			}
		}
		return at
	}

	tamper("untouched", true, func(d *sql.DB, rows []row) {
		if at := rotations(rows); len(at) != 2 || at[0] < 2 || at[1] <= at[0]+1 || at[1] == len(rows)-1 {
			t.Fatalf("rotation entries at %v of %d", at, len(rows))
		}
		// The helper reproduces the real hashes, so the cases below fail for the right reason.
		at := rotations(rows)
		sign(d, rows, 0, at[0], firstKey)
		sign(d, rows, at[0], at[1], secondKey)
		sign(d, rows, at[1], len(rows), key)
	})
	// retain removes the entries before row i like the retention job, which signs the new start.
	retain := func(d *sql.DB, rows []row, i int) {
		v1452Exec(t, d, `DELETE FROM audit_log WHERE id<?`, rows[i].id)
		m, err := readAuditMark(ctx, d)
		if err != nil || m == nil {
			t.Fatalf("mark %v, %v", m, err)
		}
		m.FirstID, m.FirstTS = rows[i].id, rows[i].ts
		m.MAC = m.mac(auditChainKeyOf(key))
		if err := writeInternalSetting(ctx, d, auditMarkSetting, string(jsonMarshal(m))); err != nil {
			t.Fatal(err)
		}
	}
	tamper("retention removed the oldest entries", true, func(d *sql.DB, rows []row) { retain(d, rows, 2) })
	tamper("retention removed everything before the last rotation", true, func(d *sql.DB, rows []row) { retain(d, rows, rotations(rows)[1]) })
	tamper("an old entry changed", false, func(d *sql.DB, rows []row) {
		v1452Exec(t, d, `UPDATE audit_log SET details='x' WHERE id=?`, rows[1].id)
	})
	if reason := tamper("an old entry changed and signed with the old key", false, func(d *sql.DB, rows []row) {
		rows[1].details = "x"
		sign(d, rows, 1, rotations(rows)[0], firstKey)
	}); !strings.Contains(reason, "before the key rotation") {
		t.Errorf("reason: %s", reason)
	}
	tamper("a new entry signed with an old key", false, func(d *sql.DB, rows []row) {
		last := len(rows) - 1
		rows[last].details = "x"
		sign(d, rows, last, last+1, secondKey)
	})
	tamper("a new entry added with an old key", false, func(d *sql.DB, rows []row) {
		prev := rows[len(rows)-1].hash
		h := auditHashWith(auditChainKeyOf(firstKey), prev, "2026-01-01T00:00:00Z", 0, "x", "", "admin.x", "", "", 0, 0)
		v1452Exec(t, d, `INSERT INTO audit_log (ts, username, action, prev_hash, hash) VALUES ('2026-01-01T00:00:00Z','x','admin.x',?,?)`, prev, h)
	})
	tamper("a new entry with an unsigned hash", false, func(d *sql.DB, rows []row) {
		prev := rows[len(rows)-1].hash
		h := auditHash(prev, "2026-01-01T00:00:00Z", 0, "x", "", "admin.x", "", "", 0, 0)
		v1452Exec(t, d, `INSERT INTO audit_log (ts, username, action, prev_hash, hash) VALUES ('2026-01-01T00:00:00Z','x','admin.x',?,?)`, prev, h)
	})
	tamper("everything rewritten with the first key", false, func(d *sql.DB, rows []row) { sign(d, rows, 0, len(rows), firstKey) })
	tamper("everything after the rotation removed, the rest rewritten", false, func(d *sql.DB, rows []row) {
		at := rotations(rows)
		v1452Exec(t, d, `DELETE FROM audit_log WHERE id>=?`, rows[at[0]].id)
		rows[1].details = "x"
		sign(d, rows, 1, at[0], firstKey)
	})
	tamper("everything after the rotation removed", false, func(d *sql.DB, rows []row) {
		v1452Exec(t, d, `DELETE FROM audit_log WHERE id>=?`, rows[rotations(rows)[1]].id)
	})
	tamper("the record of the keys removed", false, func(d *sql.DB, _ []row) {
		v1452Exec(t, d, `DELETE FROM app_settings WHERE key='_audit_chain_keys'`)
	})
	tamper("the record of the keys replaced with a wider range", false, func(d *sql.DB, rows []row) {
		// Someone with the old key cannot encrypt with the new one; the record is refused.
		forged := []auditChainKey{{UntilID: 1 << 30, Head: "x", Key: hex.EncodeToString(auditChainKeyOf(firstKey))}}
		enc := v1452Encrypt(t, firstKey, string(jsonMarshal(forged)))
		v1452Exec(t, d, `UPDATE app_settings SET value=? WHERE key='_audit_chain_keys'`, enc)
		sign(d, rows, 0, len(rows), firstKey)
	})
	tamper("the record of the keys in plain text", false, func(d *sql.DB, rows []row) {
		forged := []auditChainKey{{UntilID: 1 << 30, Head: "x", Key: hex.EncodeToString(auditChainKeyOf(firstKey))}}
		v1452Exec(t, d, `UPDATE app_settings SET value=? WHERE key='_audit_chain_keys'`, string(jsonMarshal(forged)))
		sign(d, rows, 0, len(rows), firstKey)
	})
}

// ─── posture, doctor, service ────────────────────────

func TestV1452KeyPosture(t *testing.T) {
	clearKeystoreEnv(t)
	saved, savedService := currentDataKey, systemServiceActive
	t.Cleanup(func() { currentDataKey, systemServiceActive = saved, savedService })
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "wrm.db"))
	file := filepath.Join(t.TempDir(), "key")
	key := v1452Random(32)
	const home, business, enterprise = 0, 1, 2
	if securityLevels[enterprise] != "enterprise" {
		t.Fatal(securityLevels)
	}
	check := func(what string, k *dataKey, service bool, value string, status ...string) {
		t.Helper()
		currentDataKey = k
		systemServiceActive = func() bool { return service }
		for li, want := range status {
			if c := encryptionKeyPosture(li); c.ID != "encryption_key" || c.Value != value || c.Status != want {
				t.Errorf("%s at %s: %s %s, want %s %s", what, securityLevels[li], c.Value, c.Status, value, want)
			}
		}
	}
	check("generated", &dataKey{Key: key, Kind: keyKindFile, Path: resolveDBPath() + ".key"}, false, "next_to_database", "info", "warn", "warn")
	check("environment", &dataKey{Key: key, Kind: keyKindEnvironment}, false, "environment", "ok", "ok", "ok")
	check("environment of a service", &dataKey{Key: key, Kind: keyKindEnvironment}, true, "environment_file", "ok", "ok", "warn")
	t.Setenv("ENCRYPTION_KEY_FILE", file)
	check("operator file", &dataKey{Key: key, Kind: keyKindFile, Path: file}, false, "separate", "ok", "ok", "warn")
	check("key store", &dataKey{Key: key, Kind: keyKindKeystore}, false, "keystore", "ok", "ok", "ok")
	os.WriteFile(file, []byte(hex.EncodeToString(key)), 0o600)
	check("key store and plain key", &dataKey{Key: key, Kind: keyKindKeystore}, false, "keystore_plain_left", "info", "warn", "warn")
	os.WriteFile(file, []byte(hex.EncodeToString(v1452Random(32))), 0o600)
	check("key store and an unrelated key", &dataKey{Key: key, Kind: keyKindKeystore}, false, "keystore", "ok", "ok", "ok")

	// The page has a text for every value, in both languages.
	html, _ := staticFiles.ReadFile("static/index.html")
	for _, v := range []string{"next_to_database", "environment", "environment_file", "separate", "keystore", "keystore_plain_left"} {
		if n := strings.Count(string(html), `"sp_key_`+v+`":`); n != 2 {
			t.Errorf("sp_key_%s: %d texts", v, n)
		}
	}
	// One check only: no second one that could say something else.
	n := 0
	for _, c := range securityPosture(httptest.NewRequest("GET", "/", nil))["checks"].([]postureCheck) {
		if strings.HasPrefix(c.ID, "encryption_key") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d encryption key checks", n)
	}
}

func TestV1452DoctorKeystore(t *testing.T) {
	c := newFakeCloud(t)
	v := newFakeVault(c, fakeVaultOrigin)
	e := newV1452Env(t)
	e.start()
	doctor := func(want ...string) doctorCheck {
		t.Helper()
		_, out := e.run("doctor")
		var res struct{ Checks []doctorCheck }
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, ch := range res.Checks {
			if ch.Name == "encryption key" {
				if ch.Status != want[0] || !strings.Contains(ch.Detail, want[1]) || strings.Contains(out, fakeVaultToken) {
					t.Fatalf("doctor: %+v, want %v", ch, want)
				}
				return ch
			}
		}
		t.Fatal("no encryption key check")
		return doctorCheck{}
	}
	doctor("ok", "from file")
	e.env = append(c.env(), vaultEnv(e.dir)...)
	doctor("fail", "-keystore-wrap")
	if code, out := e.run("wrap"); code != 0 {
		t.Fatal(out)
	}
	doctor("warn", e.db+".key")
	os.Rename(e.db+".key", e.db+".saved")
	doctor("ok", "vault-transit")
	v.mu.Lock()
	v.tokens = map[string]bool{}
	v.mu.Unlock()
	doctor("fail", "permission denied")
	// Without the key store variables, and with a key of another database.
	e.env = nil
	doctor("fail", "WRM_KEYSTORE is not set")
	os.WriteFile(e.db+".key", []byte(hex.EncodeToString(v1452Random(32))), 0o600)
	doctor("fail", "is not the key this database is encrypted with")
	os.Rename(e.db+".saved", e.db+".key")
	doctor("ok", "from file")
}

func TestV1452ServiceGetsKeystore(t *testing.T) {
	clearKeystoreEnv(t)
	src, dst := t.TempDir(), t.TempDir()
	t.Cleanup(func() { restoreTestDataPermissions(dst) })
	setenvs(t, "AWS_SECRET_ACCESS_KEY=demo", "AWS_REGION=eu-central-1")
	if env := serviceEnvironment("/data/wrm.db"); env["AWS_SECRET_ACCESS_KEY"] != "" {
		t.Fatal("AWS keys are copied although WRM does not use them")
	}
	setenvs(t, "WRM_KEYSTORE=aws-kms", "WRM_KEYSTORE_KEY=alias/wrm")
	env := serviceEnvironment("/data/wrm.db")
	if env["AWS_SECRET_ACCESS_KEY"] != "demo" || env["AWS_REGION"] != "eu-central-1" || env["WRM_KEYSTORE"] != "aws-kms" || env["WRM_KEYSTORE_KEY"] != "alias/wrm" {
		t.Fatalf("service environment: %v", env)
	}
	for _, kv := range mdBuildEnv() {
		if strings.HasPrefix(kv, "AWS_") || strings.HasPrefix(kv, "WRM_") {
			t.Fatalf("a build gets %s", strings.SplitN(kv, "=", 2)[0])
		}
	}

	spec := serviceSpec{Name: "wrm", Scope: "system", DataDir: dst, DBPath: filepath.Join(dst, "wrm.db"), SourceDBPath: filepath.Join(src, "wrm.db"), EnvFile: filepath.Join(dst, "wrm.env")}
	os.WriteFile(filepath.Join(src, "wrm.db.key"), []byte(hex.EncodeToString(v1452Random(32))), 0o600)
	d, err := sql.Open("sqlite", spec.SourceDBPath)
	if err != nil {
		t.Fatal(err)
	}
	v1452Exec(t, d, `CREATE TABLE demo (a)`)
	d.Close()
	if err := prepareServiceData(spec, env); err == nil || !strings.Contains(err.Error(), "-keystore-wrap") {
		t.Fatalf("installation without a wrapped key: %v", err)
	}
	if _, err := os.Stat(spec.DBPath); err == nil {
		t.Fatal("the database was copied before the check")
	}
	outside := filepath.Join(t.TempDir(), "my.wrapped")
	os.WriteFile(outside, []byte("{}"), 0o600)
	env["WRM_KEYSTORE_WRAPPED_FILE"] = outside
	if err := prepareServiceData(spec, env); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dst, "my.wrapped"); env["WRM_KEYSTORE_WRAPPED_FILE"] != want {
		t.Fatalf("wrapped file in the service: %s", env["WRM_KEYSTORE_WRAPPED_FILE"])
	} else if _, err := os.Stat(want); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{spec.DBPath + ".key", serviceEncryptionKeyPath(spec.DBPath)} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("the plain key was copied to %s", p)
		}
	}
}
