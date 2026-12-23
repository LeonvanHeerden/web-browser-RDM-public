package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

// ─── EXTERNAL KEY STORE (envelope encryption) ────────
//
// The data key encrypts the stored secrets (security.go). By default it is a file or an
// environment variable. With WRM_KEYSTORE set, only a wrapped copy of it is on the disk
// (<data dir>/encryption.key.wrapped): at start WRM asks the key store to unwrap it and
// keeps the plain key in memory only.
//
//   - Moving to a key store does not change the data key, so no secret is encrypted again:
//     wrm -keystore-wrap wraps the current key and checks an unwrap round trip.
//   - Fail closed: with a key store configured and no unwrapped key WRM does not start.
//     There is no cached copy and no fall back to a plain key file.
//   - The settings are environment variables, because the key is needed before the settings
//     in the database can be read.
//
// Limit: a running WRM has the data key in memory. Revoking the key store stops the next
// start, not the running process.

const (
	keyKindEnvironment = "environment"
	keyKindFile        = "file"
	keyKindKeystore    = "keystore"

	keystoreVault = "vault-transit"
	keystoreAzure = "azure-keyvault"
	keystoreAWS   = "aws-kms"

	wrappedKeyFormat = "wrm-wrapped-key-1"

	// keyCheckSetting is the internal setting with the check value of the data key this
	// database is encrypted with. Every start writes it as soon as the key opens all stored
	// values (rememberDataKey); from then on a missing or another key stops the start.
	keyCheckSetting = "encryption_key_check"
	// keyIDSetting is written by a restore that does not have the key: the id of the key
	// (encryptionKeyID) from the manifest of the backup. The first start with that key replaces
	// it with the check value.
	keyIDSetting  = "encryption_key_id"
	keyCheckIsID  = "id:"
	minKeyContent = 16 // characters in a key file
)

// storedKeyCheck returns what the database says about its key: the check value, "id:" and the
// id of the key, or "" when it says nothing.
func storedKeyCheck(ctx context.Context, d dbHandle) (string, error) {
	check, err := readInternalSetting(ctx, d, keyCheckSetting)
	if err != nil || check != "" {
		return check, err
	}
	id, err := readInternalSetting(ctx, d, keyIDSetting)
	if err != nil || id == "" {
		return "", err
	}
	return keyCheckIsID + id, nil
}

// keyFits: key is the one that check names. Without a check every key does.
func keyFits(check string, key []byte) bool {
	if id, ok := strings.CutPrefix(check, keyCheckIsID); ok {
		return id == encryptionKeyID(key)
	}
	return check == "" || check == keyCheckValue(key)
}

// keystoreEnvNames are the variables of the key store (all copied into a service, service.go).
var keystoreEnvNames = []string{"WRM_KEYSTORE", "WRM_KEYSTORE_URL", "WRM_KEYSTORE_KEY", "WRM_KEYSTORE_WRAPPED_FILE", "WRM_KEYSTORE_CA_FILE",
	"WRM_KEYSTORE_MOUNT", "WRM_KEYSTORE_NAMESPACE", "WRM_KEYSTORE_TOKEN_FILE", "WRM_KEYSTORE_TOKEN",
	"WRM_KEYSTORE_ROLE_ID", "WRM_KEYSTORE_SECRET_ID_FILE", "WRM_KEYSTORE_SECRET_ID",
	"WRM_KEYSTORE_TENANT_ID", "WRM_KEYSTORE_CLIENT_ID", "WRM_KEYSTORE_CLIENT_SECRET_FILE", "WRM_KEYSTORE_CLIENT_SECRET", "WRM_KEYSTORE_AUTHORITY",
	"WRM_KEYSTORE_REGION"}

// keystoreAWSEnvNames are the standard AWS variables the aws-kms provider reads.
var keystoreAWSEnvNames = []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN",
	"AWS_SHARED_CREDENTIALS_FILE", "AWS_PROFILE", "AWS_EC2_METADATA_DISABLED"}

// keystoreServiceEnvNames are the variables an installed service needs for the key store.
// The AWS variables are copied only when WRM uses them, not whenever a shell has them.
func keystoreServiceEnvNames() []string {
	if strings.TrimSpace(os.Getenv("WRM_KEYSTORE")) == keystoreAWS {
		return append(append([]string{}, keystoreEnvNames...), keystoreAWSEnvNames...)
	}
	return keystoreEnvNames
}

// keystoreSecretEnv reports variables that hold a key store secret and must not reach a
// build or tool process. (WRM_* is removed there anyway.)
func keystoreSecretEnv(name string) bool {
	switch os.Getenv("WRM_KEYSTORE") {
	case keystoreAWS:
		return strings.HasPrefix(name, "AWS_")
	case keystoreAzure:
		return name == "IDENTITY_ENDPOINT" || name == "IDENTITY_HEADER"
	}
	return false
}

// keystoreSecretFiles are the files that hold the login of the key store.
func keystoreSecretFiles() []string {
	var out []string
	for _, n := range []string{"WRM_KEYSTORE_TOKEN_FILE", "WRM_KEYSTORE_SECRET_ID_FILE", "WRM_KEYSTORE_CLIENT_SECRET_FILE", "AWS_SHARED_CREDENTIALS_FILE"} {
		if p := strings.TrimSpace(os.Getenv(n)); p != "" && keystoreEnabled() {
			out = append(out, p)
		}
	}
	return out
}

// keystoreConfig is a configured key store.
type keystoreConfig struct {
	Provider string
	Key      string // the name shown to administrators
	Wrapped  string // path of the wrapped key file
	wrapper  keyWrapper
}

func (c *keystoreConfig) describe() string {
	return fmt.Sprintf("key store %s, key %s (wrapped key file %s)", c.Provider, c.Key, c.Wrapped)
}

func keystoreEnabled() bool { return strings.TrimSpace(os.Getenv("WRM_KEYSTORE")) != "" }

func defaultWrappedKeyPath(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "encryption.key.wrapped")
}

func wrappedKeyPath() string {
	if p := strings.TrimSpace(os.Getenv("WRM_KEYSTORE_WRAPPED_FILE")); p != "" {
		return p
	}
	return defaultWrappedKeyPath(resolveDBPath())
}

var (
	vaultKeyNameRe   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	vaultMountRe     = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]*(/[A-Za-z0-9_-][A-Za-z0-9_.-]*)*$`)
	azureKeyNameRe   = regexp.MustCompile(`^[A-Za-z0-9-]{1,127}$`)
	azureTenantRe    = regexp.MustCompile(`^[A-Za-z0-9.-]{1,253}$`)
	awsRegionRe      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)+$`)
	awsKMSKeyRe      = regexp.MustCompile(`^(arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:(key|alias)/[A-Za-z0-9/_-]{1,250}|alias/[A-Za-z0-9/_-]{1,250}|[A-Za-z0-9-]{1,128})$`)
	keystoreHTTPSURL = regexp.MustCompile(`^https://[^\s/?#@]+(/[^\s?#]*)?$`)
)

// keystoreURL reads an https address from a variable. Plain HTTP is refused: the token and
// the data key travel in these requests.
func keystoreURL(name, def string) (*url.URL, error) {
	raw := strings.TrimRight(firstNonEmpty(strings.TrimSpace(os.Getenv(name)), def), "/")
	if raw == "" {
		return nil, fmt.Errorf("%s is not set", name)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || !keystoreHTTPSURL.MatchString(raw) {
		return nil, fmt.Errorf("%s must be an https:// address without a user name, query or fragment", name)
	}
	return u, nil
}

// keystoreFromEnv reads the configuration. It returns nil without an error when no key store
// is configured; a half configured one is an error, never "no key store".
func keystoreFromEnv() (*keystoreConfig, error) {
	provider := strings.TrimSpace(os.Getenv("WRM_KEYSTORE"))
	if provider == "" {
		return nil, nil
	}
	client, err := keystoreHTTPClient(strings.TrimSpace(os.Getenv("WRM_KEYSTORE_CA_FILE")))
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(os.Getenv("WRM_KEYSTORE_KEY"))
	if key == "" {
		return nil, errors.New("WRM_KEYSTORE_KEY (the name of the key in the key store) is not set")
	}
	c := &keystoreConfig{Provider: provider, Key: key, Wrapped: wrappedKeyPath()}
	switch provider {
	case keystoreVault:
		u, err := keystoreURL("WRM_KEYSTORE_URL", "")
		if err != nil {
			return nil, err
		}
		mount := strings.Trim(firstNonEmpty(strings.TrimSpace(os.Getenv("WRM_KEYSTORE_MOUNT")), "transit"), "/")
		if !vaultKeyNameRe.MatchString(key) || !vaultMountRe.MatchString(mount) || strings.Contains(mount, "..") {
			return nil, errors.New("WRM_KEYSTORE_KEY or WRM_KEYSTORE_MOUNT contains characters Vault does not allow")
		}
		c.wrapper = &vaultTransit{base: u.String(), mount: mount, key: key, namespace: strings.TrimSpace(os.Getenv("WRM_KEYSTORE_NAMESPACE")), http: client}
	case keystoreAzure:
		u, err := keystoreURL("WRM_KEYSTORE_URL", "")
		if err != nil {
			return nil, err
		}
		resource := azureResourceFor(u.Hostname())
		if resource == "" || u.Path != "" {
			return nil, errors.New("WRM_KEYSTORE_URL must be the vault URI of an Azure Key Vault, for example https://demo.vault.azure.net")
		}
		authority, err := keystoreURL("WRM_KEYSTORE_AUTHORITY", "https://login.microsoftonline.com")
		if err != nil {
			return nil, err
		}
		name, version, pinned := strings.Cut(key, "/")
		tenant := strings.TrimSpace(os.Getenv("WRM_KEYSTORE_TENANT_ID"))
		if !azureKeyNameRe.MatchString(name) || pinned && !azureKeyVersionRe.MatchString(version) || tenant != "" && !azureTenantRe.MatchString(tenant) {
			return nil, errors.New("WRM_KEYSTORE_KEY must be the key name or name/version, and WRM_KEYSTORE_TENANT_ID a tenant ID or domain")
		}
		c.wrapper = &azureKeyVault{base: u.String(), resource: resource, key: name, version: version, authority: authority.String(),
			tenant: tenant, clientID: strings.TrimSpace(os.Getenv("WRM_KEYSTORE_CLIENT_ID")), http: client}
	case keystoreAWS:
		if !awsKMSKeyRe.MatchString(key) {
			return nil, errors.New("WRM_KEYSTORE_KEY must be the ARN, ID or alias (alias/name) of a KMS key")
		}
		region := firstNonEmpty(strings.TrimSpace(os.Getenv("WRM_KEYSTORE_REGION")), strings.TrimSpace(os.Getenv("AWS_REGION")), strings.TrimSpace(os.Getenv("AWS_DEFAULT_REGION")))
		if p := strings.Split(key, ":"); len(p) >= 6 {
			region = p[3] // the ARN names the key's region
		}
		if !awsRegionRe.MatchString(region) {
			return nil, errors.New("the AWS region is not set: use the key ARN, WRM_KEYSTORE_REGION or AWS_REGION")
		}
		def := "https://kms." + region + ".amazonaws.com"
		if strings.HasPrefix(region, "cn-") {
			def += ".cn"
		}
		u, err := keystoreURL("WRM_KEYSTORE_URL", def)
		if err != nil {
			return nil, err
		}
		if u.Path != "" {
			return nil, errors.New("WRM_KEYSTORE_URL must be a KMS endpoint without a path")
		}
		c.wrapper = &awsKMS{endpoint: u.String(), region: region, key: key, http: client}
	default:
		return nil, fmt.Errorf("WRM_KEYSTORE=%q is not known; use %s, %s or %s", provider, keystoreVault, keystoreAzure, keystoreAWS)
	}
	return c, nil
}

// Retries at start: a server that boots before its network or key store is ready waits for
// about half a minute; a refusal (permission denied, wrong key) ends at once.
var (
	keystoreAttempts = 6
	keystoreBackoff  = time.Second
)

func keystoreRetry(attempts int, op func(ctx context.Context) error) error {
	delay := keystoreBackoff
	for i := 1; ; i++ {
		timeout := 45 * time.Second
		if attempts <= 1 { // diagnostics: somebody waits for the page
			timeout = 10 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		err := op(ctx)
		cancel()
		if err == nil || i >= attempts || !keystoreTransient(err) {
			return err
		}
		log.Printf("Key store: %v; trying again in %s", err, delay)
		time.Sleep(delay)
		delay *= 2
	}
}

// ─── the wrapped key file ────────────────────────────

// wrappedKey is the content of the wrapped key file. It holds no secret: the ciphertext can
// be opened only by the key store. KeyCheck tells which data key is inside.
type wrappedKey struct {
	Format     string `json:"format"`
	Provider   string `json:"provider"`
	Key        string `json:"key"`
	KeyVersion string `json:"key_version,omitempty"`
	Ciphertext string `json:"ciphertext"`
	KeyCheck   string `json:"key_check"`
	CreatedAt  string `json:"created_at"`
}

// keyCheckValue identifies a data key without revealing it: a keyed hash of a fixed text.
func keyCheckValue(key []byte) string {
	return hex.EncodeToString(hmacSHA256(key, "wrm-data-key-check"))[:32]
}

func readWrappedKey(path string) (*wrappedKey, error) {
	b, err := os.ReadFile(path) // #nosec G304 G703 -- wrapped key file in the data directory or WRM_KEYSTORE_WRAPPED_FILE
	if err != nil {
		return nil, err
	}
	var w wrappedKey
	if json.Unmarshal(b, &w) != nil || w.Format != wrappedKeyFormat || w.Ciphertext == "" || len(w.KeyCheck) != 32 {
		return nil, fmt.Errorf("%s is not a wrapped key file", path)
	}
	return &w, nil
}

func (c *keystoreConfig) wrap(key []byte) ([]byte, error) {
	w := wrappedKey{Format: wrappedKeyFormat, Provider: c.Provider, Key: c.Key, KeyCheck: keyCheckValue(key), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	err := keystoreRetry(keystoreAttempts, func(ctx context.Context) (err error) {
		w.Ciphertext, w.KeyVersion, err = c.wrapper.wrap(ctx, key)
		return err
	})
	if err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(w, "", "  ")
	return append(b, '\n'), err
}

func (c *keystoreConfig) unwrap(w *wrappedKey, attempts int) ([]byte, error) {
	if w.Provider != c.Provider {
		return nil, fmt.Errorf("the key was wrapped by %s, but WRM_KEYSTORE is %s", w.Provider, c.Provider)
	}
	var key []byte
	err := keystoreRetry(attempts, func(ctx context.Context) (err error) {
		key, err = c.wrapper.unwrap(ctx, w.Ciphertext, w.KeyVersion)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(key) != 32 || keyCheckValue(key) != w.KeyCheck {
		return nil, errors.New("the key store returned another key than the one that was wrapped")
	}
	return key, nil
}

// ─── loading the data key ────────────────────────────

// dataKey is a loaded data key and where it came from.
type dataKey struct {
	Key       []byte
	Kind      string // keyKindEnvironment, keyKindFile, keyKindKeystore
	Path      string // the key file or the wrapped key file; "" for the environment
	Source    string // shown to administrators
	protected bool   // the key file is protected with DPAPI
}

// keyLoadOptions: a start and the commands may finish an interrupted rotation; diagnostics
// only look (readOnly) and ask the key store once.
type keyLoadOptions struct {
	readOnly bool
	attempts int
}

// loadDataKey finds the data key. check is the check value stored in the database ("" when
// there is none): with it, only the key the database is encrypted with is accepted, and a
// rotation that was interrupted after its commit is finished. It returns nil without an error
// when no key exists yet.
func loadDataKey(check string, o keyLoadOptions) (*dataKey, error) {
	if keystoreEnabled() {
		return loadKeystoreKey(check, o)
	}
	return loadPlainKey(check, o)
}

func loadKeystoreKey(check string, o keyLoadOptions) (*dataKey, error) {
	c, err := keystoreFromEnv()
	if err != nil {
		return nil, err
	}
	w, err := readWrappedKey(c.Wrapped)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	path := c.Wrapped
	if check != "" && !strings.HasPrefix(check, keyCheckIsID) && (w == nil || w.KeyCheck != check) {
		pending := followLink(c.Wrapped) + keyFileNextSuffix
		if next, nerr := readWrappedKey(pending); nerr == nil && next.KeyCheck == check {
			w, path = next, pending
		} else if w != nil {
			return nil, keyMismatchError(c.Wrapped, check)
		}
	}
	if w == nil {
		return nil, fmt.Errorf("there is no wrapped key at %s; run wrm -keystore-wrap once with the environment of the service", c.Wrapped)
	}
	key, err := c.unwrap(w, max(o.attempts, 1))
	if err != nil {
		return nil, fmt.Errorf("the key store did not unwrap %s: %w", path, err)
	}
	if !keyFits(check, key) {
		return nil, keyMismatchError(path, check)
	}
	k := &dataKey{Key: key, Kind: keyKindKeystore, Path: c.Wrapped, Source: c.describe()}
	if path != c.Wrapped && !o.readOnly {
		finishKeyFile(followLink(c.Wrapped))
	}
	return k, nil
}

// readPlainKey reads a plain key file. decode handles the DPAPI protection of generated keys.
// It returns nil without an error when the file is missing or too short to be a key.
func readPlainKey(path string, decode bool) (*dataKey, error) {
	raw, err := os.ReadFile(path) // #nosec G304 G703 -- encryption key next to the database, in the service data directory or named by the operator
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		hint := ""
		if errors.Is(err, os.ErrPermission) {
			hint = " (it must belong to the account WRM runs as)"
		}
		return nil, fmt.Errorf("cannot read encryption key file %s: %v%s", path, err, hint)
	}
	content := raw
	if decode {
		if content, err = decodeEncryptionKeyFile(raw); err != nil {
			return nil, fmt.Errorf("cannot decrypt encryption key file %s: %v (a key protected with ENCRYPTION_KEY_DPAPI=1 can only be read on the machine that created it)", path, err)
		}
	}
	if len(strings.TrimSpace(string(content))) < minKeyContent {
		return nil, nil
	}
	return &dataKey{Key: keyFromFileContent(content), Kind: keyKindFile, Path: path, Source: "file " + path, protected: !slices.Equal(content, raw)}, nil
}

// generatedKeyCandidates are the places of a generated key. A command line without -service
// also looks into the service data directory, so it finds the key of an installed service.
func generatedKeyCandidates(dbPath string) []string {
	primary, legacy := generatedKeyPaths(dbPath, systemServiceActive())
	out := []string{}
	for _, p := range []string{primary, legacy, serviceEncryptionKeyPath(dbPath)} {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// findGeneratedKey returns the generated key of this database: the first readable one when
// the database has no check value, otherwise the one that matches it.
func findGeneratedKey(check string, o keyLoadOptions) (*dataKey, error) {
	var firstErr error
	mismatch := ""
	candidates := generatedKeyCandidates(resolveDBPath())
	for _, p := range candidates {
		k, err := readPlainKey(p, true)
		switch {
		case err != nil:
			if check == "" {
				return nil, err
			}
			if firstErr == nil {
				firstErr = err
			}
		case k != nil && keyFits(check, k.Key):
			return k, nil
		case k != nil && mismatch == "":
			mismatch = p
		}
	}
	if check == "" {
		return nil, nil
	}
	for _, p := range candidates {
		if k := pendingPlainKey(p, true, check, o); k != nil {
			return k, nil
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	if mismatch != "" {
		return nil, keyMismatchError(mismatch, check)
	}
	return nil, nil
}

// pendingPlainKey returns the key of a rotation that was committed to the database but not
// yet moved to its place, and moves it there.
func pendingPlainKey(path string, decode bool, check string, o keyLoadOptions) *dataKey {
	k, err := readPlainKey(followLink(path)+keyFileNextSuffix, decode)
	if err != nil || k == nil || !keyFits(check, k.Key) {
		return nil
	}
	k.Path, k.Source = path, "file "+path
	if !o.readOnly {
		finishKeyFile(followLink(path))
	}
	return k
}

func loadPlainKey(check string, o keyLoadOptions) (*dataKey, error) {
	if v := os.Getenv("ENCRYPTION_KEY"); v != "" {
		k := &dataKey{Key: legacyDeriveKey(v), Kind: keyKindEnvironment, Source: "environment (ENCRYPTION_KEY)"}
		if keyFits(check, k.Key) {
			return k, nil
		}
		// After a rotation the key is a file: WRM cannot change its own environment.
		rotated, err := findGeneratedKey(check, o)
		if err == nil && rotated != nil {
			if !o.readOnly {
				log.Printf("WARNING: ENCRYPTION_KEY is not the key of this database (an earlier one, or one that was set later) and is ignored; the key is in %s. Remove ENCRYPTION_KEY from the environment.", rotated.Path)
			}
			return rotated, nil
		}
		return nil, keyMismatchError("ENCRYPTION_KEY", check)
	}
	if p := os.Getenv("ENCRYPTION_KEY_FILE"); p != "" {
		k, err := readPlainKey(p, false)
		if k != nil && keyFits(check, k.Key) {
			return k, nil
		}
		if check != "" {
			if next := pendingPlainKey(p, false, check, o); next != nil {
				return next, nil
			}
		}
		if k == nil {
			if err == nil {
				err = errors.New("the file is missing or too short")
			}
			return nil, fmt.Errorf("ENCRYPTION_KEY_FILE %s: cannot read a key (at least 16 characters): %v", p, err)
		}
		return nil, keyMismatchError(p, check)
	}
	k, err := findGeneratedKey(check, o)
	if k != nil || err != nil {
		return k, err
	}
	// No key anywhere. The caller decides whether a new one is right (missingKeyError).
	if _, err := os.Stat(wrappedKeyPath()); err == nil {
		return nil, fmt.Errorf("the encryption key is wrapped by a key store (%s), but WRM_KEYSTORE is not set; set the WRM_KEYSTORE variables again", wrappedKeyPath())
	}
	if check != "" {
		return nil, keyMismatchError("", check)
	}
	return nil, nil
}

// keyMismatchError explains that a key was found that is not the key of this database.
func keyMismatchError(where, check string) error {
	msg := "the key in " + where + " is not the key this database is encrypted with"
	if where == "" {
		msg = "the key this database is encrypted with was not found; " + keyPlacesText()
	}
	if !keystoreEnabled() {
		if _, err := os.Stat(wrappedKeyPath()); err == nil {
			msg += "; a wrapped key exists at " + wrappedKeyPath() + ", but WRM_KEYSTORE is not set"
		}
	}
	if p := keptKeyFile(check); p != "" {
		msg += "; the matching key is the earlier key kept in " + p + " (a restored backup from before a rotation needs it)"
	} else {
		msg += ". " + lostKeyText
	}
	return errors.New(msg)
}

// lostKeyText names the only way on when there is no copy of the key any more.
const lostKeyText = "If that key is lost for good, wrm -new-encryption-key starts over with another key; the stored passwords and keys are lost then"

// keyPlacesText says where WRM expects the key file of this database.
func keyPlacesText() string {
	paths := generatedKeyCandidates(resolveDBPath())
	where := paths[0]
	if !systemServiceActive() {
		where = restoreKeyPath(resolveDBPath()) // of a service, when the command runs on its data
	}
	text := "put your copy of it in " + where + " (owned by the account WRM runs as), or name it with ENCRYPTION_KEY_FILE or ENCRYPTION_KEY"
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() { // #nosec G703 -- key places of this installation
			if k, err := readPlainKey(p, true); err == nil && k == nil {
				text += fmt.Sprintf("; the file %s is there but holds no key (%d bytes), WRM does not overwrite it", p, fi.Size())
			}
		}
	}
	return text
}

// missingKeyError: no key was found. A new one is right only for a database that holds nothing
// encrypted with another. The public default key of old versions is known (migrateStoredSecrets).
func missingKeyError(ctx context.Context, d dbHandle) error {
	nobody := make([]byte, 32)
	if _, err := rand.Read(nobody); err != nil {
		return err
	}
	walk := newSecretWalk(nobody, nil)
	if err := walk.database(ctx, d); err != nil {
		return err
	}
	if n := walk.unreadableCount(); n > 0 {
		return fmt.Errorf("the database holds %d encrypted value(s), but their key was not found; %s. %s", n, keyPlacesText(), lostKeyText)
	}
	return nil
}

// rememberDataKey stores the check value of the key once it is certain that it belongs to this
// database, so that a missing or another key stops a later start instead of mixing the values
// of two keys. A key that opens only some of the values has a history nobody can clear up here:
// WRM starts and warns, as before.
func rememberDataKey(ctx context.Context, d dbHandle, check string, k *dataKey) error {
	if check != "" && !strings.HasPrefix(check, keyCheckIsID) {
		return nil
	}
	if check == "" {
		walk := newSecretWalk(k.Key, nil)
		strict := k.Kind == keyKindKeystore || clusterOn()
		walk.firstOnly = strict
		if err := walk.database(ctx, d); err != nil {
			if strict {
				return err
			}
			// A damaged table must not stop a WRM that ran with it: the next start tries again.
			log.Printf("WARNING: WRM could not check whether the encryption key belongs to this database: %v", err)
			return nil
		}
		lost := walk.unreadableCount()
		if walk.readable == 0 && lost > 0 {
			// Not one value: another key, unless the audit log says that it was in use here.
			used := false
			if m, err := readAuditMark(ctx, d); err != nil {
				return err
			} else if !strict {
				used = m == nil || m.signedBy(auditChainKeyOf(k.Key), nil)
			}
			if !used {
				return fmt.Errorf("the key from %s does not open any of the %d encrypted value(s) of this database: it is the key of another one. Put the right key there. %s", k.Source, lost, lostKeyText)
			}
		}
		if lost > 0 && !strict {
			return nil
		}
	}
	if err := writeInternalSetting(ctx, d, keyCheckSetting, keyCheckValue(k.Key)); err != nil {
		return err
	}
	_, err := d.ExecContext(ctx, `DELETE FROM app_settings WHERE key=?`, "_"+keyIDSetting)
	return err
}

// plainKeyLeftovers lists the places that still hold key unwrapped although a key store is used.
func plainKeyLeftovers(key []byte) []string {
	var out []string
	if v := os.Getenv("ENCRYPTION_KEY"); v != "" && keyCheckValue(legacyDeriveKey(v)) == keyCheckValue(key) {
		out = append(out, "ENCRYPTION_KEY")
	}
	places := map[string]bool{} // path → a generated key (may be DPAPI protected)
	for _, p := range generatedKeyCandidates(resolveDBPath()) {
		places[p] = true
	}
	if p := os.Getenv("ENCRYPTION_KEY_FILE"); p != "" {
		places[p] = false
	}
	for p, decode := range places {
		for _, f := range append(filesStartingWith(followLink(p)+"."), p) {
			if k, err := readPlainKey(f, decode); err == nil && k != nil && keyCheckValue(k.Key) == keyCheckValue(key) {
				out = append(out, f)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// currentDataKey is the key loaded at start (kind and place, for the posture page).
var currentDataKey *dataKey

func keystoreInUse() bool { return currentDataKey != nil && currentDataKey.Kind == keyKindKeystore }

// startEncryptionKey loads or creates the data key at start. Every error means "do not start".
func startEncryptionKey() error {
	ctx := context.Background()
	check, err := storedKeyCheck(ctx, db)
	if err != nil {
		return err
	}
	k, err := loadDataKey(check, keyLoadOptions{attempts: keystoreAttempts})
	if err != nil {
		return err
	}
	if k == nil {
		if err := missingKeyError(ctx, db); err != nil {
			return err
		}
		if k, err = generateDataKeyFile(); err != nil {
			return err
		}
	}
	if err := rememberDataKey(ctx, db, check, k); err != nil {
		return err
	}
	if k.Kind == keyKindKeystore {
		if left := plainKeyLeftovers(k.Key); len(left) > 0 {
			log.Printf("WARNING: the key store is used, but a plain encryption key still exists: %s. Keep a copy offline and remove it from this server.", strings.Join(left, ", "))
		}
	}
	encryptionKey, encryptionKeySource, currentDataKey = k.Key, k.Source, k
	return nil
}

// generateDataKeyFile creates the random key of a new installation.
func generateDataKeyFile() (*dataKey, error) {
	systemService := systemServiceActive()
	keyPath, _ := generatedKeyPaths(resolveDBPath(), systemService)
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, fmt.Errorf("cannot generate encryption key: %v", err)
	}
	protect := runtime.GOOS == "windows" && os.Getenv("ENCRYPTION_KEY_DPAPI") == "1"
	data, err := encodeEncryptionKeyFile([]byte(hex.EncodeToString(k)+"\n"), protect)
	if err != nil {
		return nil, fmt.Errorf("cannot protect the encryption key file %s: %v", keyPath, err)
	}
	if systemService {
		if err := secureServiceDir(filepath.Dir(keyPath), ""); err != nil {
			return nil, fmt.Errorf("cannot create the encryption key directory %s: %v", filepath.Dir(keyPath), err)
		}
	}
	if _, err := os.Lstat(keyPath); err == nil { // #nosec G703 -- key next to the database or in the service data directory
		return nil, fmt.Errorf("the encryption key file %s is there but holds no key, and WRM does not overwrite it. Put your copy of the key there. If there never was one (nothing in this database is encrypted), delete the file and start WRM again", keyPath)
	}
	// Complete and durable before it gets its name: an empty key file would stop the next start.
	like := resolveDBPath()
	if runtime.GOOS == "windows" {
		like = "" // the access list comes from the directory
	}
	next := keyPath + ".tmp"
	if err = writeNewKeyFile(next, data, like); err == nil {
		err = replaceFile(next, keyPath)
	}
	if err != nil {
		os.Remove(next) // #nosec G703 -- file written above
		return nil, fmt.Errorf("cannot write encryption key file %s: %v (set ENCRYPTION_KEY instead)", keyPath, err)
	}
	if systemService {
		if err := secureServiceFile(keyPath, ""); err != nil {
			return nil, fmt.Errorf("cannot protect the encryption key file %s: %v", keyPath, err)
		}
	} else {
		os.Chmod(keyPath, 0o600) // #nosec G703 -- key next to the database or in the service data directory
	}
	log.Printf("Generated a new random encryption key: %s — back it up: without it the stored passwords and keys cannot be decrypted. Keep that backup apart from database backups.", keyPath)
	return &dataKey{Key: k, Kind: keyKindFile, Path: keyPath, Source: "file " + keyPath, protected: protect}, nil
}

// ─── wrm -keystore-wrap ──────────────────────────────

// keystoreWrapCLI wraps the current data key with the configured key store. It may run while
// WRM is running: it changes no secret and never deletes the plain key.
func keystoreWrapCLI(out io.Writer) error {
	c, err := keystoreFromEnv()
	if err != nil {
		return err
	}
	if c == nil {
		return fmt.Errorf("WRM_KEYSTORE is not set; use %s, %s or %s together with the other WRM_KEYSTORE variables", keystoreVault, keystoreAzure, keystoreAWS)
	}
	dbPath := resolveDBPath()
	var d *sql.DB
	check := ""
	if d, err = openToolDB(context.Background(), false); err == nil {
		defer d.Close()
		if check, err = storedKeyCheck(context.Background(), d); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	key, origin, err := keyToWrap(c, d, check)
	if err != nil {
		return err
	}
	data, err := c.wrap(key)
	if err != nil {
		return fmt.Errorf("the key store did not wrap the key: %w", err)
	}
	like, write := c.Wrapped, writeKeyFile
	if _, err := os.Stat(like); err != nil { // #nosec G703 -- wrapped key file path
		like, write = dbPath, writeNewKeyFile
	}
	target := followLink(c.Wrapped)
	next := target + ".new"
	if err := write(next, data, like); err != nil {
		return err
	}
	// The round trip uses what is on the disk now, so a truncated or changed file is found
	// before anybody removes the plain key.
	w, err := readWrappedKey(next)
	if err == nil {
		var back []byte
		if back, err = c.unwrap(w, keystoreAttempts); err == nil && subtle.ConstantTimeCompare(back, key) != 1 {
			err = errors.New("the key store returned another key")
		}
	}
	if err != nil {
		os.Remove(next) // #nosec G703 -- file written above
		return fmt.Errorf("the unwrap check failed, nothing was changed: %w", err)
	}
	if err := replaceFile(next, target); err != nil {
		os.Remove(next) // #nosec G703 -- file written above
		return err
	}
	if d != nil && (check == "" || strings.HasPrefix(check, keyCheckIsID)) {
		// From now on a start without the key store finds out that a key is missing instead of
		// creating a new one.
		if err := writeInternalSetting(context.Background(), d, keyCheckSetting, keyCheckValue(key)); err != nil {
			return fmt.Errorf("the key is wrapped in %s, but its check value could not be stored in the database: %v", c.Wrapped, err)
		}
	}
	fmt.Fprintf(out, "The encryption key (%s) is now wrapped by %s, key %s:\n  %s\nThe unwrap check passed.\n", origin, c.Provider, c.Key, c.Wrapped)
	if left := plainKeyLeftovers(key); len(left) > 0 {
		fmt.Fprintf(out, "\nNext:\n  1. Start WRM with the same WRM_KEYSTORE variables and check the log line\n     \"Encryption key for stored secrets: key store …\".\n  2. Keep an offline copy of the plain key (it also opens old database backups), then remove it from this server.\n     WRM does not delete it:\n")
		for _, p := range left {
			fmt.Fprintf(out, "       %s\n", p)
		}
	} else {
		fmt.Fprintf(out, "No plain key is stored on this server. If the key in the key store is ever deleted, the stored secrets are lost.\n")
	}
	return nil
}

// keyToWrap returns the data key of this installation: the plain key, the key that is already
// wrapped (wrapping again uses the newest version of the key store's key), or a new key for an
// installation without a database, which then never exists unwrapped on the disk.
func keyToWrap(c *keystoreConfig, d *sql.DB, check string) ([]byte, string, error) {
	verify := func(k *dataKey) error {
		if d == nil {
			return nil
		}
		if err := keyOpensDatabase(context.Background(), d, k.Key); err != nil {
			return fmt.Errorf("the key from %s: %w. Run the command with the environment of the service (wrm -env-file FILE -keystore-wrap)", k.Source, err)
		}
		return nil
	}
	_, wrappedErr := os.Stat(c.Wrapped) // #nosec G703 -- wrapped key file path
	k, err := loadPlainKey(check, keyLoadOptions{})
	if k != nil {
		return k.Key, k.Source, verify(k)
	}
	if wrappedErr == nil {
		if k, err = loadKeystoreKey(check, keyLoadOptions{attempts: keystoreAttempts}); err != nil {
			return nil, "", err
		}
		return k.Key, "already wrapped", verify(k)
	}
	if err != nil {
		return nil, "", err
	}
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, "", err
	}
	if d != nil {
		if err := keyOpensDatabase(context.Background(), d, fresh); err != nil {
			return nil, "", errors.New("the database holds encrypted values, but its encryption key was not found; set ENCRYPTION_KEY or ENCRYPTION_KEY_FILE as the service does (wrm -env-file FILE -keystore-wrap)")
		}
	}
	return fresh, "new, generated in memory", nil
}

// runKeyCommand runs -keystore-wrap or -rotate-encryption-key for main.
func runKeyCommand(name string, cmd func(io.Writer) error) int {
	if err := cmd(os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
		return 1
	}
	return 0
}
