package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// v14.25.0: Operator Focus — wrm doctor runs read-only diagnostics and never prints
// key material.
func TestV1425DoctorReport(t *testing.T) {
	var out bytes.Buffer
	code := runDoctor(&out, false)
	text := out.String()
	if !strings.Contains(text, "database") || !strings.Contains(text, "encryption key") || !strings.Contains(text, "web server") {
		t.Fatalf("doctor output is incomplete:\n%s", text)
	}
	if code != 0 {
		t.Fatalf("doctor reported a failure on the test installation (code %d):\n%s", code, text)
	}
	if key, err := os.ReadFile(resolveDBPath() + ".key"); err == nil {
		trimmed := strings.TrimSpace(string(key))
		if trimmed != "" && strings.Contains(text, trimmed) {
			t.Fatal("doctor output leaked the encryption key")
		}
	}

	var js bytes.Buffer
	if code := runDoctor(&js, true); code != 0 {
		t.Fatalf("doctor JSON failed: %d", code)
	}
	var report struct {
		Version string         `json:"version"`
		OK      bool           `json:"ok"`
		Checks  []doctorCheck  `json:"checks"`
		Extra   map[string]any `json:"-"`
	}
	if err := json.Unmarshal(js.Bytes(), &report); err != nil || !report.OK || report.Version != AppVersion || len(report.Checks) < 5 {
		t.Fatalf("doctor JSON: %v %+v", err, report)
	}
}

func TestV1425DoctorKeyValidation(t *testing.T) {
	dir := t.TempDir()
	good := dir + "/good.key"
	if err := os.WriteFile(good, []byte(strings.Repeat("ab", 32)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := doctorKeyFileCheck(good, "test"); c.Status == "fail" {
		t.Fatalf("valid key rejected: %+v", c)
	}
	bad := dir + "/bad.key"
	if err := os.WriteFile(bad, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := doctorKeyFileCheck(bad, "test"); c.Status != "fail" {
		t.Fatalf("short key accepted: %+v", c)
	}
}
