package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// v1458Bucket stands before the stub and answers HEAD and conditional writes as a test wants.
type v1458Bucket struct {
	*s3Stub
	mu          sync.Mutex
	head        int  // answer to every HEAD, 0 = the truth
	noList      bool // a missing object is "forbidden", as with a key without s3:ListBucket
	noCondition bool // does not know If-None-Match
}

func (b *v1458Bucket) mode(head int, noList, noCondition bool) {
	b.mu.Lock()
	b.head, b.noList, b.noCondition = head, noList, noCondition
	b.mu.Unlock()
}

func (b *v1458Bucket) content(key string) string {
	b.s3Stub.mu.Lock()
	defer b.s3Stub.mu.Unlock()
	body, ok := b.objects["team-a/"+key]
	if !ok {
		return "(missing)"
	}
	return string(body)
}

func (b *v1458Bucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	head, noList, noCondition := b.head, b.noList, b.noCondition
	b.mu.Unlock()
	key, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/"+b.bucket+"/team-a/"))
	there := b.content(key) != "(missing)"
	switch {
	case r.Method == http.MethodHead && head != 0:
		w.WriteHeader(head)
		return
	case r.Method == http.MethodHead && noList && !there:
		w.WriteHeader(http.StatusForbidden)
		return
	case r.Header.Get("If-None-Match") != "" && noCondition:
		b.fail(w, http.StatusNotImplemented, "NotImplemented", "A header you provided implies functionality that is not implemented")
		return
	case r.Header.Get("If-None-Match") != "" && there:
		b.fail(w, http.StatusPreconditionFailed, "PreconditionFailed", "At least one of the pre-conditions you specified did not hold")
		return
	}
	b.s3Stub.ServeHTTP(w, r)
}

// TestV1458StorageHead: whether an object is there decides which right a write needs. Only
// "not found" means that it is new; everything else must not replace an object.
func TestV1458StorageHead(t *testing.T) {
	setSetting("storages_enabled", "1")
	bucket := &v1458Bucket{s3Stub: newS3Stub(t, "wrm-test-bucket", "AKIASTORAGE", "secret-storage-key")}
	s3 := httptest.NewServer(bucket)
	t.Cleanup(s3.Close)
	app := newTestServer(t)
	u := newTestUser(t, app, "v1458-storage-head", false)
	add := func(name string, write bool) string {
		t.Helper()
		var c Storage
		if code := u.jsonDo("POST", "/api/storages", map[string]interface{}{"name": name, "endpoint": s3.URL, "region": "us-east-1",
			"bucket": "wrm-test-bucket", "prefix": "team-a", "path_style": true, "access_key": "AKIASTORAGE", "secret": "secret-storage-key",
			"allow_write": write, "allow_delete": write, "allow_upload": true}, &c); code != 200 {
			t.Fatalf("storage %s: %d", name, code)
		}
		return "/api/storages/" + strconv.Itoa(c.ID)
	}
	uploads, full := add("v1458-uploads", false), add("v1458-full", true)

	put := func(storage, key string) int {
		return u.jsonDo("PUT", storage+"/object?key="+key, "NEW", nil)
	}
	move := func(from, to string) int {
		return u.jsonDo("POST", full+"/move", map[string]interface{}{"from": from, "to": to, "overwrite": false}, nil)
	}
	reset := func() {
		bucket.put("team-a/there.json", []byte("ORIGINAL"))
		bucket.put("team-a/other.json", []byte("OTHER"))
		bucket.s3Stub.mu.Lock()
		delete(bucket.objects, "team-a/new.json")
		bucket.s3Stub.mu.Unlock()
	}
	const wrote = `"NEW"` // jsonDo sends the text as JSON

	for _, c := range []struct {
		name                string
		head                int
		noList, noCondition bool
		do                  func() int
		want                int
		key, content        string
	}{
		{"upload over an object", 0, false, false, func() int { return put(uploads, "there.json") }, 403, "there.json", "ORIGINAL"},
		{"upload of a new object", 0, false, false, func() int { return put(uploads, "new.json") }, 200, "new.json", wrote},
		{"change with the right to", 0, false, false, func() int { return put(full, "there.json") }, 200, "there.json", wrote},
		{"move onto an object", 0, false, false, func() int { return move("other.json", "there.json") }, 409, "there.json", "ORIGINAL"},

		{"HEAD 503: upload", 503, false, false, func() int { return put(uploads, "there.json") }, 502, "there.json", "ORIGINAL"},
		{"HEAD 503: move", 503, false, false, func() int { return move("other.json", "there.json") }, 502, "there.json", "ORIGINAL"},
		{"HEAD 400: upload", 400, false, false, func() int { return put(uploads, "there.json") }, 502, "there.json", "ORIGINAL"},

		// The object comes into being between the question and the write.
		{"HEAD 404, but there: upload", 404, false, false, func() int { return put(uploads, "there.json") }, 409, "there.json", "ORIGINAL"},

		// A key that may not list the bucket: 403 for what is missing.
		{"no listing: new object", 0, true, false, func() int { return put(uploads, "new.json") }, 200, "new.json", wrote},
		{"no listing: move to a new name", 0, true, false, func() int { return move("other.json", "new.json") }, 200, "new.json", "OTHER"},
		// A key that may only write: 403 for everything.
		{"write-only: upload over an object", 403, false, false, func() int { return put(uploads, "there.json") }, 403, "there.json", "ORIGINAL"},
		{"write-only: change with the right to", 403, false, false, func() int { return put(full, "there.json") }, 200, "there.json", wrote},
		{"write-only, no condition: upload", 403, false, true, func() int { return put(uploads, "there.json") }, 403, "there.json", "ORIGINAL"},

		// A storage that does not know the condition works as before.
		{"no condition: new object", 0, false, true, func() int { return put(uploads, "new.json") }, 200, "new.json", wrote},
		{"no condition: move", 0, false, true, func() int { return move("other.json", "new.json") }, 200, "new.json", "OTHER"},
	} {
		reset()
		bucket.mode(c.head, c.noList, c.noCondition)
		if code := c.do(); code != c.want {
			t.Errorf("%s: %d, want %d", c.name, code, c.want)
		}
		if got := bucket.content(c.key); got != c.content {
			t.Errorf("%s: %s is %q, want %q", c.name, c.key, got, c.content)
		}
		if strings.Contains(c.name, "move") && c.want != 200 && bucket.content("other.json") != "OTHER" {
			t.Errorf("%s: the source is gone", c.name)
		}
	}
}
