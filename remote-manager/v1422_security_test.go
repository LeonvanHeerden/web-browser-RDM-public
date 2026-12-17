package main

import (
	"fmt"
	"testing"
)

// v14.22.0: integration secrets cannot be forwarded to a new endpoint without re-entry.
func TestV1422IntegrationSecretReentry(t *testing.T) {
	// Notification channel: changing the endpoint with an empty secret is refused; changing
	// the recipient keeps the stored secret.
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "notify-secret-admin", true)
	hook := newFakeHook(t)
	ch := createChannel(t, admin, map[string]interface{}{"name": "Telegram", "kind": "telegram",
		"config": map[string]string{"bot_token": "123:reentry-token", "chat_id": "-1001", "api_url": hook.srv.URL}})
	base := "/api/admin/notify/channels/" + fmt.Sprint(ch.ID)
	if code := admin.jsonDo("PUT", base, map[string]interface{}{"name": "Telegram", "kind": "telegram",
		"config": map[string]string{"chat_id": "-1002", "api_url": hook.srv.URL + "/new"}}, nil); code != 400 {
		t.Fatalf("endpoint change kept the stored token: %d", code)
	}
	if code := admin.jsonDo("PUT", base, map[string]interface{}{"name": "Telegram", "kind": "telegram",
		"config": map[string]string{"chat_id": "-1002", "api_url": hook.srv.URL + "/new", "bot_token": "123:reentry-token"}}, nil); code != 200 {
		t.Fatalf("endpoint change with the token re-entered: %d", code)
	}
	if code := admin.jsonDo("PUT", base, map[string]interface{}{"name": "Telegram ops", "kind": "telegram",
		"config": map[string]string{"chat_id": "-1003", "api_url": hook.srv.URL + "/new"}}, nil); code != 200 {
		t.Fatalf("recipient change without the token: %d", code)
	}

	// AI provider: changing base_url while leaving the stored key untouched is refused; a
	// rename on the same endpoint or a request with the key re-entered is accepted.
	e := newAIEnv(t, nil)
	path := fmt.Sprintf("/api/admin/ai/providers/%d", e.provID)
	if code, _ := e.admin.aiDo("PUT", path, map[string]interface{}{"base_url": "http://127.0.0.1:1/v1"}); code != 400 {
		t.Fatalf("provider endpoint change kept the stored key: %d", code)
	}
	if code, _ := e.admin.aiDo("PUT", path, map[string]interface{}{"name": "Org Claude renamed"}); code != 200 {
		t.Fatalf("provider rename on the same endpoint: %d", code)
	}
	if code, _ := e.admin.aiDo("PUT", path, map[string]interface{}{"base_url": "http://127.0.0.1:1/v1", "api_key": fakeAPIKey}); code != 200 {
		t.Fatalf("provider endpoint change with the key re-entered: %d", code)
	}
}
