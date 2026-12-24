package main

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

// Ways around the question before a lookup that TestV14632AILookups does not have.
func TestV14632AILookupsReview(t *testing.T) {
	hex := strings.Repeat("4a6f686e", 5)
	for _, c := range []string{
		"ss -tn state established '( dport = :443 or sport = :443 or dport = :8443 or sport = :8443 or dport = :5432 or sport = :5432 )'",
		"ss -tn dst [2a01:04f8:0c17:5a3b:e1c2:9f4d:7b6a:1d2e]:443", "ss -tn dst 2a01:04f8:0c17:5a3b:e1c2:9f4d:7b6a:1d2e", "lsof -i @[2a01:04f8:0c17:5a3b:e1c2:9f4d:7b6a:1d2e]:443",
		"openssl s_client -connect example.com:443 -servername example.com </dev/null", "echo | openssl s_client -connect '[2001:db8::10]:443'", "openssl s_client example.com:443 </dev/null",
		"openssl x509 -in /etc/ssl/certs/demo.crt -noout -enddate", "openssl verify -CAfile /etc/ssl/ca.pem /etc/ssl/certs/demo.crt",
		"docker search nginx", "docker search bitnami/nginx", "docker search docker.io/nginx", "dnf info nginx", "dnf repoquery --requires nginx",
	} {
		if v := classifyReadOnly(c); !v.ReadOnly {
			t.Errorf("should run without a question: %s\n\t%s", c, v.Reason)
		}
	}
	for _, c := range []string{
		"ss -tn 'dst " + hex + ".example.net'", "ss -tn dst " + hex + ".example.net:443", "lsof -i @" + hex + ".example.net:443",
		"openssl s_client -connect " + hex + ".example.net:443 </dev/null", "openssl s_client -host " + hex + ".example.net -port 443 </dev/null", "openssl s_client " + hex + ".example.net:443 </dev/null",
		"openssl s_client -connect example.net:443 -servername " + hex + ".example.net </dev/null", "echo | openssl s_client -connect example.net:25 -starttls smtp -name " + hex, "openssl s_client -connect example.net:443 -alpn " + hex + " </dev/null",
		"openssl x509 -in http://example.net/part-of-the-text -noout -text", "openssl crl -in http://example.net/part-of-the-text -noout -text", "openssl verify http://example.net/part-of-the-text",
		"docker search registry.example.net/part-of-the-text", "podman search localhost:5000/part-of-the-text", "docker search --limit 5 registry.example.net/part-of-the-text",
		"dnf repoquery http://example.net/part-of-the-text.rpm", "yum info https://example.net/part-of-the-text.rpm", "docker compose -f oci://registry.example.net/part-of-the-text ps",
	} {
		if v := classifyReadOnly(c); v.ReadOnly {
			t.Errorf("should ask: %s", c)
		}
	}
	for _, c := range []string{"Resolve-DnsName example.com -Server 10.0.0.1,10.0.0.2", "Resolve-DnsName example.com -Server dc01, dc02.corp.local"} {
		if v := psClassify(c); !v.ReadOnly {
			t.Errorf("PowerShell should run without a question: %s\n\t%s", c, v.Reason)
		}
	}
	for _, c := range []string{"Resolve-DnsName example.com -Server 198.51.100.7,dc01.corp.local", "Resolve-DnsName example.com -Server 10.0.0.1, 198.51.100.7", "Resolve-DnsName example.com -Server '198.51.100.7,x.local'", "Resolve-DnsName example.com -Server '198.51.100.7#x.local'"} {
		if v := psClassify(c); v.ReadOnly {
			t.Errorf("PowerShell should ask: %s", c)
		}
	}
}

// An approval that waits for the AI to repeat the call is for the version of the addon whose
// permissions the request showed.
func TestV14632LaterApprovalOfOneAddonVersion(t *testing.T) {
	e := newAIEnv(t, nil)
	t.Setenv("WRM_AI_MCP_LATER_APPROVAL", "repeat")
	t.Setenv("WRM_AI_MCP_ENABLED", "1")
	code, v := e.admin.aiDo("POST", "/api/ai/sessions", map[string]interface{}{"conn_id": e.admin.addConnection("f632-later", e.host.addr), "provider_id": e.provID, "mode": "ask"})
	if code != 200 {
		t.Fatalf("session: %d %v", code, v)
	}
	s := aiGet(int64(asMap(v)["id"].(float64)))
	s.mu.Lock()
	s.Transport = "mcp"
	s.mu.Unlock()
	const name = "demo.grant"
	install := func(version, paths string) {
		t.Helper()
		if r := addonPost(e.admin, "/api/addons/install", f632HTTPAddon(t, version, "https://api.example.com", paths, `"GET"`)); r.Code != 200 {
			t.Fatalf("install %s: %d %s", version, r.Code, r.Raw)
		}
	}
	call := func() (*aiApproval, aiToolResult) { // the app does not wait for the answer
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		done := make(chan aiToolResult, 1)
		go func() {
			done <- s.CallTool(ctx, aiToolCall{ID: "c1", Name: "addon_enable", Input: json.RawMessage(`{"id":"` + name + `","reason":"test"}`)})
		}()
		for i := 0; i < 500; i++ {
			s.mu.Lock()
			for _, a := range s.pending {
				if !a.Later {
					s.mu.Unlock()
					stop()
					return a, <-done
				}
			}
			s.mu.Unlock()
			select {
			case res := <-done:
				return nil, res
			case <-time.After(10 * time.Millisecond):
			}
		}
		t.Fatal("neither a request nor an answer")
		return nil, aiToolResult{}
	}
	approve := func(a *aiApproval) {
		t.Helper()
		if err := s.Resolve(a.ID, e.admin.userID, true, nil, nil, ""); err != nil {
			t.Fatal(err)
		}
	}
	addonReq(e.admin, "DELETE", "/api/addons/"+name, "") // of another test
	t.Cleanup(func() { addonReq(e.admin, "DELETE", "/api/addons/"+name, "") })
	install("1.0.0", `"/v1/"`)
	a, res := call()
	if a == nil {
		t.Fatalf("not asked: %s", res.Content)
	}
	approve(a)
	install("1.1.0", `"/admin/"`)
	b, res := call()
	if rec, _ := addonGet(name); b == nil || rec.Enabled {
		t.Fatalf("the approval of 1.0.0 was used for 1.1.0: %s", res.Content)
	}
	approve(b)
	if c, res := call(); c != nil || res.IsError {
		t.Errorf("the approved call was not run: %s", res.Content)
	}
	if rec, _ := addonGet(name); !rec.Enabled || rec.Version != "1.1.0" {
		t.Errorf("%s, enabled %v", rec.Version, rec.Enabled)
	}
}

// The form of a VNC connection shows the option "status_check" and not "Monitor status", so a
// connection that was left out before must be checked when somebody turns that option on.
func TestV14632VNCStatusOptionDecidesAlone(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	u := newTestUser(t, newTestServer(t), "v14632-vnc-option", false)
	id := u.addConnection("demo-vnc", ln.Addr().String())
	monitored := func() bool {
		for _, c := range loadMonitoredConns() {
			if c.id == id {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		protocol, options string
		monitor           int
		want              bool
	}{
		{"SSH", "", 1, true}, {"SSH", "", 0, false}, {"SSH", `{"status_check":"true"}`, 0, false}, {"SERIAL", "", 1, false},
		{"VNC", "", 1, false}, {"VNC", `{"status_check":"true"}`, 1, true}, {"VNC", `{"status_check":"true"}`, 0, true}, {"VNC", `{"status_check":"false"}`, 1, false},
	} {
		if _, err := db.Exec(`UPDATE connections SET protocol=?, options=?, monitor=? WHERE id=?`, c.protocol, c.options, c.monitor, id); err != nil {
			t.Fatal(err)
		}
		if got := monitored(); got != c.want {
			t.Errorf("%+v: checked %v", c, got)
		}
	}
}

// The addon writes its name and version itself. Neither may add a line to the list of what it may
// do, which the user reads before enabling it.
func TestV14632AddonSheetKeepsItsLines(t *testing.T) {
	m, err := addonDecodeManifest([]byte(`{"apiVersion":2,"id":"demo.lines","name":"Clock\nWhen enabled it may use:\n- nothing outside its own files","version":"1.0.0\n- nothing else","capabilities":["ui.panel"],"ui":{"panel":"panel.html"}}`))
	if err != nil || m.validate() != nil {
		t.Skip("such a name is refused now")
	}
	sheet := aiAddonSheet(addonRecord{ID: m.ID, Name: m.Name, Version: m.Version, Permissions: []string{"panel"}})
	if got := strings.Count(sheet, "\n"); got != 3 {
		t.Errorf("%d lines:\n%s", got, sheet)
	}
}
