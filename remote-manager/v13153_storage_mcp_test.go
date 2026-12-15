package main

import (
	"strings"
	"testing"
	"time"
)

func storageAuto(allow ...string) *aiAutoLimits {
	return &aiAutoLimits{Allow: allow, Minutes: 60, MaxActions: 10, Until: time.Now().Add(time.Hour)}
}

// TestStorageMCPTools covers STG-09: an AI connection reaches a storage only through its own
// scopes; a read-only grant cannot write, and a delete needs the delete scope, the storage's
// permission and the explicit confirmation.
func TestStorageMCPTools(t *testing.T) {
	u, stub, _ := storageTestEnv(t, "storage-mcp", func(b map[string]interface{}) {
		b["allow_write"], b["allow_delete"], b["allow_upload"] = true, true, true
	})
	stub.put("team-a/config.json", []byte(`{"a":1}`))

	readOnly := &mcpGrant{ID: 1, UserID: u.userID, Mode: aiModeAsk, Scopes: []string{"storage_read"}}
	names := func(g *mcpGrant) []string {
		var out []string
		for _, tool := range mcpStorageTools(g) {
			out = append(out, tool["name"].(string))
		}
		return out
	}
	if got := strings.Join(names(readOnly), ","); got != "storage_list,storage_read" {
		t.Fatalf("read-only tools: %s", got)
	}
	if got := strings.Join(names(&mcpGrant{ID: 2, UserID: u.userID, Mode: aiModeAuto, Auto: storageAuto("*"),
		Scopes: []string{"storage_read", "storage_write", "storage_delete"}}), ","); got != "storage_list,storage_read,storage_write,storage_delete" {
		t.Fatalf("full tools: %s", got)
	}
	// The ask mode cannot approve a storage change, so it offers and runs only the read tools.
	askAll := &mcpGrant{ID: 7, UserID: u.userID, Mode: aiModeAsk, Scopes: []string{"storage_read", "storage_write", "storage_delete"}}
	if got := strings.Join(names(askAll), ","); got != "storage_list,storage_read" {
		t.Fatalf("ask mode tools: %s", got)
	}
	if _, err := mcpStorageWrite(askAll, map[string]interface{}{"storage": "hetzner", "key": "config.json", "content": "{}"}); err == nil {
		t.Fatal("the ask mode wrote an object without an approval")
	}
	if _, err := mcpStorageDelete(askAll, map[string]interface{}{"storage": "hetzner", "key": "config.json", "confirm": "delete"}); err == nil {
		t.Fatal("the ask mode deleted an object without an approval")
	}
	if got := strings.Join(names(&mcpGrant{ID: 3, UserID: u.userID, Mode: aiModeReadOnly,
		Scopes: []string{"storage_read", "storage_write", "storage_delete"}}), ","); got != "storage_list,storage_read" {
		t.Fatalf("read-only mode tools: %s", got)
	}

	list, err := mcpStorageList(readOnly, map[string]interface{}{"storage": "hetzner"})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if objs, _ := list["objects"].([]s3Entry); len(objs) != 1 || objs[0].Key != "config.json" {
		t.Fatalf("list objects: %+v", list["objects"])
	}

	read, err := mcpStorageRead(readOnly, map[string]interface{}{"storage": "hetzner", "key": "config.json"})
	if err != nil || !strings.Contains(read["content"].(string), `"a":1`) {
		t.Fatalf("read: %v %+v", err, read)
	}

	if _, err := mcpStorageWrite(readOnly, map[string]interface{}{"storage": "hetzner", "key": "config.json", "content": "{}"}); err == nil {
		t.Fatal("a read-only grant wrote an object")
	}

	// The AI read-deny list also covers a storage: a secret file is never sent to the model.
	stub.put("team-a/.env", []byte("SECRET=1"))
	if _, err := mcpStorageRead(readOnly, map[string]interface{}{"storage": "hetzner", "key": ".env"}); err == nil {
		t.Fatal("the AI read a .env file from the storage")
	}

	writer := &mcpGrant{ID: 4, UserID: u.userID, Mode: aiModeAuto, Auto: storageAuto("storage_write *"), Scopes: []string{"storage_read", "storage_write"}}
	write, err := mcpStorageWrite(writer, map[string]interface{}{"storage": "hetzner", "key": "new.json", "content": "{\n  \"b\": 2\n}"})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	stub.mu.Lock()
	saved := string(stub.objects["team-a/new.json"])
	stub.mu.Unlock()
	if !strings.Contains(saved, `"b": 2`) {
		t.Fatalf("stored content: %q", saved)
	}
	if write["etag"] == "" {
		t.Fatal("write returned no etag")
	}

	// A conditional write with the old etag must fail once the object changed.
	if _, err := mcpStorageWrite(writer, map[string]interface{}{"storage": "hetzner", "key": "new.json",
		"content": "{\"b\":3}", "etag": "stale"}); err == nil {
		t.Fatal("a stale etag was accepted")
	}

	if _, err := mcpStorageDelete(writer, map[string]interface{}{"storage": "hetzner", "key": "new.json", "confirm": "delete"}); err == nil {
		t.Fatal("a grant without storage_delete deleted an object")
	}
	deleter := &mcpGrant{ID: 5, UserID: u.userID, Mode: aiModeAuto, Auto: storageAuto("storage_delete *"), Scopes: []string{"storage_read", "storage_delete"}}
	if _, err := mcpStorageDelete(deleter, map[string]interface{}{"storage": "hetzner", "key": "new.json"}); err == nil {
		t.Fatal("delete without the confirm argument was accepted")
	}
	if _, err := mcpStorageDelete(deleter, map[string]interface{}{"storage": "hetzner", "key": "new.json", "confirm": "delete"}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	stub.mu.Lock()
	_, still := stub.objects["team-a/new.json"]
	stub.mu.Unlock()
	if still {
		t.Fatal("the object survived the delete")
	}

	// Automatic mode is bounded by the server's allow lists and limits, not by the mode flag alone.
	stub.put("team-a/narrow.json", []byte(`{"a":1}`))
	narrow := &mcpGrant{ID: 8, UserID: u.userID, Mode: aiModeAuto, Auto: storageAuto("ls"), Scopes: []string{"storage_read", "storage_write", "storage_delete"}}
	if _, err := mcpStorageWrite(narrow, map[string]interface{}{"storage": "hetzner", "key": "narrow.json", "content": "{}"}); err == nil {
		t.Fatal("an automatic grant allowed a storage write outside its allow list")
	}
	if _, err := mcpStorageDelete(narrow, map[string]interface{}{"storage": "hetzner", "key": "narrow.json", "confirm": "delete"}); err == nil {
		t.Fatal("an automatic grant allowed a storage delete outside its allow list")
	}
	narrow.Auto = storageAuto("*")
	narrow.Auto.Until = time.Now().Add(-time.Minute)
	if _, err := mcpStorageWrite(narrow, map[string]interface{}{"storage": "hetzner", "key": "narrow.json", "content": "{}"}); err == nil {
		t.Fatal("an expired automatic window allowed a storage write")
	}
	narrow.Auto = storageAuto("*")
	narrow.Auto.MaxActions = 1
	if _, err := mcpStorageWrite(narrow, map[string]interface{}{"storage": "hetzner", "key": "narrow.json", "content": "{}"}); err != nil {
		t.Fatalf("first allowed storage action: %v", err)
	}
	if _, err := mcpStorageWrite(narrow, map[string]interface{}{"storage": "hetzner", "key": "narrow.json", "content": "{}"}); err == nil {
		t.Fatal("the automatic action limit was exceeded")
	}

	// A read-only mode refuses the write even when the scope is present.
	roMode := &mcpGrant{ID: 6, UserID: u.userID, Mode: aiModeReadOnly, Scopes: []string{"storage_read", "storage_write"}}
	if _, err := mcpStorageWrite(roMode, map[string]interface{}{"storage": "hetzner", "key": "config.json", "content": "{}"}); err == nil {
		t.Fatal("a read-only mode wrote an object")
	}
}
