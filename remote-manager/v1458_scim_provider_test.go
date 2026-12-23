package main

import (
	"strconv"
	"testing"
)

// The first sign-in links a provisioned account only at the provider that belongs to the SCIM
// client: another provider can write any directory ID into its tokens.
func TestV1458ScimAccountsBelongToAProvider(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "a58-scim-admin", true)
	company, partners := newFakeIdP(t), newFakeIdP(t)
	useFakeIdP(t, company)
	ssoTeam(t, admin)
	companyID := newOIDCProvider(t, admin, company, map[string]interface{}{"name": "Company"})
	var out map[string]interface{}
	if code := admin.jsonDo("POST", "/api/admin/scim", map[string]interface{}{"name": "Company provisioning"}, &out); code != 200 {
		t.Fatalf("scim client: %d %v", code, out)
	}
	client := int(out["id"].(float64))
	sc := &scimTestClient{t: t, srv: srv, token: out["token"].(string)}
	provision := func(name, ext string) {
		t.Helper()
		if c := sc.do("POST", "/Users", map[string]interface{}{"userName": name, "externalId": ext, "active": true}, nil); c != 201 {
			t.Fatalf("provision %s: %d", name, c)
		}
	}
	// signIn answers the WRM account a sign-in at the provider ends in.
	signIn := func(f *fakeIdP, id int, claims map[string]interface{}) string {
		t.Helper()
		br := newBrowser(t, srv, f)
		f.next(claims)
		br.get(srv.URL + "/api/auth/oidc/start?provider=" + strconv.Itoa(id))
		var me map[string]interface{}
		br.jsonDo("GET", "/api/auth/me", nil, &me)
		u, _ := me["username"].(string)
		return u
	}
	bound := func() (id int) {
		db.QueryRow(`SELECT provider_id FROM scim_clients WHERE id=?`, client).Scan(&id)
		return id
	}

	provision("a58-ana", "a58-id-ana")
	if bound() != 0 {
		t.Fatalf("nobody chose a provider: %d", bound())
	}
	if u := signIn(company, companyID, map[string]interface{}{"sub": "a58-id-ana", "groups": []string{"g-ops"}}); u != "a58-ana" {
		t.Errorf("the only provider: signed in as %q", u)
	}

	// Another provider is added: the accounts keep the one they had.
	partnersID := newOIDCProvider(t, admin, partners, map[string]interface{}{"name": "Partners", "jit": false, "rules": []map[string]interface{}{}})
	if bound() != companyID {
		t.Errorf("the SCIM client belongs to provider %d, want %d", bound(), companyID)
	}
	provision("a58-boss", "11111111-2222-3333-4444-a58a58a58a58")
	for name, claims := range map[string]map[string]interface{}{
		"sub":                {"sub": "11111111-2222-3333-4444-a58a58a58a58"},
		"oid":                {"sub": "mallory", "oid": "11111111-2222-3333-4444-a58a58a58a58"},
		"oid with a tenant ": {"sub": "mallory", "tid": "t", "oid": "11111111-2222-3333-4444-a58a58a58a58"},
	} {
		if u := signIn(partners, partnersID, claims); u != "" {
			t.Errorf("%s chosen at another provider: signed in as %q", name, u)
		}
	}
	// Not chosen while two are on: nobody.
	db.Exec(`UPDATE scim_clients SET provider_id=0 WHERE id=?`, client)
	if u := signIn(partners, partnersID, map[string]interface{}{"sub": "11111111-2222-3333-4444-a58a58a58a58"}); u != "" {
		t.Errorf("no provider chosen: signed in as %q", u)
	}
	// The administrator chooses.
	path := "/api/admin/scim/" + strconv.Itoa(client)
	if code := admin.jsonDo("PUT", path, map[string]interface{}{"provider_id": 999999}, nil); code != 400 {
		t.Errorf("a provider that does not exist: %d", code)
	}
	if code := admin.jsonDo("PUT", path, map[string]interface{}{"provider_id": companyID}, nil); code != 200 || bound() != companyID {
		t.Errorf("choose: %d, bound to %d", code, bound())
	}
	if code := admin.jsonDo("PUT", path, map[string]interface{}{"name": "Company provisioning"}, nil); code != 200 || bound() != companyID {
		t.Errorf("another change lost the provider: %d, bound to %d", code, bound())
	}
	if u := signIn(company, companyID, map[string]interface{}{"sub": "pairwise", "tid": "t", "oid": "11111111-2222-3333-4444-A58A58A58A58", "groups": []string{"g-ops"}}); u != "a58-boss" {
		t.Errorf("at the right provider: signed in as %q", u)
	}

	// A database of v14.57: the provider of the accounts that are linked already.
	db.Exec(`UPDATE scim_clients SET provider_id=NULL WHERE id=?`, client)
	scimBindProviders()
	if bound() != companyID {
		t.Errorf("after the upgrade: provider %d, want %d", bound(), companyID)
	}
}
