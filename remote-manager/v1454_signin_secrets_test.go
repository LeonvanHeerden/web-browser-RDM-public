package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// A changed setting is audited without the password in an address and without TURN credentials.
func TestV1454SettingsAuditWithoutSecrets(t *testing.T) {
	keepRoleSettings(t)
	v1454Setting(t, "update_proxy", "")
	v1454Setting(t, "ice_servers", `[]`)
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v1454-set-admin", true)
	const pw, turn = "Pr0xy-Pass-1454", "turn-cred-1454"
	body := map[string]interface{}{
		"update_proxy": "http://puser:" + pw + "@proxy.example.com:3128",
		"ice_servers":  `[{"urls":["turn:turn.example.com:3478"],"username":"demo","credential":"` + turn + `"}]`,
	}
	if code := admin.jsonDo("PUT", "/api/admin/settings", body, nil); code != 200 {
		t.Fatalf("save the settings: %d", code)
	}
	if getSetting("update_proxy") != body["update_proxy"] || !strings.Contains(getSetting("ice_servers"), turn) {
		t.Fatal("the settings themselves must keep their value")
	}
	var det string
	if err := db.QueryRow(`SELECT details FROM audit_log WHERE action='admin.settings' AND user_id=? ORDER BY id DESC LIMIT 1`, admin.userID).Scan(&det); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(det, pw) || strings.Contains(det, turn) {
		t.Errorf("secrets in the audit entry: %s", det)
	}
	for _, keep := range []string{"proxy.example.com:3128", "turn:turn.example.com:3478", "demo"} {
		if !strings.Contains(det, keep) {
			t.Errorf("the audit entry lost %s: %s", keep, det)
		}
	}
}

func TestV1454RedactDetailsAtAnyDepth(t *testing.T) {
	type inner struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	hidden := func(what string, details interface{}) {
		t.Helper()
		if s := string(jsonMarshal(redactDetails(details))); strings.Contains(s, "S3CRET") || !strings.Contains(s, "demo") {
			t.Errorf("%s: %s", what, s)
		}
	}
	hidden("top level", map[string]string{"api_token": "S3CRET", "name": "demo"})
	hidden("map in a map", map[string]interface{}{"a": map[string]string{"client_secret": "S3CRET", "name": "demo"}})
	hidden("list of maps", map[string]interface{}{"list": []map[string]interface{}{{"name": "demo", "passphrase": "S3CRET"}}})
	hidden("struct", inner{"demo", "S3CRET"})
	hidden("struct behind a pointer in a list", []interface{}{&inner{"demo", "S3CRET"}})
	hidden("list under a secret key", map[string]interface{}{"name": "demo", "token": []string{"S3CRET"}})
	hidden("raw JSON", map[string]interface{}{"name": "demo", "raw": json.RawMessage(`{"credential":"S3CRET"}`)})
	hidden("JSON in a text", map[string]string{"value": `{"name":"demo","password":"S3CRET"}`})
	hidden("address with a password", []string{"demo socks5://user:S3CRET@proxy.example.com:1080"})
	hidden("address with a token", map[string]string{"repo": "https://S3CRET@git.example.com/demo.git"})
	hidden("password with an @", map[string]string{"demo": "https://user:S3C@S3CRET@git.example.com/x"})

	// What is no secret stays as it was.
	for _, same := range []string{
		`{"big":12345678901234567890,"float":0.10,"list":[1,2],"must_change_password":true,"none":null}`,
		`{"text":"ssh://demo@host.example.com/path and mail to demo@example.com"}`,
		`{"text":"[not json] https://example.com/a@b"}`,
		`{"text":"[1, 2]"}`,
	} {
		if got := string(jsonMarshal(redactDetails(json.RawMessage(same)))); got != same {
			t.Errorf("changed:\n got %s\nwant %s", got, same)
		}
	}
	// The caller's own value is not touched.
	own := map[string]interface{}{"token": "S3CRET"}
	redactDetails(own)
	if own["token"] != "S3CRET" {
		t.Error("the caller's map was changed")
	}
}

// A short or public ENCRYPTION_KEY keeps working, and WRM says so in the posture and in wrm doctor.
func TestV1454WeakEncryptionKey(t *testing.T) {
	clearKeystoreEnv(t)
	saved, savedService := currentDataKey, systemServiceActive
	t.Cleanup(func() { currentDataKey, systemServiceActive = saved, savedService })
	t.Setenv("DB_PATH", t.TempDir()+"/wrm.db")
	for _, c := range []struct {
		key  string
		weak bool
	}{
		{"abc", true}, {strings.Repeat("k", 31), true}, {legacyDefaultEncryptionKey, true},
		{strings.Repeat("k", 32), false}, {"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", false},
	} {
		t.Setenv("ENCRYPTION_KEY", c.key)
		k, err := loadPlainKey("", keyLoadOptions{readOnly: true})
		if err != nil || string(k.Key) != string((c.key + strings.Repeat("0", 32))[:32]) {
			t.Fatalf("%q: the key must stay what it was: %v", c.key, err)
		}
		currentDataKey = k
		for _, service := range []bool{false, true} {
			systemServiceActive = func() bool { return service }
			if p := encryptionKeyPosture(0); (p.Value == "weak") != c.weak || (p.Status == "warn") != c.weak {
				t.Errorf("%q, service %v: posture %s %s", c.key, service, p.Value, p.Status)
			}
		}
		if d := doctorPlainKey(os.Getenv("DB_PATH"), true); (d.Status == "warn") != c.weak || strings.Contains(fmt.Sprint(d), c.key) {
			t.Errorf("%q: doctor %+v", c.key, d)
		}
		// Another source is not judged by a variable that is not used.
		currentDataKey = &dataKey{Key: k.Key, Kind: keyKindKeystore}
		if p := encryptionKeyPosture(0); p.Value == "weak" {
			t.Errorf("%q: the key store counts as weak", c.key)
		}
	}
	found := false
	for _, c := range securityPosture(httptest.NewRequest("GET", "/", nil))["checks"].([]postureCheck) {
		found = found || c.ID == "encryption_key"
	}
	page, _ := staticFiles.ReadFile("static/index.html")
	if !found || strings.Count(string(page), `"sp_key_weak":`) != 2 || strings.Count(string(page), `"sp_encryption_key_fix_weak":`) != 2 {
		t.Error("the weak key has no place or text on the security page")
	}
}
