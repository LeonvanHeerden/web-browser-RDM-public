package main

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// Objects of a storage are written by others. Whatever type the bucket reports, a link to one
// must not run script in WRM's origin: only listed types are shown, and those in a sandbox.
func TestV1454AIStorageObjectHeaders(t *testing.T) {
	for _, c := range []struct {
		ct, want string
		shown    bool
	}{
		{"image/png", "image/png", true},
		{"IMAGE/JPEG", "image/jpeg", true},
		{"video/mp4", "video/mp4", true},
		{"application/pdf", "application/pdf", true},
		{"text/plain; charset=windows-1250", "text/plain; charset=windows-1250", true},
		{"text/vtt", "text/vtt; charset=utf-8", true},
		{`image/png;x,text/html`, "image/png", true},
		{`text/plain;charset="x,text/html"`, "text/plain; charset=utf-8", true},
		{"image/png,text/html", "text/plain; charset=utf-8", false},
		{"text/html", "text/plain; charset=utf-8", false},
		{"image/svg+xml", "text/plain; charset=utf-8", false},
		{"application/xml", "text/plain; charset=utf-8", false},
		{"text/xml; charset=utf-8", "text/plain; charset=utf-8", false},
		{"application/xhtml+xml; charset=x", "text/plain; charset=utf-8", false},
		{"application/rss+xml", "text/plain; charset=utf-8", false},
		{"application/x-javascript", "text/plain; charset=utf-8", false},
		{"text/javascript1.5", "text/plain; charset=utf-8", false},
		{"multipart/x-mixed-replace; boundary=x", "multipart/x-mixed-replace; boundary=x", false},
		{"application/zip", "application/zip", false},
		{"nonsense", "nonsense", false},
	} {
		for _, inline := range []bool{true, false} {
			h := http.Header{}
			storageObjectHeaders(h, c.ct, "team/report.bin", inline)
			disposition, _, _ := strings.Cut(h.Get("Content-Disposition"), ";")
			if want := map[bool]string{true: "inline", false: "attachment"}[inline && c.shown]; disposition != want || h.Get("Content-Type") != c.want {
				t.Errorf("%s (inline=%v): %s %q, want %s %q", c.ct, inline, disposition, h.Get("Content-Type"), want, c.want)
			}
			csp := h.Get("Content-Security-Policy")
			if h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(csp, "default-src 'none'") || c.want != "application/pdf" && !strings.HasPrefix(csp, "sandbox;") {
				t.Errorf("%s: no sandbox: %v", c.ct, h)
			}
		}
	}

	u, stub, id := storageTestEnv(t, "ai-v1454-inline", nil)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`)
	for _, key := range []string{"report.xml", "pic.svg", "page.xhtml"} {
		stub.put("team-a/"+key, svg)
		for _, method := range []string{"GET", "HEAD"} {
			resp := u.do(method, "/api/storages/"+strconv.Itoa(id)+"/object?key="+key+"&inline=1", nil, "")
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			h := resp.Header
			if resp.StatusCode != 200 || !strings.HasPrefix(h.Get("Content-Type"), "text/plain") || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || len(h.Values("Content-Security-Policy")) != 1 || !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox;") {
				t.Errorf("%s %s: %d %v", method, key, resp.StatusCode, h)
			}
		}
	}
}

// An addon's files other than its panel run nothing when somebody opens their address.
func TestV1454AIAddonAssetsAreSandboxed(t *testing.T) {
	srv := newTestServer(t)
	admin := newTestUser(t, srv, "ai-v1454-assets", true)
	files := map[string]string{"addon.json": addonDemoManifest("demo.v1454"), "panel.html": "<p>panel</p>", "theme.css": ":root{}"}
	for _, ext := range []string{"js", "mjs", "json", "map", "svg", "png", "jpg", "jpeg", "gif", "webp", "ico", "woff2", "txt", "md"} {
		files["file."+ext] = `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`
	}
	resp := admin.do("POST", "/api/addons/install", bytes.NewReader(addonZip(t, files)), "application/zip")
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("install: %d %s", resp.StatusCode, raw)
	}
	defer addonRemoveCore(admin.userID, "demo.v1454")
	if code := admin.jsonDo("POST", "/api/addons/demo.v1454/enable", nil, nil); code != 200 {
		t.Fatalf("enable: %d", code)
	}
	for name := range files {
		if name == "addon.json" {
			continue
		}
		resp := admin.do("GET", "/api/addons/demo.v1454/asset/"+name, nil, "")
		resp.Body.Close()
		csp := strings.Join(resp.Header.Values("Content-Security-Policy"), " | ")
		want := addonFileCSP
		if name == "panel.html" {
			want = "sandbox allow-scripts"
		}
		if resp.StatusCode != 200 || csp != want || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: %d %q", name, resp.StatusCode, csp)
		}
	}
}
