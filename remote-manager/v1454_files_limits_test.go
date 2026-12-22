package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

// The limit of the middleware must not be below the limit of the handler behind it.
func TestV1454FilesBodyLimitsOfHandlers(t *testing.T) {
	for path, handler := range map[string]int64{
		"/api/bookmarks/import-winscp":         winscpMaxFile,
		"/api/addons/install":                  addonMaxArchive,
		"/api/addons/dev/lint":                 addonMaxArchive,
		"/api/addons/demo/instances/3/import":  addonStoreMaxKB<<10 + 64<<10,
		"/api/storages/3/text":                 storageTextBody(storageEditBytes()),
		"/api/storages/3/object":               storageMaxObjectMB << 20,
		"/api/git/runs":                        2 * gitMaxFillFile,
		"/api/git/bundles":                     gitMaxBundle,
		"/api/git/medium/config/files":         mdConfigMax + 64<<10,
		"/api/hooks/git/demo":                  gitHookMaxBody,
		"/api/config/import":                   maxImportBody,
		"/api/chains/3":                        chainMaxDefBytes + 8192,
		"/api/addons/demo/instances/3/store/x": addonStoreMaxWrite,
	} {
		if got := bodyLimitFor(path); got >= 0 && got < handler {
			t.Errorf("%s: the middleware allows %d bytes, the handler %d", path, got, handler)
		}
	}
	for _, path := range []string{"/api/connections", "/api/storages", "/api/storages/3", "/api/storages/3/move", "/api/addons/demo"} {
		if got := bodyLimitFor(path); got != 1<<20 {
			t.Errorf("%s: %d, want the default", path, got)
		}
	}
}

func TestV1454FilesLargeBodies(t *testing.T) {
	u, stub, id := storageTestEnv(t, "f54-limits", func(b map[string]interface{}) { b["allow_upload"] = true })
	put := func(path, ct string, body io.Reader) (int, string) {
		resp := u.do("PUT", fmt.Sprintf("/api/storages/%d/%s", id, path), body, ct)
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	big := bytes.Repeat([]byte("0123456789abcde\n"), 100_000) // 1.6 MB
	if code, answer := put("object?key=big.bin", "application/octet-stream", bytes.NewReader(big)); code != 200 {
		t.Errorf("object of 1.6 MB: %d %s", code, answer)
	}
	// Text just below the editor's limit; each line break takes two bytes in JSON.
	text := strings.Repeat("a\n", int(storageEditBytes())/2)
	body, _ := json.Marshal(map[string]interface{}{"content": text})
	if code, answer := put("text?key=big.txt", "application/json", bytes.NewReader(body)); code != 200 {
		t.Errorf("text of %d KB: %d %s", len(text)>>10, code, answer)
	}
	stub.mu.Lock()
	if n := len(stub.objects["team-a/big.bin"]); n != len(big) {
		t.Errorf("object arrived with %d bytes", n)
	}
	stub.mu.Unlock()
	// Above the limit the answer names the limit.
	body, _ = json.Marshal(map[string]interface{}{"content": strings.Repeat("a\n", int(storageEditBytes()))})
	if code, answer := put("text?key=big.txt", "application/json", bytes.NewReader(body)); code != 413 || !strings.Contains(answer, "larger than") {
		t.Errorf("too large text: %d %s", code, answer)
	}

	ini := "[Configuration\\Bookmarks\\Options]\n" + strings.Repeat("; comment\n", 150_000)
	resp := u.do("POST", "/api/bookmarks/import-winscp", strings.NewReader(ini), "text/plain")
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("WinSCP.ini of 1.5 MB: %d %s", resp.StatusCode, b)
	}
}
