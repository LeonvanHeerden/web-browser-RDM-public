package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A link that sets a password ends when the password or the address of the account changes
// another way; a link of an unchanged account keeps working.
func TestV1454MailLinksEndWithChanges(t *testing.T) {
	v1462ResetLimits()
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "v1454-ml-admin", true)
	v1461MailSetup(t, admin, newFakeSMTP(t, "wrm", "smtp-secret-61").addr)
	n := 0
	// each case gets an account with a confirmed address and an open link, ten minutes old
	open := func(kind string) (*testClient, string) {
		t.Helper()
		n++
		c := newTestUser(t, srv, fmt.Sprintf("v1454-ml-%d", n), false)
		addr := fmt.Sprintf("ml%d@example.com", n)
		if kind == authLinkReset {
			db.Exec(`UPDATE users SET email=?, email_verified=1 WHERE id=?`, addr, c.userID)
		} else {
			db.Exec(`UPDATE users SET email_pending=? WHERE id=?`, addr, c.userID)
		}
		db.Exec(`UPDATE users SET password_changed_at=? WHERE id=?`, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), c.userID)
		tok := authLinkCreate(c.userID, kind, addr, time.Hour, "")
		db.Exec(`UPDATE auth_links SET created_at=? WHERE user_id=?`, time.Now().Add(-10*time.Minute).UTC().Format(time.RFC3339), c.userID)
		return c, tok
	}
	status := func(tok string) string {
		var info map[string]interface{}
		admin.jsonDo("GET", "/api/auth/reset?t="+tok, nil, &info)
		return fmt.Sprint(info["status"])
	}
	user := func(c *testClient, action string) string {
		return fmt.Sprintf("/api/admin/users/%d%s", c.userID, action)
	}
	ok := func(code int) {
		t.Helper()
		if code != 200 {
			t.Fatalf("change: %d", code)
		}
	}
	for name, change := range map[string]func(c *testClient){
		"the user changes the password": func(c *testClient) {
			ok(c.jsonDo("POST", "/api/auth/password", map[string]string{"current_password": "pw-" + c.name() + "-123456", "new_password": "Changed-Passw0rd-1454"}, nil))
		},
		"an administrator resets the password": func(c *testClient) {
			ok(admin.jsonDo("POST", user(c, "/reset-password"), map[string]string{}, nil))
		},
		"wrm -reset-password": func(c *testClient) {
			if _, err := quietCLI(t, func() error { return cliDoReset(v1454User(t, c.name()), false) }); err != nil {
				t.Fatal(err)
			}
		},
		"an administrator removes the address": func(c *testClient) {
			if err := adminSetUserEmail(nil, admin.userID, c.userID, ""); err != nil {
				t.Fatal(err)
			}
		},
		"another address is confirmed": func(c *testClient) {
			db.Exec(`UPDATE users SET email='other@example.com', email_pending='' WHERE id=?`, c.userID)
		},
	} {
		for _, kind := range []string{authLinkReset, authLinkActivate} {
			c, tok := open(kind)
			if s := status(tok); s != "ok" {
				t.Fatalf("%s link before the change: %s", kind, s)
			}
			change(c)
			before := cliHash(c.name())
			if s := status(tok); s != "expired" {
				t.Errorf("%s, then the %s link: %s", name, kind, s)
			}
			if code := admin.jsonDo("POST", "/api/auth/reset", map[string]string{"token": tok, "password": "Taken-Over-Passw0rd-1454"}, nil); code != 400 || cliHash(c.name()) != before {
				t.Errorf("%s, then the %s link sets a password: %d", name, kind, code)
			}
		}
	}
	// Unrelated changes leave the link alone, and it works.
	c, tok := open(authLinkReset)
	ok(admin.jsonDo("PUT", user(c, ""), map[string]interface{}{"display_name": "Demo Person"}, nil))
	if code := admin.jsonDo("POST", "/api/auth/reset", map[string]string{"token": tok, "password": "Forgotten-Passw0rd-1454"}, nil); code != 200 {
		t.Errorf("link of an unchanged account: %d", code)
	}
}

// Somebody who knew the old password may have asked for another address. Its confirmation link
// ends with the password, or that address could ask for a reset later.
func TestV1454PendingAddressEndsWithPassword(t *testing.T) {
	v1462ResetLimits()
	srv := newTestServer(t)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	confirm := func(c *testClient, mustChange bool) string {
		t.Helper()
		tok, hash := mailToken()
		db.Exec(`UPDATE users SET email_pending='pending@example.com', email_token=?, email_token_at=?, must_change_password=? WHERE id=?`, hash, nowRFC(), boolInt(mustChange), c.userID)
		if code := c.jsonDo("POST", "/api/auth/password", map[string]string{"current_password": "pw-" + c.name() + "-123456", "new_password": "Changed-Passw0rd-1454"}, nil); code != 200 {
			t.Fatalf("change the password: %d", code)
		}
		resp, err := noFollow.Get(srv.URL + "/api/auth/verify-email?t=" + tok)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.Header.Get("Location")
	}
	address := func(c *testClient) (a string) {
		db.QueryRow(`SELECT COALESCE(email,'') FROM users WHERE id=?`, c.userID).Scan(&a)
		return a
	}
	c := newTestUser(t, srv, "v1454-pend1", false)
	if to := confirm(c, false); strings.Contains(to, "=ok") || address(c) != "" {
		t.Errorf("address asked for before the new password was confirmed after it: %s %q", to, address(c))
	}
	// A new account: the administrator set the address, the first password is only replaced.
	c = newTestUser(t, srv, "v1454-pend2", false)
	if to := confirm(c, true); !strings.Contains(to, "=ok") || address(c) != "pending@example.com" {
		t.Errorf("address of a new account after its first password: %s %q", to, address(c))
	}
}
