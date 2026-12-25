//go:build linux

package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// The storage, backup, key store and SIEM clients against real servers. The tests skip unless
// tools/real-systems/storage.sh has started them:
//
//	eval "$(tools/real-systems/storage.sh start)"
//	cd remote-manager && go test -run TestReal -v .

func realVar(t *testing.T, name string) string {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		t.Skipf("%s is not set (tools/real-systems/storage.sh)", name)
	}
	return v
}

// realProxy stands in front of a server and hands every connection to serve. It returns its address
// with the scheme of target.
func realProxy(t *testing.T, target string, serve func(client, server net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	scheme, addr, ok := strings.Cut(target, "://")
	if !ok {
		scheme, addr = "", target
	} else {
		scheme += "://"
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				if s, err := net.Dial("tcp", addr); err == nil {
					defer s.Close()
					serve(c, s)
				}
			}()
		}
	}()
	return scheme + ln.Addr().String()
}

// ─── S3 (MinIO) ──────────────────────────────────────

// realS3 is a client for a bucket of its own. how: "", "versioned" or "lock" (Object Lock).
func realS3(t *testing.T, endpoint, how string) *s3Client {
	t.Helper()
	cfg := s3Config{Endpoint: endpoint, Region: "us-east-1", Bucket: "wrm-real-" + newFileObjectID()[:12], PathStyle: true,
		AccessKey: realVar(t, "WRM_REAL_S3_USER"), SecretKey: realVar(t, "WRM_REAL_S3_SECRET")}
	if strings.HasPrefix(endpoint, "https:") {
		cfg.CAFingerprint = realFingerprint(t)
	}
	c := realClient(t, cfg)
	h := http.Header{}
	if how == "lock" {
		h.Set("x-amz-bucket-object-lock-enabled", "true")
	}
	realDo(t, c, http.MethodPut, "", nil, nil, h)
	if how == "versioned" {
		realDo(t, c, http.MethodPut, "", url.Values{"versioning": {""}}, []byte(`<VersioningConfiguration><Status>Enabled</Status></VersioningConfiguration>`), nil)
	}
	return c
}

func realClient(t *testing.T, cfg s3Config) *s3Client {
	t.Helper()
	c, err := newS3Client(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func realDo(t *testing.T, c *s3Client, method, key string, q url.Values, body []byte, h http.Header) http.Header {
	t.Helper()
	if h == nil {
		h = http.Header{}
	}
	if body != nil && key == "" {
		sum := md5.Sum(body)
		h.Set("Content-MD5", base64.StdEncoding.EncodeToString(sum[:]))
	}
	resp, err := c.do(context.Background(), method, key, q, body, h)
	if err != nil {
		t.Fatalf("%s %q: %v", method, key, err)
	}
	resp.Body.Close()
	return resp.Header
}

func realFingerprint(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(realVar(t, "WRM_REAL_DIR"), "server.pem"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(b)
	sum := sha256.Sum256(block.Bytes)
	return hex.EncodeToString(sum[:])
}

// realStorage adds the bucket of c as a storage through the API and returns its address.
func realStorage(t *testing.T, u *testClient, c *s3Client, change map[string]interface{}) string {
	t.Helper()
	body := map[string]interface{}{"name": c.cfg.Bucket, "endpoint": c.cfg.Endpoint, "region": c.cfg.Region, "bucket": c.cfg.Bucket, "prefix": c.cfg.Prefix,
		"path_style": true, "access_key": c.cfg.AccessKey, "secret": c.cfg.SecretKey, "ca_fingerprint": c.cfg.CAFingerprint,
		"allow_write": true, "allow_delete": true, "allow_upload": true, "max_object_mb": storageMaxObjectMB}
	for k, v := range change {
		body[k] = v
	}
	var out struct {
		ID    int    `json:"id"`
		Error string `json:"error"`
	}
	if code := u.jsonDo("POST", "/api/storages", body, &out); code != 200 {
		t.Fatalf("add the storage: %d %s", code, out.Error)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM storages WHERE id=?`, out.ID) })
	return fmt.Sprintf("/api/storages/%d", out.ID)
}

func realUser(t *testing.T, admin bool) *testClient {
	t.Helper()
	setSetting("storages_enabled", "1")
	u := newTestUser(t, newTestServer(t), "real-"+newFileObjectID()[:8], admin)
	confirmStepUp(u)
	return u
}

// realCall sends one request to the app and returns the status, the body and the headers.
func realCall(t *testing.T, u *testClient, method, path string, body []byte, hdr map[string]string) (int, []byte, http.Header, error) {
	t.Helper()
	mcpRate.Lock()
	mcpRate.m = map[string]*rateWindow{} // the limit of requests per minute
	mcpRate.Unlock()
	req, err := http.NewRequest(method, u.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(u.cookie)
	req.Header.Set("X-WRM-Confirm", "delete")
	req.Header.Set("X-WRM-Request", "1")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header, err
}

var realKeys = []string{"plain.txt", "with space.txt", "plus+plus.txt", "percent%20.txt", "percent%.txt", "slash%2Fslash.txt", "čćšđž/ČĆŠĐŽ.txt", "日本語/😀.txt",
	"a&b=c?d#e.txt", "semi;colon:at@.txt", "quote'\".txt", "<b>&amp;.txt", "tilde~(1)*!$,.txt", "back`tick^|{}[].txt", ".hidden", "dir.d/...txt",
	" leading and trailing ", "e\u0301 combining.txt", strings.Repeat("dir-0123456789/", 60) + "deep.txt", strings.Repeat("n", 250) + ".txt"}

func TestRealS3Keys(t *testing.T) {
	for _, kind := range []string{"", "versioned"} {
		for _, prefix := range []string{"", "team a/č+%"} {
			t.Run(kind+"/"+prefix, func(t *testing.T) {
				u := realUser(t, false)
				c := realS3(t, realVar(t, "WRM_REAL_S3"), kind)
				c.cfg.Prefix = prefix
				api := realStorage(t, u, c, nil)
				for _, key := range realKeys {
					obj := api + "/object?key=" + url.QueryEscape(key)
					want := []byte("content of " + key)
					if code, b, _, _ := realCall(t, u, "PUT", obj, want, nil); code != 200 {
						t.Errorf("%q: put: %d %s", key, code, b)
						continue
					}
					if code, b, h, _ := realCall(t, u, "GET", obj, nil, nil); code != 200 || !bytes.Equal(b, want) {
						t.Errorf("%q: get: %d %s %v", key, code, b, h)
					}
					dir := ""
					if i := strings.LastIndex(key, "/"); i >= 0 {
						dir = key[:i+1]
					}
					code, b, _, _ := realCall(t, u, "GET", api+"/objects?prefix="+url.QueryEscape(dir), nil, nil)
					var list s3List
					json.Unmarshal(b, &list)
					found := false
					for _, o := range list.Objects {
						found = found || o.Key == key && o.Size == int64(len(want))
					}
					if !found {
						t.Errorf("%q is not in the list: %d %.300s", key, code, b)
					}
					move, _ := json.Marshal(map[string]interface{}{"from": key, "to": "moved/" + key})
					if len("moved/"+key) <= 900 {
						if code, b, _, _ := realCall(t, u, "POST", api+"/move", move, map[string]string{"Content-Type": "application/json"}); code != 200 {
							t.Errorf("%q: move: %d %s", key, code, b)
							continue
						}
						obj = api + "/object?key=" + url.QueryEscape("moved/"+key)
						if code, b, _, _ := realCall(t, u, "GET", obj, nil, nil); code != 200 || !bytes.Equal(b, want) {
							t.Errorf("%q: get the moved one: %d %s", key, code, b)
						}
					}
					if code, b, _, _ := realCall(t, u, "DELETE", obj, nil, nil); code != 200 {
						t.Errorf("%q: delete: %d %s", key, code, b)
					}
					if code, _, _, _ := realCall(t, u, "GET", obj, nil, nil); code == 200 {
						t.Errorf("%q is still there", key)
					}
				}
				if list, err := c.list(context.Background(), "", "", 0); err != nil || len(list.Objects) != 0 || kind == "" && len(list.Prefixes) != 0 {
					// (MinIO goes on showing a folder that holds nothing but delete markers.)
					t.Errorf("left: %+v %v", list, err)
				}
			})
		}
	}
}

func TestRealS3Listing(t *testing.T) {
	u := realUser(t, false)
	c := realS3(t, realVar(t, "WRM_REAL_S3"), "")
	c.cfg.Prefix = "team"
	api := realStorage(t, u, c, nil)
	const files, dirs = 1700, 700
	var wg sync.WaitGroup
	jobs := make(chan string)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for key := range jobs {
				if _, err := c.put(context.Background(), key, nil, "", ""); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	for i := 0; i < files; i++ {
		jobs <- fmt.Sprintf("big/file + č %04d", i)
	}
	for i := 0; i < dirs; i++ {
		jobs <- fmt.Sprintf("big/dir + č %04d/", i) // a folder of the storage window
	}
	close(jobs)
	wg.Wait()
	seen, pages, cursor := map[string]bool{}, 0, ""
	for {
		code, b, _, _ := realCall(t, u, "GET", api+"/objects?prefix=big&cursor="+url.QueryEscape(cursor), nil, nil)
		var list s3List
		if code != 200 || json.Unmarshal(b, &list) != nil {
			t.Fatalf("page %d: %d %s", pages, code, b)
		}
		pages++
		for _, o := range list.Objects {
			if seen[o.Key] {
				t.Fatalf("%s twice", o.Key)
			}
			seen[o.Key] = true
		}
		for _, p := range list.Prefixes {
			if seen[p] {
				t.Fatalf("%s twice", p)
			}
			seen[p] = true
		}
		if !list.Truncated {
			break
		}
		cursor = list.Next
	}
	if len(seen) != files+dirs || pages != 3 {
		t.Errorf("%d names on %d pages", len(seen), pages)
	}
}

func TestRealS3Objects(t *testing.T) {
	u := realUser(t, false)
	c := realS3(t, realVar(t, "WRM_REAL_S3"), "")
	api := realStorage(t, u, c, nil)
	obj := func(key string) string { return api + "/object?key=" + url.QueryEscape(key) }
	put := func(key, body string, hdr map[string]string) (int, string) {
		code, b, _, _ := realCall(t, u, "PUT", obj(key), []byte(body), hdr)
		return code, string(b)
	}
	put("ten.txt", "0123456789", nil)
	put("empty.txt", "", nil)
	for _, r := range []struct {
		key, rng string
		code     int
		body     string
	}{
		{"ten.txt", "", 200, "0123456789"},
		{"ten.txt", "bytes=0-0", 206, "0"},
		{"ten.txt", "bytes=3-", 206, "3456789"},
		{"ten.txt", "bytes=-3", 206, "789"},
		{"ten.txt", "bytes=5-99", 206, "56789"},
		{"ten.txt", "bytes=10-", 416, ""},
		{"empty.txt", "", 200, ""},
		{"empty.txt", "bytes=0-", 416, ""},
	} {
		h := map[string]string{}
		if r.rng != "" {
			h["Range"] = r.rng
		}
		code, b, hdr, err := realCall(t, u, "GET", obj(r.key), nil, h)
		if code != r.code || err != nil || code < 400 && string(b) != r.body {
			t.Errorf("%s %q: %d %q %v", r.key, r.rng, code, b, err)
		}
		if code < 400 && hdr.Get("Content-Length") != fmt.Sprint(len(r.body)) {
			t.Errorf("%s %q: Content-Length %q", r.key, r.rng, hdr.Get("Content-Length"))
		}
	}
	if code, b, hdr, err := realCall(t, u, "HEAD", obj("ten.txt"), nil, nil); code != 200 || len(b) != 0 || hdr.Get("Content-Length") != "10" {
		t.Errorf("HEAD: %d %q %q %v", code, b, hdr.Get("Content-Length"), err)
	}

	// Conditions.
	if code, b := put("ten.txt", "new", map[string]string{"If-Match": "00000000000000000000000000000000"}); code != 409 && code != 412 {
		t.Errorf("a wrong etag: %d %s", code, b)
	}
	m, _ := c.head(context.Background(), "ten.txt")
	if code, b := put("ten.txt", "new", map[string]string{"If-Match": m.ETag}); code != 200 {
		t.Errorf("the right etag: %d %s", code, b)
	}
	if code, b := put("missing.txt", "new", map[string]string{"If-Match": m.ETag}); code == 200 {
		t.Errorf("If-Match on a missing object: %d %s", code, b)
	}
	if _, err := c.putNew(context.Background(), "ten.txt", []byte("other"), ""); !nameTaken(err) {
		t.Errorf("putNew over an object: %v", err)
	}
	// (MinIO ignores the condition on a copy; the rename below asks before.)
	move := func(from, to string, overwrite bool) int {
		b, _ := json.Marshal(map[string]interface{}{"from": from, "to": to, "overwrite": overwrite})
		code, _, _, _ := realCall(t, u, "POST", api+"/move", b, map[string]string{"Content-Type": "application/json"})
		return code
	}
	if code := move("empty.txt", "ten.txt", false); code != 409 {
		t.Errorf("rename over an object: %d", code)
	}
	if code := move("nothing.txt", "x.txt", false); code != 404 {
		t.Errorf("rename of nothing: %d", code)
	}
	if code := move("empty.txt", "ten.txt", true); code != 200 {
		t.Errorf("rename with overwrite: %d", code)
	}
	if m, err := c.head(context.Background(), "ten.txt"); err != nil || m.Size != 0 {
		t.Errorf("after the rename: %+v %v", m, err)
	}

	// A folder of the storage window is no file in itself, and one odd name does not hide the others.
	realCall(t, u, "POST", api+"/dir?prefix=folder", nil, nil)
	put("folder/file.txt", "x", nil)
	c.put(context.Background(), "folder/odd\x01name.txt", nil, "", "")
	if list, err := c.list(context.Background(), "folder/", "", 0); err != nil || len(list.Objects) != 2 || list.Objects[0].Key != "folder/file.txt" || list.Objects[1].Key != "folder/odd\x01name.txt" {
		t.Errorf("list: %+v %v", list, err)
	}

	// An object that was stored compressed comes out as it was stored.
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	zw.Write([]byte("body { color: red }"))
	zw.Close()
	realDo(t, c, http.MethodPut, "site.css", nil, gz.Bytes(), http.Header{"Content-Encoding": {"gzip"}, "Content-Type": {"text/css"}})
	if code, b, h, _ := realCall(t, u, "GET", obj("site.css"), nil, map[string]string{"Accept-Encoding": "identity"}); code != 200 || !bytes.Equal(b, gz.Bytes()) || h.Get("Content-Encoding") != "gzip" {
		t.Errorf("a compressed object: %d %q %q", code, b, h.Get("Content-Encoding"))
	}
	if code, b, _, _ := realCall(t, u, "GET", api+"/text?key=site.css", nil, nil); code != 200 || !strings.Contains(string(b), "body { color: red }") {
		t.Errorf("the editor on a compressed object: %d %s", code, b)
	}
}

func TestRealS3Big(t *testing.T) {
	u := realUser(t, false)
	for _, name := range []string{"WRM_REAL_S3", "WRM_REAL_S3_TLS"} {
		c := realS3(t, realVar(t, name), "")
		api := realStorage(t, u, c, nil)
		big := []byte(noise(120<<20, 1))
		start := time.Now()
		if code, b, _, err := realCall(t, u, "PUT", api+"/object?key=big.bin", big, nil); code != 200 {
			t.Fatalf("%s: %d %s %v", name, code, b, err)
		}
		up := time.Since(start)
		code, b, h, err := realCall(t, u, "GET", api+"/object?key=big.bin", nil, nil)
		if code != 200 || !bytes.Equal(b, big) || h.Get("Content-Length") != fmt.Sprint(len(big)) {
			t.Errorf("%s: %d, %d bytes, Content-Length %q, %v", name, code, len(b), h.Get("Content-Length"), err)
		}
		t.Logf("%s: 120 MB up %v, down %v", name, up, time.Since(start)-up)
		if code, b, _, err := realCall(t, u, "GET", api+"/object?key=big.bin", nil, map[string]string{"Range": "bytes=100000000-100000099"}); code != 206 || !bytes.Equal(b, big[100000000:100000100]) {
			t.Errorf("%s: a range: %d, %d bytes, %v", name, code, len(b), err)
		}
		realCall(t, u, "DELETE", api+"/object?key=big.bin", nil, nil)
	}
}

// The server goes away in the middle of a download: the browser must see that the file is not whole.
func TestRealS3CutDownload(t *testing.T) {
	u := realUser(t, false)
	c := realS3(t, realVar(t, "WRM_REAL_S3"), "")
	body := []byte(noise(8<<20, 2))
	if _, err := c.put(context.Background(), "video.mp4", body, "video/mp4", ""); err != nil {
		t.Fatal(err)
	}
	cut := *c
	cut.cfg.Endpoint = realProxy(t, c.cfg.Endpoint, func(client, server net.Conn) {
		go io.Copy(server, client)
		io.CopyN(client, server, 3<<20)
	})
	api := realStorage(t, u, &cut, nil)
	code, b, _, err := realCall(t, u, "GET", api+"/object?key=video.mp4", nil, nil)
	if err == nil {
		t.Errorf("a file of %d bytes came as a complete answer (%d) with %d bytes", len(body), code, len(b))
	}
}

func TestRealS3Certificates(t *testing.T) {
	u := realUser(t, false)
	c := realS3(t, realVar(t, "WRM_REAL_S3_TLS"), "")
	realStorage(t, u, c, nil)
	for name, pin := range map[string]string{"another fingerprint": strings.Repeat("ab", 32), "no fingerprint": ""} {
		var out struct{ Error string }
		code := u.jsonDo("POST", "/api/storages/test", map[string]interface{}{"name": name, "endpoint": c.cfg.Endpoint, "region": "us-east-1", "bucket": c.cfg.Bucket,
			"path_style": true, "access_key": c.cfg.AccessKey, "secret": c.cfg.SecretKey, "ca_fingerprint": pin}, &out)
		if code == 200 || !strings.Contains(out.Error, "certificate") {
			t.Errorf("%s: %d %s", name, code, out.Error)
		}
	}
}

func TestRealS3Refusals(t *testing.T) {
	u := realUser(t, false)
	c := realS3(t, realVar(t, "WRM_REAL_S3"), "")
	for name, v := range map[string]map[string]interface{}{
		"The access key is not valid":                 {"access_key": "nobody"},
		"The secret key or the region does not match": {"secret": "wrong-secret"},
		"The bucket does not exist":                   {"bucket": "wrm-real-nothing"},
		"cannot reach the storage":                    {"endpoint": "http://127.0.0.1:1"},
	} {
		body := map[string]interface{}{"name": "refused", "endpoint": c.cfg.Endpoint, "region": "us-east-1", "bucket": c.cfg.Bucket, "path_style": true,
			"access_key": c.cfg.AccessKey, "secret": c.cfg.SecretKey}
		for k, x := range v {
			body[k] = x
		}
		var out struct{ Error string }
		if code := u.jsonDo("POST", "/api/storages/test", body, &out); code == 200 || !strings.Contains(out.Error, name) {
			t.Errorf("%v: %d %s", v, code, out.Error)
		}
	}
}

// Server-side encryption, and the bucket in the host name instead of the path.
func TestRealS3Variants(t *testing.T) {
	for name, change := range map[string]map[string]interface{}{
		"AES256":       {"sse": "AES256"},
		"aws:kms":      {"sse": "aws:kms"},
		"virtual host": {"path_style": false, "endpoint": strings.Replace(realVar(t, "WRM_REAL_S3"), "127.0.0.1", "localhost", 1)},
	} {
		t.Run(name, func(t *testing.T) {
			u := realUser(t, false)
			c := realS3(t, realVar(t, "WRM_REAL_S3"), "")
			c.cfg.Prefix = "team a"
			api := realStorage(t, u, c, change)
			for _, call := range [][3]string{
				{"PUT", "/object?key=a+b%2B.txt", "one"},
				{"POST", "/move", `{"from":"a b+.txt","to":"c č.txt"}`},
				{"GET", "/text?key=c+%C4%8D.txt", ""},
				{"GET", "/objects", ""},
			} {
				code, b, _, _ := realCall(t, u, call[0], api+call[1], []byte(call[2]), nil)
				if code != 200 {
					t.Fatalf("%v: %d %s", call, code, b)
				}
				var text struct{ Content, ETag string }
				if json.Unmarshal(b, &text); strings.HasPrefix(call[1], "/text") {
					save, _ := json.Marshal(map[string]string{"content": text.Content + " two", "etag": text.ETag})
					if code, b, _, _ := realCall(t, u, "PUT", api+call[1], save, nil); code != 200 {
						t.Fatalf("save: %d %s", code, b)
					}
				}
			}
			h := realDo(t, c, http.MethodGet, "c č.txt", nil, nil, nil)
			if sse, _ := change["sse"].(string); h.Get("Content-Length") != "7" || h.Get("x-amz-server-side-encryption") != sse {
				t.Errorf("%v", h)
			}
		})
	}
}

// A key that may read and write objects but not list the bucket.
func TestRealS3NoListing(t *testing.T) {
	u := realUser(t, false)
	c := realS3(t, realVar(t, "WRM_REAL_S3"), "")
	c.put(context.Background(), "there.txt", []byte("old"), "", "")
	cfg := c.cfg
	cfg.AccessKey = "nolist"
	limited := realClient(t, cfg)
	if _, err := limited.checkAccess(context.Background(), true); err == nil {
		t.Error("a key that may not list was accepted as one that may do everything")
	}
	res, _ := db.Exec(`INSERT INTO storages (user_id, name, endpoint, region, bucket, access_key, secret, allow_write, allow_upload, allow_delete) VALUES (?,?,?,?,?,?,?,0,1,1)`,
		u.userID, "nolist", cfg.Endpoint, cfg.Region, cfg.Bucket, cfg.AccessKey, encryptValue(cfg.SecretKey))
	id, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec(`DELETE FROM storages WHERE id=?`, id) })
	api := fmt.Sprintf("/api/storages/%d", id)
	if code, b, _, _ := realCall(t, u, "PUT", api+"/object?key=new.txt", []byte("new"), nil); code != 200 {
		t.Errorf("a new object: %d %s", code, b)
	}
	if code, b, _, _ := realCall(t, u, "PUT", api+"/object?key=there.txt", []byte("new"), nil); code != 403 {
		t.Errorf("an object that is there, without the permission to write: %d %s", code, b)
	}
	if code, b, _, _ := realCall(t, u, "GET", api+"/object?key=there.txt", nil, nil); code != 200 || string(b) != "old" {
		t.Errorf("read: %d %s", code, b)
	}
	if code, b, _, _ := realCall(t, u, "GET", api+"/objects", nil, nil); code != 502 || !strings.Contains(string(b), "Access denied") {
		t.Errorf("list: %d %s", code, b)
	}
}

// ─── protected backups ───────────────────────────────

// realBackup points the backups at the bucket of c, with the key of user.
func realBackup(t *testing.T, c *s3Client, user string) *backupEnv {
	t.Helper()
	e := newBackupEnv(t, "real-"+newFileObjectID()[:8])
	if _, err := db.Exec(`UPDATE storages SET endpoint=?, bucket=?, prefix='', access_key=?, secret=?, ca_fingerprint=? WHERE id=?`,
		c.cfg.Endpoint, c.cfg.Bucket, user, encryptValue(c.cfg.SecretKey), c.cfg.CAFingerprint, e.storage); err != nil {
		t.Fatal(err)
	}
	e.on(t)
	return e
}

func realProbe(t *testing.T) backupState {
	t.Helper()
	s, err := confirmedBackupStorage()
	if err != nil {
		t.Fatal(err)
	}
	st, err := probeBackupTarget(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func realRetention(t *testing.T, c *s3Client, mode string) {
	t.Helper()
	realDo(t, c, http.MethodPut, "", url.Values{"object-lock": {""}},
		[]byte(`<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>`+mode+`</Mode><Days>1</Days></DefaultRetention></Rule></ObjectLockConfiguration>`), nil)
}

func TestRealBackupProbe(t *testing.T) {
	for _, tc := range []struct{ bucket, retention, user, deletable, lock, overwrite string }{
		{"lock", "", "writer", "no", "yes", "avoided"},
		{"lock", "COMPLIANCE", "writer", "no", "yes", "avoided"},
		{"lock", "", "marker", "marker", "yes", "avoided"},
		{"lock", "", "", "yes", "yes", "avoided"},
		{"lock", "GOVERNANCE", "", "marker", "yes", "avoided"},
		{"lock", "COMPLIANCE", "", "marker", "yes", "avoided"},
		{"versioned", "", "writer", "no", "no", "avoided"},
		{"versioned", "", "", "yes", "no", "avoided"},
		{"", "", "writer", "no", "no", "avoided"},
		{"", "", "", "yes", "no", "avoided"},
	} {
		t.Run(tc.bucket+" "+tc.retention+" "+tc.user, func(t *testing.T) {
			c := realS3(t, realVar(t, "WRM_REAL_S3"), tc.bucket)
			if tc.retention != "" {
				realRetention(t, c, tc.retention)
			}
			user := tc.user
			if user == "" {
				user = c.cfg.AccessKey
			}
			realBackup(t, c, user)
			st := realProbe(t)
			if st.Deletable != tc.deletable || st.Lock != tc.lock || st.LockMode != tc.retention || st.Overwrite != tc.overwrite {
				t.Errorf("%+v", st)
			}
		})
	}
}

// A complete backup with the write-only key, fetched with another key and restored.
func TestRealBackupAndRestore(t *testing.T) {
	for _, name := range []string{"WRM_REAL_S3", "WRM_REAL_S3_TLS"} {
		c := realS3(t, realVar(t, name), "lock")
		user := "writer"
		if name == "WRM_REAL_S3_TLS" {
			user = c.cfg.AccessKey // this server has no other users
		}
		e := realBackup(t, c, user)
		run, err := runBackup(context.Background(), "daily", 0)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.get(context.Background(), run.ObjectKey, "")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Header.Get("x-amz-object-lock-mode") != "COMPLIANCE" || int64(len(body)) != run.Size {
			t.Errorf("%s: %d of %d bytes, %v", name, len(body), run.Size, resp.Header)
		}
		until, _ := time.Parse(time.RFC3339, resp.Header.Get("x-amz-object-lock-retain-until-date"))
		if want, _ := time.Parse(time.RFC3339, run.RetainUntil); !until.Equal(want) {
			t.Errorf("locked until %v, WRM says %v", until, want)
		}
		if err := c.deleteVersion(context.Background(), run.ObjectKey, resp.Header.Get("x-amz-version-id")); !deleteRefused(err) {
			t.Errorf("the backup could be deleted: %v", err)
		}
		file := filepath.Join(t.TempDir(), "b"+backupSuffix)
		if err := os.WriteFile(file, body, 0o600); err != nil {
			t.Fatal(err)
		}
		useKey(t)
		if rep, code := restoreTest(t, file, e.identity); code != 0 {
			t.Errorf("restore test: %+v", rep)
		}
		var out, errOut bytes.Buffer
		dir := t.TempDir()
		if code := runRestoreCLI(file, e.identity, dir, false, &out, &errOut); code != 0 || !exists(filepath.Join(dir, backupDBName)) {
			t.Errorf("restore: %d %s %s", code, out.String(), errOut.String())
		}
	}
}

// The first connection of an upload breaks in the middle, the next one works; after that the
// server is away.
func TestRealBackupInterrupted(t *testing.T) {
	c := realS3(t, realVar(t, "WRM_REAL_S3"), "lock")
	realBackup(t, c, "writer")
	db.Exec(`CREATE TABLE real_padding (v TEXT)`)
	t.Cleanup(func() { db.Exec(`DROP TABLE real_padding`) })
	db.Exec(`INSERT INTO real_padding VALUES (?)`, noise(3<<20, 3)) // more than the buffers of a connection
	run := func(mode string) (backupRun, error) {
		var conns atomic.Int32
		addr := realProxy(t, c.cfg.Endpoint, func(client, server net.Conn) {
			first := conns.Add(1) == 1
			switch {
			case mode == "away":
			case mode == "cut upload" && first:
				io.CopyN(server, client, 1<<20)
			case mode == "cut answer" && first: // everything arrives, the answer gets lost
				go io.Copy(server, client)
				io.ReadFull(server, make([]byte, 1))
			default:
				go io.Copy(server, client)
				io.Copy(client, server)
			}
		})
		db.Exec(`UPDATE storages SET endpoint=? WHERE id=?`, addr, settingInt("backup_storage_id"))
		updateBackupState(func(b *backupState) { b.TargetID = 0 })
		run, err := runBackup(context.Background(), "interval", 0)
		t.Logf("%s: %d connections, %s, %v", mode, conns.Load(), filepath.Base(run.ObjectKey), err)
		return run, err
	}
	for _, mode := range []string{"cut upload", "cut answer"} {
		done, err := run(mode)
		if err != nil {
			t.Fatal(err)
		}
		if meta, err := c.head(context.Background(), done.ObjectKey); err != nil || meta.Size != done.Size {
			t.Errorf("%s: %+v %v, sent %d", mode, meta, err, done.Size)
		}
	}
	if failed, err := run("away"); err == nil || failed.Status != "failed" || failed.RetainUntil != "" {
		t.Errorf("the server is away: %+v %v", failed, err)
	}
	noWorkDirs(t)
}

// A bucket without Object Lock refuses the lock date: the run fails and says why.
func TestRealBackupNeedsLock(t *testing.T) {
	c := realS3(t, realVar(t, "WRM_REAL_S3"), "versioned")
	realBackup(t, c, "writer")
	if _, err := runBackup(context.Background(), "interval", 0); err == nil || !strings.Contains(err.Error(), "ObjectLock") {
		t.Errorf("%v", err)
	}
	if st, _ := readBackupState(); st.NoCondition {
		t.Error("the refusal was taken for one of If-None-Match")
	}
}

// ─── recordings and addon files ──────────────────────

func TestRealFileStorage(t *testing.T) {
	for _, kind := range []string{"", "versioned"} {
		t.Run(kind, func(t *testing.T) {
			c := realS3(t, realVar(t, "WRM_REAL_S3"), kind)
			e := newFileEnv(t, "real"+kind)
			db.Exec(`UPDATE storages SET endpoint=?, bucket=?, access_key=?, secret=? WHERE id=?`, c.cfg.Endpoint, c.cfg.Bucket, c.cfg.AccessKey, encryptValue(c.cfg.SecretKey), e.storage)
			e.enable()
			small, big := e.record("small čćšđž"), e.record(noise(30<<20, 4))
			e.tick()
			for _, r := range []testRecording{small, big} {
				if o := objectOf(t, fileKindRecording, r.rel); (o.Version != "") != (kind == "versioned") {
					t.Errorf("%+v", o)
				}
				os.Remove(r.local())
				e.wantPlays("from the storage", r)
			}
		})
	}
}

// ─── key stores ──────────────────────────────────────

// realAPI sends one request to a test server with the CA of the script and returns the answer.
func realAPI(t *testing.T, r *http.Request) []byte {
	t.Helper()
	hc, err := keystoreHTTPClient(filepath.Join(realVar(t, "WRM_REAL_DIR"), "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hc.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		t.Fatalf("%s %s: %d %s", r.Method, r.URL, resp.StatusCode, b)
	}
	return b
}

func realVault(t *testing.T, method, path string, in map[string]interface{}) (data map[string]interface{}) {
	t.Helper()
	b, _ := json.Marshal(in)
	r, _ := http.NewRequest(method, realVar(t, "WRM_REAL_VAULT")+"/v1/"+path, bytes.NewReader(b))
	r.Header.Set("X-Vault-Token", realVar(t, "WRM_REAL_VAULT_TOKEN"))
	var out map[string]interface{}
	json.Unmarshal(realAPI(t, r), &out)
	for _, k := range []string{"data", "auth"} {
		if m, ok := out[k].(map[string]interface{}); ok {
			return m
		}
	}
	return out
}

// TestRealVault follows the help article "Key store and encryption key".
func TestRealVault(t *testing.T) {
	addr := realVar(t, "WRM_REAL_VAULT")
	name := "wrm-" + newFileObjectID()[:8]
	realVault(t, "POST", "sys/mounts/"+name, map[string]interface{}{"type": "transit"})
	realVault(t, "POST", name+"/keys/wrm", nil)
	policy := func(paths ...string) {
		p := ""
		for _, op := range paths {
			p += fmt.Sprintf("path \"%s/%s/wrm\" { capabilities = [\"update\"] }\n", name, op)
		}
		realVault(t, "PUT", "sys/policies/acl/"+name, map[string]interface{}{"policy": p})
	}
	policy("encrypt", "decrypt")
	realVault(t, "POST", "sys/auth/"+name, map[string]interface{}{"type": "approle"})
	token := realVault(t, "POST", "auth/token/create", map[string]interface{}{"policies": []string{name}, "ttl": "10m"})["client_token"].(string)

	clearKeystoreEnv(t)
	env := []string{"WRM_KEYSTORE=vault-transit", "WRM_KEYSTORE_URL=" + addr, "WRM_KEYSTORE_KEY=wrm", "WRM_KEYSTORE_MOUNT=" + name,
		"WRM_KEYSTORE_TOKEN=" + token, "WRM_KEYSTORE_CA_FILE=" + filepath.Join(realVar(t, "WRM_REAL_DIR"), "ca.pem"),
		"WRM_V1452_TLS=" + strings.TrimPrefix(addr, "https://")}
	e := newV1452Env(t, env...)
	if code, out := e.main("-keystore-wrap"); code != 0 || !strings.Contains(out, "unwrap check passed") {
		t.Fatalf("wrap: %d %s", code, out)
	}
	first := e.start()
	if again := e.start(); again.Check != first.Check || again.Kind != keyKindKeystore {
		t.Fatalf("a second start: %+v", again)
	}
	// A new version of the key in Vault, and a new data key.
	realVault(t, "POST", name+"/keys/wrm/rotate", nil)
	e.start()
	if code, out := e.main("-keystore-wrap"); code != 0 {
		t.Fatalf("wrap again: %d %s", code, out)
	}
	if w, err := readWrappedKey(filepath.Join(e.dir, "encryption.key.wrapped")); err != nil || !strings.HasPrefix(w.Ciphertext, "vault:v2:") {
		t.Errorf("wrapped with %+v %v", w, err)
	}
	if code, out := e.run("rotate"); code != 0 {
		t.Fatalf("rotate: %d %s", code, out)
	}
	if r := e.start(); r.Check == first.Check {
		t.Error("the data key is the old one")
	}

	// What stops the start, and what it says then.
	policy("encrypt")
	e.refuses("no permission to decrypt", "permission denied")
	policy("encrypt", "decrypt")
	e.refuses("a wrong token", "permission denied", "WRM_KEYSTORE_TOKEN=hvs.wrong")
	short := realVault(t, "POST", "auth/token/create", map[string]interface{}{"policies": []string{name}, "ttl": "1s"})["client_token"].(string)
	time.Sleep(2 * time.Second)
	e.refuses("an expired token", "permission denied", "WRM_KEYSTORE_TOKEN="+short)
	e.refuses("no CA", "certificate", "WRM_KEYSTORE_CA_FILE=")
	realVault(t, "PUT", "sys/seal", nil)
	unseal := func() {
		realVault(t, "PUT", "sys/unseal", map[string]interface{}{"key": realVar(t, "WRM_REAL_VAULT_UNSEAL")})
	}
	t.Cleanup(unseal)
	e.refuses("sealed", "Vault is sealed")
	unseal()
	waitUntil(t, "Vault to be ready", func() bool { code, _ := e.run("start"); return code == 0 })
	realVault(t, "POST", name+"/keys/wrm/config", map[string]interface{}{"deletion_allowed": true})
	realVault(t, "DELETE", name+"/keys/wrm", nil)
	e.refuses("the key is deleted", "encryption key not found")
	realVault(t, "POST", name+"/keys/wrm", nil)
	e.refuses("another key with this name", "invalid ciphertext")
}

func TestRealVaultAppRole(t *testing.T) {
	addr := realVar(t, "WRM_REAL_VAULT")
	name := "wrm-" + newFileObjectID()[:8]
	realVault(t, "POST", "sys/mounts/transit-"+name, map[string]interface{}{"type": "transit"})
	realVault(t, "POST", "transit-"+name+"/keys/wrm", nil)
	realVault(t, "PUT", "sys/policies/acl/"+name, map[string]interface{}{"policy": `path "transit-` + name + `/+/wrm" { capabilities = ["update"] }`})
	if _, ok := realVault(t, "GET", "sys/auth", nil)["approle/"]; !ok {
		realVault(t, "POST", "sys/auth/approle", map[string]interface{}{"type": "approle"})
	}
	role := "auth/approle/role/" + name
	realVault(t, "POST", role, map[string]interface{}{"token_policies": name, "token_ttl": "5m", "secret_id_bound_cidrs": "127.0.0.1/32", "token_bound_cidrs": "127.0.0.1/32"})
	id := realVault(t, "GET", role+"/role-id", nil)["role_id"].(string)
	secret := realVault(t, "POST", role+"/secret-id", nil)["secret_id"].(string)
	file := filepath.Join(t.TempDir(), "secret-id")
	os.WriteFile(file, []byte(secret+"\n"), 0o600)

	clearKeystoreEnv(t)
	setenvs(t, "WRM_KEYSTORE=vault-transit", "WRM_KEYSTORE_URL="+addr, "WRM_KEYSTORE_KEY=wrm", "WRM_KEYSTORE_MOUNT=transit-"+name,
		"WRM_KEYSTORE_ROLE_ID="+id, "WRM_KEYSTORE_SECRET_ID_FILE="+file, "WRM_KEYSTORE_CA_FILE="+filepath.Join(realVar(t, "WRM_REAL_DIR"), "ca.pem"))
	tokens := func() int {
		return len(realVault(t, "GET", "auth/token/accessors?list=true", nil)["keys"].([]interface{}))
	}
	before := tokens()
	v1452RoundTrip(t)
	if after := tokens(); after != before {
		t.Errorf("%d tokens are left behind", after-before)
	}
	realVault(t, "POST", role+"/secret-id/destroy", map[string]interface{}{"secret_id": secret})
	if msg := v1452WrapError(t); !strings.Contains(msg, "invalid role or secret ID") || strings.Contains(msg, secret) {
		t.Errorf("a destroyed secret ID: %s", msg)
	}
}

// realAWS calls the AWS server of the script. The answer is JSON (KMS) or XML (IAM).
func realAWS(t *testing.T, service, target, body string) string {
	t.Helper()
	r, _ := http.NewRequest("POST", realVar(t, "WRM_REAL_KMS")+"/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if target != "" {
		r.Header.Set("Content-Type", "application/x-amz-json-1.1")
		r.Header.Set("X-Amz-Target", target)
	}
	if err := sigV4Sign(r, []byte(body), "setup", "setup", "", "eu-central-1", service, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	return string(realAPI(t, r))
}

// The signature and the permissions are checked by the server: moto does both after /reset-auth.
func TestRealKMS(t *testing.T) {
	addr := realVar(t, "WRM_REAL_KMS")
	checked := func(on bool) {
		r, _ := http.NewRequest("POST", addr+"/moto-api/reset-auth", strings.NewReader(map[bool]string{true: "0", false: "inf"}[on]))
		realAPI(t, r)
	}
	t.Cleanup(func() { checked(false) })
	checked(false)
	user := "wrm-" + newFileObjectID()[:8]
	var made struct {
		KeyMetadata struct{ KeyId, Arn string }
	}
	json.Unmarshal([]byte(realAWS(t, "kms", "TrentService.CreateKey", `{}`)), &made)
	key := made.KeyMetadata
	realAWS(t, "kms", "TrentService.CreateAlias", `{"AliasName":"alias/`+user+`","TargetKeyId":"`+key.KeyId+`"}`)
	realAWS(t, "iam", "", "Action=CreateUser&Version=2010-05-08&UserName="+user)
	policy := func(actions string) {
		doc := `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":[` + actions + `],"Resource":"*"}]}`
		realAWS(t, "iam", "", "Action=PutUserPolicy&Version=2010-05-08&PolicyName=wrm&UserName="+user+"&PolicyDocument="+url.QueryEscape(doc))
	}
	policy(`"kms:Encrypt","kms:Decrypt"`)
	access := realAWS(t, "iam", "", "Action=CreateAccessKey&Version=2010-05-08&UserName="+user)
	between := func(tag string) string {
		_, rest, _ := strings.Cut(access, "<"+tag+">")
		v, _, _ := strings.Cut(rest, "<")
		return v
	}
	clearKeystoreEnv(t)
	env := []string{"WRM_KEYSTORE=aws-kms", "WRM_KEYSTORE_URL=" + addr, "WRM_KEYSTORE_KEY=" + key.Arn, "WRM_KEYSTORE_REGION=eu-central-1",
		"AWS_ACCESS_KEY_ID=" + between("AccessKeyId"), "AWS_SECRET_ACCESS_KEY=" + between("SecretAccessKey"),
		"WRM_KEYSTORE_CA_FILE=" + filepath.Join(realVar(t, "WRM_REAL_DIR"), "ca.pem"), "WRM_V1452_TLS=" + strings.TrimPrefix(addr, "https://")}
	setenvs(t, env...)
	checked(true)
	v1452RoundTrip(t)
	for _, name := range []string{key.KeyId, "alias/" + user} {
		t.Setenv("WRM_KEYSTORE_KEY", name)
		v1452RoundTrip(t)
	}
	t.Setenv("WRM_KEYSTORE_KEY", key.Arn)
	t.Setenv("AWS_SECRET_ACCESS_KEY", "wrong-secret-key")
	if msg := v1452WrapError(t); !strings.Contains(msg, "HTTP 403") || // moto gives the reason as XML, AWS as JSON
		strings.Contains(msg, "wrong-secret-key") {
		t.Errorf("a wrong secret key: %s", msg)
	}

	e := newV1452Env(t, env...)
	if code, out := e.main("-keystore-wrap"); code != 0 || !strings.Contains(out, "unwrap check passed") {
		t.Fatalf("wrap: %d %s", code, out)
	}
	e.start()
	checked(false)
	policy(`"kms:Encrypt"`)
	checked(true)
	e.refuses("no permission to decrypt", "HTTP 403")
	checked(false)
	policy(`"kms:Encrypt","kms:Decrypt"`)
	realAWS(t, "kms", "TrentService.RotateKeyOnDemand", `{"KeyId":"`+key.KeyId+`"}`)
	e.start()
	realAWS(t, "kms", "TrentService.DisableKey", `{"KeyId":"`+key.KeyId+`"}`)
	e.refuses("the key is disabled", "is disabled")
}

// ─── SIEM ────────────────────────────────────────────

func realCA(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(realVar(t, "WRM_REAL_DIR"), "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// realSyslogGot returns what syslog-ng wrote for the entries of this user, in their order.
func realSyslogGot(t *testing.T, user string) (out []map[string]interface{}) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(realVar(t, "WRM_REAL_DIR"), "syslog.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("%v: %.300s", err, line)
		}
		if strings.Contains(line, user) {
			out = append(out, m)
		}
	}
	return out
}

// realSIEM adds a syslog destination and returns a function that writes entries for its tag.
func realSIEM(t *testing.T, addr string, change map[string]interface{}) (sid int, tag string, write func(n int, detail string)) {
	t.Helper()
	admin := realUser(t, true)
	cfg := map[string]interface{}{"ca_pem": realCA(t), "actions": []string{"auth."}}
	body := map[string]interface{}{"name": "real " + newFileObjectID()[:8], "kind": "syslog", "url": addr, "config": cfg}
	for k, v := range change {
		if k == "secret" {
			body[k] = v
		} else {
			cfg[k] = v
		}
	}
	tag = "tag-" + newFileObjectID()[:12]
	return newSIEM(t, admin, body), tag, func(n int, detail string) {
		for i := 0; i < n; i++ {
			auditLogAs(nil, admin.userID, `demo "user" ] \ čćšđž 😀 `+tag, "auth.login_failed", "", map[string]interface{}{"n": i, "note": detail})
		}
	}
}

// realSyslogRestart stops syslog-ng with this signal and starts it again after a pause.
func realSyslogRestart(t *testing.T, sig syscall.Signal, pause time.Duration) {
	t.Helper()
	dir := realVar(t, "WRM_REAL_DIR")
	b, _ := os.ReadFile(filepath.Join(dir, "syslog.pid"))
	var pid int
	fmt.Sscan(string(b), &pid)
	syscall.Kill(pid, sig)
	waitUntil(t, "syslog-ng to end", func() bool {
		c, err := net.Dial("tcp", os.Getenv("WRM_REAL_SYSLOG"))
		if err == nil {
			c.Close()
		}
		return err != nil
	})
	time.Sleep(pause)
	cmd := exec.Command(filepath.Join(dir, "syslog-start"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go cmd.Wait()
	os.WriteFile(filepath.Join(dir, "syslog.pid"), []byte(fmt.Sprintln(cmd.Process.Pid)), 0o600)
}

func TestRealSyslog(t *testing.T) {
	addr := realVar(t, "WRM_REAL_SYSLOG")
	sid, tag, write := realSIEM(t, addr, nil)
	notes := []string{"plain", "line\nbreak\r\ttab\x01", `quote " ] \ end`, "čćšđž 😀 \u2028", strings.Repeat("dugačko ", 6000)}
	for _, note := range notes {
		write(1, note)
	}
	siemFlush()
	if d, _ := loadSIEM(sid); d.LastError != "" || d.Sent != int64(len(notes)) {
		t.Fatalf("sent %d, %s", d.Sent, d.LastError)
	}
	waitUntil(t, "syslog-ng to write the entries", func() bool { return len(realSyslogGot(t, tag)) >= len(notes) })
	for i, m := range realSyslogGot(t, tag) {
		sd, _ := m["_SDATA"].(map[string]interface{})
		fields, _ := sd["wrm@32473"].(map[string]interface{})
		var ev struct {
			Details struct{ Note, Text string }
			Hash    struct{ This string }
			User    struct{ Name string }
		}
		if err := json.Unmarshal([]byte(fmt.Sprint(m["MESSAGE"])), &ev); err != nil {
			t.Errorf("%d: %v", i, err)
		}
		if m["PROGRAM"] != "wrm" || m["MSGID"] != "auth.login_failed" || m["PRIORITY"] != "warning" || m["FACILITY"] != "authpriv" ||
			fields["user"] != ev.User.Name || !strings.HasPrefix(ev.User.Name, `demo "user" ] \ čćšđž`) || fields["hash"] != ev.Hash.This || ev.Hash.This == "" {
			t.Errorf("%d: %+v %+v", i, m, ev)
		}
		if ev.Details.Note != notes[i] && !(i == len(notes)-1 && strings.HasPrefix(ev.Details.Text, `{"n":0,"note":"dugačko `)) {
			t.Errorf("%d: %+v", i, ev.Details)
		}
	}
}

// syslog-ng restarts while thousands of entries go out: every one arrives. The batch that was
// under way may come twice.
func TestRealSyslogRestarts(t *testing.T) {
	addr := realVar(t, "WRM_REAL_SYSLOG")
	for name, sig := range map[string]syscall.Signal{"stopped": syscall.SIGTERM, "killed": syscall.SIGKILL} {
		t.Run(name, func(t *testing.T) {
			sid, tag, write := realSIEM(t, addr, nil)
			const n = 3000
			write(n, strings.Repeat("x", 500))
			stop := make(chan bool)
			go func() {
				defer close(stop)
				for i := 0; i < 4; i++ {
					time.Sleep(time.Duration(30+20*i) * time.Millisecond)
					realSyslogRestart(t, sig, time.Duration(i%2)*300*time.Millisecond)
				}
			}()
			failures := 0
			for end := time.Now().Add(2 * time.Minute); time.Now().Before(end); {
				siemFlush()
				d, _ := loadSIEM(sid)
				failures = int(d.Failed)
				if d.Sent >= n && d.LastError == "" {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			<-stop
			time.Sleep(time.Second)
			seen := map[string]int{}
			for _, m := range realSyslogGot(t, tag) {
				var ev struct{ Details struct{ N int } }
				json.Unmarshal([]byte(fmt.Sprint(m["MESSAGE"])), &ev)
				seen[fmt.Sprint(ev.Details.N)]++
			}
			twice := 0
			for _, c := range seen {
				twice += c - 1
			}
			t.Logf("%d of %d arrived, %d again, %d failed deliveries", len(seen), n, twice, failures)
			if len(seen) != n {
				t.Errorf("%d entries are lost", n-len(seen))
			}
		})
	}
}

func realClientCert(t *testing.T) map[string]interface{} {
	t.Helper()
	cert, _ := os.ReadFile(filepath.Join(realVar(t, "WRM_REAL_DIR"), "client.pem"))
	key, _ := os.ReadFile(filepath.Join(realVar(t, "WRM_REAL_DIR"), "client.key"))
	return map[string]interface{}{"client_cert": string(cert), "secret": string(key)}
}

func TestRealSyslogClientCertificate(t *testing.T) {
	addr := realVar(t, "WRM_REAL_SYSLOG_MUTUAL")
	for name, change := range map[string]map[string]interface{}{"with": realClientCert(t), "without": {}} {
		sid, tag, write := realSIEM(t, addr, change)
		write(3, name)
		siemFlush()
		d, _ := loadSIEM(sid)
		time.Sleep(500 * time.Millisecond)
		got := len(realSyslogGot(t, tag))
		if name == "with" && (got != 3 || d.LastError != "") || name == "without" && (got != 0 || d.LastError == "" || d.Sent != 0) {
			t.Errorf("%s: %d arrived, sent %d, %s", name, got, d.Sent, d.LastError)
		}
		db.Exec(`DELETE FROM siem_destinations WHERE id=?`, sid)
	}
}

// syslog-ng ends the connection at a message above its log-msg-size and says nothing. The entries
// after that one must arrive all the same.
func TestRealSyslogLongMessage(t *testing.T) {
	addr := realVar(t, "WRM_REAL_SYSLOG_MUTUAL")
	sid, tag, write := realSIEM(t, addr, realClientCert(t))
	write(20, "before")
	write(1, strings.Repeat("long ", 500))
	write(60, "after")
	for i := 0; i < 5; i++ {
		siemFlush()
		if d, _ := loadSIEM(sid); d.LastError == "" && d.Sent == 81 {
			break
		}
	}
	time.Sleep(500 * time.Millisecond)
	seen := map[string]bool{}
	for _, m := range realSyslogGot(t, tag) {
		var ev struct {
			Details struct {
				N    int
				Note string
			}
		}
		json.Unmarshal([]byte(fmt.Sprint(m["MESSAGE"])), &ev)
		seen[fmt.Sprint(ev.Details.Note, ev.Details.N)] = true
	}
	if len(seen) != 80 {
		t.Errorf("%d of the 80 short entries arrived", len(seen))
	}
}
