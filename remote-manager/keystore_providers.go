package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// ─── KEY STORE PROVIDERS ─────────────────────────────
//
// Three small clients that wrap and unwrap the data key (keystore.go): HashiCorp Vault
// Transit (and compatible servers), Azure Key Vault and AWS KMS. Plain net/http without
// SDKs. Rules for all of them:
//   - TLS is always verified; WRM_KEYSTORE_CA_FILE adds a private CA, nothing turns it off.
//     Only the credential endpoints that clouds serve on link-local addresses use HTTP;
//   - redirects are never followed: they would carry the token to another host;
//   - tokens and client secrets come from a file or the environment, are sent only to the
//     configured host and are removed from every error text.

// keyWrapper wraps and unwraps the data key with a key that never leaves the key store.
type keyWrapper interface {
	// wrap returns the ciphertext and the version of the key that was used (or "").
	wrap(ctx context.Context, key []byte) (ciphertext, version string, err error)
	unwrap(ctx context.Context, ciphertext, version string) ([]byte, error)
}

// keystoreError is an answer of the key store. Transient errors are tried again at start.
type keystoreError struct {
	msg       string
	transient bool
}

func (e *keystoreError) Error() string { return e.msg }

func keystoreTransient(err error) bool {
	var ke *keystoreError
	return errors.As(err, &ke) && ke.transient
}

// keystoreDial and keystoreProxy are variables so tests can answer for the real host names.
var (
	keystoreDial  = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	keystoreProxy = http.ProxyFromEnvironment
)

const keystoreMaxBody = 1 << 20

func keystoreNoRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// keystoreHTTPClient is the client for the key store itself: verified TLS, an outbound proxy
// from the environment (it sees only the TLS stream) and no redirects.
func keystoreHTTPClient(caFile string) (*http.Client, error) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pemData, err := os.ReadFile(caFile) // #nosec G304 G703 -- operator-supplied WRM_KEYSTORE_CA_FILE
		if err != nil {
			return nil, fmt.Errorf("WRM_KEYSTORE_CA_FILE: %v", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemData) {
			return nil, fmt.Errorf("WRM_KEYSTORE_CA_FILE %s contains no PEM certificate", caFile)
		}
		cfg.RootCAs = pool
	}
	return &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: keystoreNoRedirect,
		Transport: &http.Transport{
			Proxy: keystoreProxy,
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return keystoreDial(ctx, network, addr)
			},
			TLSClientConfig:     cfg,
			TLSHandshakeTimeout: 10 * time.Second,
			DisableKeepAlives:   true,
		},
	}, nil
}

// keystoreMetadataClient reaches the credential endpoints of the cloud platform on this
// machine (managed identity, container and instance roles): never through a proxy.
func keystoreMetadataClient() *http.Client {
	return &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: keystoreNoRedirect,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				return keystoreDial(ctx, network, addr)
			},
			TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
			DisableKeepAlives: true,
		},
	}
}

// keystoreSend sends one request and returns the body of a 2xx answer. what names the call in
// errors; secrets are the values that must never appear in them; reason extracts the
// provider's message from an error body.
func keystoreSend(c *http.Client, r *http.Request, what string, secrets []string, reason func([]byte) string) ([]byte, error) {
	clean := func(s string) string { return keystoreRedact(s, secrets) }
	resp, err := c.Do(r) // #nosec G704 -- operator-configured key store address (environment) or a fixed cloud credential endpoint
	if err != nil {
		// A certificate that does not verify stays wrong; everything else may be the network.
		var certErr *tls.CertificateVerificationError
		return nil, &keystoreError{msg: clean(fmt.Sprintf("%s: %v", what, err)), transient: !errors.As(err, &certErr)}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, keystoreMaxBody))
	if err != nil {
		return nil, &keystoreError{msg: clean(fmt.Sprintf("%s: read the answer: %v", what, err)), transient: true}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return body, nil
	}
	msg := fmt.Sprintf("%s: HTTP %d", what, resp.StatusCode)
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		msg += ": the server answers with a redirect, which is not followed (use the final address)"
	case reason != nil:
		if s := strings.TrimSpace(reason(body)); s != "" {
			msg += ": " + truncateStr(strings.Join(strings.Fields(s), " "), 300)
		}
	}
	transient := resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusGone ||
		strings.Contains(msg, "ThrottlingException")
	return nil, &keystoreError{msg: clean(msg), transient: transient}
}

func keystoreRedact(s string, secrets []string) string {
	for _, v := range secrets {
		if len(v) >= 4 {
			s = strings.ReplaceAll(s, v, "[redacted]")
			s = strings.ReplaceAll(s, url.QueryEscape(v), "[redacted]")
		}
	}
	return s
}

// keystoreSecret reads a secret from the file named by fileVar or from envVar. The file wins,
// so a short-lived token that an agent renews is read fresh on every use.
func keystoreSecret(fileVar, envVar string) (string, error) {
	if p := strings.TrimSpace(os.Getenv(fileVar)); p != "" {
		b, err := os.ReadFile(p) // #nosec G304 G703 -- operator-supplied secret file path
		if err != nil {
			return "", fmt.Errorf("%s: %v", fileVar, err)
		}
		v := strings.TrimSpace(string(b))
		if v == "" {
			return "", fmt.Errorf("%s: %s is empty", fileVar, p)
		}
		return keystoreCheckSecret(v, fileVar)
	}
	return keystoreCheckSecret(strings.TrimSpace(os.Getenv(envVar)), envVar)
}

func keystoreCheckSecret(v, name string) (string, error) {
	for _, c := range v {
		if c < 0x20 || c == 0x7f {
			return "", fmt.Errorf("%s: the value contains a line break or control character", name)
		}
	}
	return v, nil
}

func keystoreJSONRequest(ctx context.Context, method, u string, body interface{}) (*http.Request, []byte, error) {
	var raw []byte
	var rd io.Reader
	if body != nil {
		var err error
		if raw, err = json.Marshal(body); err != nil {
			return nil, nil, err
		}
		rd = bytes.NewReader(raw)
	}
	r, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r, raw, nil
}

// ─── HashiCorp Vault Transit ─────────────────────────
//
//	POST /v1/auth/approle/login            {"role_id","secret_id"} → auth.client_token
//	POST /v1/<mount>/encrypt/<key>         {"plaintext": base64}   → data.ciphertext ("vault:v1:…")
//	POST /v1/<mount>/decrypt/<key>         {"ciphertext"}          → data.plaintext (base64)
//
// https://developer.hashicorp.com/vault/api-docs/secret/transit

type vaultTransit struct {
	base      string // https://vault.example.com:8200
	mount     string
	key       string
	namespace string
	http      *http.Client
}

func vaultErrorText(b []byte) string {
	var e struct {
		Errors []string `json:"errors"`
	}
	if json.Unmarshal(b, &e) != nil {
		return ""
	}
	return strings.Join(e.Errors, "; ")
}

func (v *vaultTransit) post(ctx context.Context, token, path string, body, out interface{}, secrets []string) error {
	r, _, err := keystoreJSONRequest(ctx, http.MethodPost, v.base+"/v1/"+path, body)
	if err != nil {
		return err
	}
	if token != "" {
		r.Header.Set("X-Vault-Token", token)
	}
	if v.namespace != "" {
		r.Header.Set("X-Vault-Namespace", v.namespace)
	}
	r.Header.Set("X-Vault-Request", "true") // required by a Vault Proxy with require_request_header
	b, err := keystoreSend(v.http, r, "Vault "+path, append(secrets, token), vaultErrorText)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if json.Unmarshal(b, out) != nil {
		return &keystoreError{msg: "Vault " + path + ": the answer is not the expected JSON"}
	}
	return nil
}

// login returns a token and a function that gives an AppRole token back.
func (v *vaultTransit) login(ctx context.Context) (string, func(), error) {
	roleID := strings.TrimSpace(os.Getenv("WRM_KEYSTORE_ROLE_ID"))
	if roleID == "" {
		token, err := keystoreSecret("WRM_KEYSTORE_TOKEN_FILE", "WRM_KEYSTORE_TOKEN")
		if err != nil {
			return "", nil, err
		}
		if token == "" {
			return "", nil, errors.New("no Vault login: set WRM_KEYSTORE_TOKEN_FILE, or WRM_KEYSTORE_ROLE_ID with WRM_KEYSTORE_SECRET_ID_FILE")
		}
		return token, func() {}, nil
	}
	secretID, err := keystoreSecret("WRM_KEYSTORE_SECRET_ID_FILE", "WRM_KEYSTORE_SECRET_ID")
	if err != nil {
		return "", nil, err
	}
	in := map[string]string{"role_id": roleID}
	if secretID != "" { // a role with bind_secret_id=false (bound to addresses) has none
		in["secret_id"] = secretID
	}
	var res struct {
		Auth struct {
			ClientToken string `json:"client_token"`
		} `json:"auth"`
	}
	if err := v.post(ctx, "", "auth/approle/login", in, &res, []string{secretID, roleID}); err != nil {
		return "", nil, err
	}
	if res.Auth.ClientToken == "" {
		return "", nil, &keystoreError{msg: "Vault auth/approle/login: the answer has no client token"}
	}
	token := res.Auth.ClientToken
	return token, func() {
		// Best effort: the token is not needed any more. A batch token cannot be revoked and
		// ends by its TTL.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = v.post(rctx, token, "auth/token/revoke-self", nil, nil, nil)
	}, nil
}

func (v *vaultTransit) wrap(ctx context.Context, key []byte) (string, string, error) {
	token, done, err := v.login(ctx)
	if err != nil {
		return "", "", err
	}
	defer done()
	plain := base64.StdEncoding.EncodeToString(key)
	var res struct {
		Data struct {
			Ciphertext string `json:"ciphertext"`
		} `json:"data"`
	}
	if err := v.post(ctx, token, v.mount+"/encrypt/"+v.key, map[string]string{"plaintext": plain}, &res, []string{plain}); err != nil {
		return "", "", err
	}
	if !strings.HasPrefix(res.Data.Ciphertext, "vault:v") {
		return "", "", &keystoreError{msg: "Vault " + v.mount + "/encrypt/" + v.key + ": the answer has no ciphertext"}
	}
	return res.Data.Ciphertext, "", nil // the key version is part of the ciphertext
}

func (v *vaultTransit) unwrap(ctx context.Context, ciphertext, _ string) ([]byte, error) {
	token, done, err := v.login(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	var res struct {
		Data struct {
			Plaintext string `json:"plaintext"`
		} `json:"data"`
	}
	if err := v.post(ctx, token, v.mount+"/decrypt/"+v.key, map[string]string{"ciphertext": ciphertext}, &res, nil); err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(res.Data.Plaintext)
	if err != nil || len(key) == 0 {
		return nil, &keystoreError{msg: "Vault " + v.mount + "/decrypt/" + v.key + ": the answer has no plaintext"}
	}
	return key, nil
}

// ─── Azure Key Vault ─────────────────────────────────
//
//	GET  {vault}/keys/{name}?api-version=…                      → key.kid (the latest version)
//	POST {vault}/keys/{name}/{version}/wrapkey?api-version=…    {"alg","value"} → kid, value
//	POST {vault}/keys/{name}/{version}/unwrapkey?api-version=…  {"alg","value"} → kid, value
//
// value is base64url without padding.
// https://learn.microsoft.com/en-us/rest/api/keyvault/keys/wrap-key/wrap-key

const (
	azureKeyVaultAPIVersion = "2025-07-01"
	azureKeyWrapAlgorithm   = "RSA-OAEP-256"
	azureIMDSTokenURL       = "http://169.254.169.254/metadata/identity/oauth2/token" // #nosec G101 -- the fixed address of the instance metadata service, not a credential
)

// azureVaultSuffixes are the Key Vault host names of the Azure clouds and the resource a
// token must be issued for. A token is never sent to another host.
var azureVaultSuffixes = map[string]string{
	".vault.azure.net":              "https://vault.azure.net",
	".vault.azure.cn":               "https://vault.azure.cn",
	".vault.usgovcloudapi.net":      "https://vault.usgovcloudapi.net",
	".managedhsm.azure.net":         "https://managedhsm.azure.net",
	".managedhsm.azure.cn":          "https://managedhsm.azure.cn",
	".managedhsm.usgovcloudapi.net": "https://managedhsm.usgovcloudapi.net",
}

func azureResourceFor(host string) string {
	host = strings.ToLower(host)
	for suffix, resource := range azureVaultSuffixes {
		if name := strings.TrimSuffix(host, suffix); name != host && name != "" && !strings.Contains(name, ".") {
			return resource
		}
	}
	return ""
}

type azureKeyVault struct {
	base      string // https://<vault>.vault.azure.net
	resource  string
	key       string
	version   string // "" = the latest version when wrapping
	authority string
	tenant    string
	clientID  string
	http      *http.Client
}

func azureErrorText(b []byte) string {
	var kv struct {
		Error json.RawMessage `json:"error"`
		Desc  string          `json:"error_description"`
	}
	if json.Unmarshal(b, &kv) != nil {
		return ""
	}
	var obj struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(kv.Error, &obj) == nil && obj.Code != "" {
		return obj.Code + ": " + obj.Message
	}
	var code string
	_ = json.Unmarshal(kv.Error, &code)
	return strings.TrimPrefix(code+": "+kv.Desc, ": ")
}

func azureTokenFrom(b []byte, what string) (string, error) {
	var res struct {
		AccessToken string `json:"access_token"`
	}
	if json.Unmarshal(b, &res) != nil || res.AccessToken == "" {
		return "", &keystoreError{msg: what + ": the answer has no access token"}
	}
	return keystoreCheckSecret(res.AccessToken, what)
}

// token signs in with the client secret when there is one, otherwise with the managed
// identity of the machine, container app or app service.
func (a *azureKeyVault) token(ctx context.Context) (string, error) {
	secret, err := keystoreSecret("WRM_KEYSTORE_CLIENT_SECRET_FILE", "WRM_KEYSTORE_CLIENT_SECRET")
	if err != nil {
		return "", err
	}
	if secret != "" {
		if a.tenant == "" || a.clientID == "" {
			return "", errors.New("a client secret needs WRM_KEYSTORE_TENANT_ID and WRM_KEYSTORE_CLIENT_ID")
		}
		form := url.Values{"client_id": {a.clientID}, "client_secret": {secret}, "grant_type": {"client_credentials"}, "scope": {a.resource + "/.default"}}
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, a.authority+"/"+url.PathEscape(a.tenant)+"/oauth2/v2.0/token", strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		b, err := keystoreSend(a.http, r, "Microsoft Entra sign-in", []string{secret}, azureErrorText)
		if err != nil {
			return "", err
		}
		return azureTokenFrom(b, "Microsoft Entra sign-in")
	}
	q := url.Values{"resource": {a.resource}}
	if a.clientID != "" { // a user-assigned identity
		q.Set("client_id", a.clientID)
	}
	endpoint, header := os.Getenv("IDENTITY_ENDPOINT"), os.Getenv("IDENTITY_HEADER")
	if endpoint != "" && header != "" { // App Service, Container Apps
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" || !(u.Scheme == "https" || u.Scheme == "http" && isPrivateHost(u.Hostname())) {
			return "", errors.New("IDENTITY_ENDPOINT is not a local address")
		}
		q.Set("api-version", "2019-08-01")
		u.RawQuery = q.Encode()
		return a.identityToken(ctx, u.String(), "X-IDENTITY-HEADER", header)
	}
	q.Set("api-version", "2018-02-01")
	return a.identityToken(ctx, azureIMDSTokenURL+"?"+q.Encode(), "Metadata", "true")
}

func (a *azureKeyVault) identityToken(ctx context.Context, u, header, value string) (string, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil) // #nosec G704 -- the fixed metadata address, or IDENTITY_ENDPOINT limited to https and private addresses
	if err != nil {
		return "", errors.New("the managed identity address is not valid")
	}
	r.Header.Set(header, value)
	secrets := []string{}
	if value != "true" {
		secrets = append(secrets, value)
	}
	b, err := keystoreSend(keystoreMetadataClient(), r, "Azure managed identity", secrets, azureErrorText)
	if err != nil {
		return "", err
	}
	return azureTokenFrom(b, "Azure managed identity")
}

func (a *azureKeyVault) call(ctx context.Context, token, method, path string, body, out interface{}, secrets []string) error {
	r, _, err := keystoreJSONRequest(ctx, method, a.base+path+"?api-version="+azureKeyVaultAPIVersion, body)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+token)
	b, err := keystoreSend(a.http, r, "Azure Key Vault "+path, append(secrets, token), azureErrorText)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, out) != nil {
		return &keystoreError{msg: "Azure Key Vault " + path + ": the answer is not the expected JSON"}
	}
	return nil
}

var azureKeyVersionRe = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// versionOf reads the version from a key identifier and checks that it names our key.
func (a *azureKeyVault) versionOf(kid string) (string, error) {
	u, err := url.Parse(kid)
	base, _ := url.Parse(a.base)
	if err == nil && strings.EqualFold(u.Hostname(), base.Hostname()) {
		p := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(p) == 3 && p[0] == "keys" && strings.EqualFold(p[1], a.key) && azureKeyVersionRe.MatchString(p[2]) {
			return p[2], nil
		}
	}
	return "", &keystoreError{msg: "Azure Key Vault: the answer names another key"}
}

type azureKeyResult struct {
	Kid   string `json:"kid"`
	Value string `json:"value"`
}

func (a *azureKeyVault) wrap(ctx context.Context, key []byte) (string, string, error) {
	token, err := a.token(ctx)
	if err != nil {
		return "", "", err
	}
	version := a.version
	if version == "" {
		var res struct {
			Key struct {
				Kid string `json:"kid"`
			} `json:"key"`
		}
		if err := a.call(ctx, token, http.MethodGet, "/keys/"+a.key, nil, &res, nil); err != nil {
			return "", "", err
		}
		if version, err = a.versionOf(res.Key.Kid); err != nil {
			return "", "", err
		}
	}
	plain := base64.RawURLEncoding.EncodeToString(key)
	var res azureKeyResult
	if err := a.call(ctx, token, http.MethodPost, "/keys/"+a.key+"/"+version+"/wrapkey",
		map[string]string{"alg": azureKeyWrapAlgorithm, "value": plain}, &res, []string{plain}); err != nil {
		return "", "", err
	}
	if version, err = a.versionOf(res.Kid); err != nil {
		return "", "", err
	}
	if _, err := decodeBase64Any(res.Value); err != nil || res.Value == "" {
		return "", "", &keystoreError{msg: "Azure Key Vault: the answer has no wrapped key"}
	}
	return res.Value, version, nil
}

func (a *azureKeyVault) unwrap(ctx context.Context, ciphertext, version string) ([]byte, error) {
	if !azureKeyVersionRe.MatchString(version) {
		return nil, errors.New("the wrapped key file has no valid key version")
	}
	token, err := a.token(ctx)
	if err != nil {
		return nil, err
	}
	var res azureKeyResult
	if err := a.call(ctx, token, http.MethodPost, "/keys/"+a.key+"/"+version+"/unwrapkey",
		map[string]string{"alg": azureKeyWrapAlgorithm, "value": ciphertext}, &res, nil); err != nil {
		return nil, err
	}
	key, err := decodeBase64Any(res.Value)
	if err != nil || len(key) == 0 {
		return nil, &keystoreError{msg: "Azure Key Vault: the answer has no key"}
	}
	return key, nil
}

// decodeBase64Any accepts the URL and the standard alphabet, with or without padding (the
// documentation shows both in Key Vault answers).
func decodeBase64Any(s string) ([]byte, error) {
	s = strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(s, "="))
	return base64.RawURLEncoding.DecodeString(s)
}

// ─── AWS KMS ─────────────────────────────────────────
//
//	POST https://kms.<region>.amazonaws.com/   X-Amz-Target: TrentService.Encrypt | TrentService.Decrypt
//	{"KeyId","Plaintext","EncryptionContext"}      → CiphertextBlob, KeyId
//	{"KeyId","CiphertextBlob","EncryptionContext"} → Plaintext, KeyId
//
// signed with Signature Version 4 (sigV4Sign). The encryption context is authenticated with
// the ciphertext and shown in CloudTrail; a key policy can require it.
// https://docs.aws.amazon.com/kms/latest/APIReference/API_Decrypt.html

var awsKMSContext = map[string]string{"wrm": "data-key"}

const (
	awsContainerHost = "http://169.254.170.2"
	awsIMDSBase      = "http://169.254.169.254"
)

type awsKMS struct {
	endpoint string
	region   string
	key      string
	http     *http.Client
}

type awsCredentials struct {
	AccessKey    string `json:"AccessKeyId"`
	SecretKey    string `json:"SecretAccessKey"`
	SessionToken string `json:"Token"`
}

func (c awsCredentials) secrets() []string { return []string{c.SecretKey, c.SessionToken} }

func awsErrorText(b []byte) string {
	var e struct {
		Type  string `json:"__type"`
		Msg   string `json:"message"`
		MsgUp string `json:"Message"`
	}
	if json.Unmarshal(b, &e) != nil {
		return ""
	}
	if i := strings.LastIndex(e.Type, "#"); i >= 0 {
		e.Type = e.Type[i+1:]
	}
	return strings.Trim(e.Type+": "+firstNonEmpty(e.Msg, e.MsgUp), ": ")
}

// credentials follows the order of the AWS SDKs: environment, credentials file (only when
// AWS_SHARED_CREDENTIALS_FILE names one), container (ECS, EKS Pod Identity), instance role.
func (k *awsKMS) credentials(ctx context.Context) (awsCredentials, error) {
	id, secret := strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID")), strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY"))
	if id != "" && secret != "" {
		c := awsCredentials{AccessKey: id, SecretKey: secret, SessionToken: strings.TrimSpace(os.Getenv("AWS_SESSION_TOKEN"))}
		return c.checked("AWS_ACCESS_KEY_ID")
	}
	if id != "" || secret != "" {
		return awsCredentials{}, errors.New("AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY must be set together")
	}
	if p := strings.TrimSpace(os.Getenv("AWS_SHARED_CREDENTIALS_FILE")); p != "" {
		return awsCredentialsFile(p, firstNonEmpty(strings.TrimSpace(os.Getenv("AWS_PROFILE")), "default"))
	}
	if os.Getenv("AWS_WEB_IDENTITY_TOKEN_FILE") != "" {
		return awsCredentials{}, errors.New("AWS_WEB_IDENTITY_TOKEN_FILE (IAM roles for service accounts) is not supported; use EKS Pod Identity")
	}
	if rel := os.Getenv("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"); rel != "" {
		if !strings.HasPrefix(rel, "/") {
			return awsCredentials{}, errors.New("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI must start with /")
		}
		return k.containerCredentials(ctx, awsContainerHost+rel)
	}
	if full := os.Getenv("AWS_CONTAINER_CREDENTIALS_FULL_URI"); full != "" {
		if err := checkAWSContainerURI(full); err != nil {
			return awsCredentials{}, err
		}
		return k.containerCredentials(ctx, full)
	}
	if strings.EqualFold(os.Getenv("AWS_EC2_METADATA_DISABLED"), "true") {
		return awsCredentials{}, errors.New("no AWS credentials: set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY, or run with a container or instance role")
	}
	return k.instanceCredentials(ctx)
}

func (c awsCredentials) checked(what string) (awsCredentials, error) {
	if c.AccessKey == "" || c.SecretKey == "" {
		return awsCredentials{}, &keystoreError{msg: what + ": the answer has no credentials"}
	}
	for _, v := range []string{c.AccessKey, c.SecretKey, c.SessionToken} {
		if _, err := keystoreCheckSecret(v, what); err != nil {
			return awsCredentials{}, err
		}
	}
	return c, nil
}

// awsCredentialsFile reads one profile of an AWS credentials file (INI).
func awsCredentialsFile(path, profile string) (awsCredentials, error) {
	b, err := os.ReadFile(path) // #nosec G304 G703 -- operator-supplied AWS_SHARED_CREDENTIALS_FILE
	if err != nil {
		return awsCredentials{}, fmt.Errorf("AWS_SHARED_CREDENTIALS_FILE: %v", err)
	}
	var c awsCredentials
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			in = strings.TrimSpace(line[1:len(line)-1]) == profile
			continue
		}
		name, v, ok := strings.Cut(line, "=")
		if !in || !ok || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "aws_access_key_id":
			c.AccessKey = strings.TrimSpace(v)
		case "aws_secret_access_key":
			c.SecretKey = strings.TrimSpace(v)
		case "aws_session_token":
			c.SessionToken = strings.TrimSpace(v)
		}
	}
	if c.AccessKey == "" || c.SecretKey == "" {
		return awsCredentials{}, fmt.Errorf("AWS_SHARED_CREDENTIALS_FILE %s has no keys for the profile %q", path, profile)
	}
	return c.checked("AWS_SHARED_CREDENTIALS_FILE")
}

// checkAWSContainerURI allows HTTPS, and plain HTTP only to this machine and the fixed
// addresses of the ECS and EKS agents, so the authorization token stays on the host.
func checkAWSContainerURI(raw string) error {
	u, err := url.Parse(raw)
	if err == nil && u.Host != "" && u.User == nil {
		h := u.Hostname()
		ip := net.ParseIP(h)
		switch {
		case u.Scheme == "https":
			return nil
		case u.Scheme == "http" && (h == "localhost" || ip != nil && (ip.IsLoopback() ||
			ip.Equal(net.ParseIP("169.254.170.2")) || ip.Equal(net.ParseIP("169.254.170.23")) || ip.Equal(net.ParseIP("fd00:ec2::23")))):
			return nil
		}
	}
	return errors.New("AWS_CONTAINER_CREDENTIALS_FULL_URI must use https, or http to this machine or the ECS/EKS agent address")
}

func (k *awsKMS) containerCredentials(ctx context.Context, u string) (awsCredentials, error) {
	const what = "AWS container credentials"
	auth, err := keystoreSecret("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE", "AWS_CONTAINER_AUTHORIZATION_TOKEN")
	if err != nil {
		return awsCredentials{}, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil) // #nosec G704 -- the fixed ECS address, or a URI that passed checkAWSContainerURI
	if err != nil {
		return awsCredentials{}, errors.New(what + ": the address is not valid")
	}
	if auth != "" {
		r.Header.Set("Authorization", auth)
	}
	b, err := keystoreSend(keystoreMetadataClient(), r, what, []string{auth}, awsErrorText)
	if err != nil {
		return awsCredentials{}, err
	}
	var c awsCredentials
	_ = json.Unmarshal(b, &c)
	return c.checked(what)
}

var awsRoleNameRe = regexp.MustCompile(`^[A-Za-z0-9+=,.@_-]{1,128}$`)

// instanceCredentials uses the EC2 instance metadata service, version 2 only.
func (k *awsKMS) instanceCredentials(ctx context.Context) (awsCredentials, error) {
	const what = "AWS instance role"
	c := keystoreMetadataClient()
	call := func(method, path, header, value string) ([]byte, error) {
		r, err := http.NewRequestWithContext(ctx, method, awsIMDSBase+path, nil)
		if err != nil {
			return nil, err
		}
		r.Header.Set(header, value)
		secrets := []string{}
		if method == http.MethodGet {
			secrets = append(secrets, value)
		}
		return keystoreSend(c, r, what, secrets, nil)
	}
	tok, err := call(http.MethodPut, "/latest/api/token", "X-aws-ec2-metadata-token-ttl-seconds", "60")
	if err != nil {
		return awsCredentials{}, err
	}
	token, err := keystoreCheckSecret(strings.TrimSpace(string(tok)), what)
	if err != nil {
		return awsCredentials{}, err
	}
	const base = "/latest/meta-data/iam/security-credentials/"
	names, err := call(http.MethodGet, base, "X-aws-ec2-metadata-token", token)
	if err != nil {
		return awsCredentials{}, err
	}
	role, _, _ := strings.Cut(strings.TrimSpace(string(names)), "\n")
	if !awsRoleNameRe.MatchString(role) {
		return awsCredentials{}, &keystoreError{msg: what + ": the instance has no role"}
	}
	b, err := call(http.MethodGet, base+role, "X-aws-ec2-metadata-token", token)
	if err != nil {
		return awsCredentials{}, err
	}
	var creds awsCredentials
	_ = json.Unmarshal(b, &creds)
	return creds.checked(what)
}

func (k *awsKMS) call(ctx context.Context, op string, in map[string]interface{}, out interface{}, secrets []string) error {
	creds, err := k.credentials(ctx)
	if err != nil {
		return err
	}
	in["KeyId"], in["EncryptionContext"] = k.key, awsKMSContext
	r, body, err := keystoreJSONRequest(ctx, http.MethodPost, k.endpoint+"/", in)
	if err != nil {
		return err
	}
	r.Header.Set("Content-Type", "application/x-amz-json-1.1")
	r.Header.Set("X-Amz-Target", "TrentService."+op)
	if err := sigV4Sign(r, body, creds.AccessKey, creds.SecretKey, creds.SessionToken, k.region, "kms", time.Now().UTC()); err != nil {
		return err
	}
	b, err := keystoreSend(k.http, r, "AWS KMS "+op, append(secrets, creds.secrets()...), awsErrorText)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, out) != nil {
		return &keystoreError{msg: "AWS KMS " + op + ": the answer is not the expected JSON"}
	}
	return nil
}

func (k *awsKMS) wrap(ctx context.Context, key []byte) (string, string, error) {
	var res struct {
		CiphertextBlob []byte `json:"CiphertextBlob"`
	}
	plain := base64.StdEncoding.EncodeToString(key)
	if err := k.call(ctx, "Encrypt", map[string]interface{}{"Plaintext": plain}, &res, []string{plain}); err != nil {
		return "", "", err
	}
	if len(res.CiphertextBlob) == 0 {
		return "", "", &keystoreError{msg: "AWS KMS Encrypt: the answer has no ciphertext"}
	}
	return base64.StdEncoding.EncodeToString(res.CiphertextBlob), "", nil // KMS finds the key material by the ciphertext
}

func (k *awsKMS) unwrap(ctx context.Context, ciphertext, _ string) ([]byte, error) {
	var res struct {
		Plaintext []byte `json:"Plaintext"`
	}
	if err := k.call(ctx, "Decrypt", map[string]interface{}{"CiphertextBlob": ciphertext}, &res, nil); err != nil {
		return nil, err
	}
	if len(res.Plaintext) == 0 {
		return nil, &keystoreError{msg: "AWS KMS Decrypt: the answer has no plaintext"}
	}
	return res.Plaintext, nil
}
