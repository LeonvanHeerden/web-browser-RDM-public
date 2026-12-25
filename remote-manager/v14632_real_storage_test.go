package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the tests against real servers (real_storage_test.go) found, repeated with fake ones.

func v14632Storage(t *testing.T, name string, h http.HandlerFunc) (*testClient, string) {
	t.Helper()
	setSetting("storages_enabled", "1")
	s3 := httptest.NewServer(h)
	t.Cleanup(s3.Close)
	u := newTestUser(t, newTestServer(t), "v14632-"+name, false)
	res, err := db.Exec(`INSERT INTO storages (user_id, name, endpoint, region, bucket, access_key, secret, allow_write, allow_upload) VALUES (?,?,?,'us-east-1','demo-bucket','AKIADEMO',?,1,1)`,
		u.userID, name, s3.URL, encryptValue("demo-secret-value"))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	t.Cleanup(func() { db.Exec(`DELETE FROM storages WHERE id=?`, id) })
	return u, fmt.Sprintf("/api/storages/%d", id)
}

// A download that the storage breaks off must not look like the whole file.
func TestV14632CutDownload(t *testing.T) {
	u, api := v14632Storage(t, "cut", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=900000-" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			io.WriteString(w, `<Error><Code>InvalidRange</Code><Message>The requested range is not satisfiable</Message></Error>`)
			return
		}
		w.Header().Set("Content-Length", "900000")
		w.Write(make([]byte, 500000))
		panic(http.ErrAbortHandler)
	})
	resp := u.do("GET", api+"/object?key=video.mp4", nil, "")
	defer resp.Body.Close()
	n, err := io.Copy(io.Discard, resp.Body)
	if err == nil || resp.ContentLength != 900000 {
		t.Errorf("%d of 900000 bytes came as a complete answer (Content-Length %d)", n, resp.ContentLength)
	}
	req, _ := http.NewRequest("GET", u.srv.URL+api+"/object?key=video.mp4", nil)
	req.AddCookie(u.cookie)
	req.Header.Set("Range", "bytes=900000-")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("a range after the end: %v %v", resp, err)
	}
}

// An object with Content-Encoding: gzip is passed on as it is stored. The editor gets the text.
func TestV14632CompressedObject(t *testing.T) {
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	io.WriteString(zw, "body { color: red }")
	zw.Close()
	u, api := v14632Storage(t, "compressed", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "" {
			t.Errorf("WRM asks for %q", r.Header.Get("Accept-Encoding"))
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "text/css")
		w.Write(gz.Bytes())
	})
	req, _ := http.NewRequest("GET", u.srv.URL+api+"/object?key=site.css", nil)
	req.AddCookie(u.cookie)
	req.Header.Set("Accept-Encoding", "identity") // or the client of the test unpacks it
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if b, _ := io.ReadAll(resp.Body); !bytes.Equal(b, gz.Bytes()) || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("%q %q", resp.Header.Get("Content-Encoding"), b)
	}
	var text struct{ Content string }
	if code := u.jsonDo("GET", api+"/text?key=site.css", nil, &text); code != 200 || text.Content != "body { color: red }" {
		t.Errorf("the editor: %d %q", code, text.Content)
	}
}

// One key with a control character must not make a folder unreadable, and the object that marks
// the folder is no file in it.
func TestV14632Listing(t *testing.T) {
	for _, encodes := range []bool{true, false} {
		u, api := v14632Storage(t, fmt.Sprint("list ", encodes), func(w http.ResponseWriter, r *http.Request) {
			name, extra := func(s string) string { return s }, "folder/plain + 100%25.txt"
			if encodes {
				if r.URL.Query().Get("encoding-type") != "url" {
					fmt.Fprint(w, "<ListBucketResult><Contents><Key>folder/odd\x01name.txt</Key></Contents></ListBucketResult>")
					return
				}
				name, extra = url.QueryEscape, "folder/odd\x01name + č.txt"
				fmt.Fprint(w, "<ListBucketResult><EncodingType>url</EncodingType>")
			} else {
				fmt.Fprint(w, "<ListBucketResult>")
			}
			fmt.Fprintf(w, `<Contents><Key>%s</Key></Contents><Contents><Key>%s</Key></Contents><CommonPrefixes><Prefix>%s</Prefix></CommonPrefixes></ListBucketResult>`,
				name("folder/"), name(extra), name("folder/a b/"))
		})
		var list s3List
		want := map[bool]string{true: "folder/odd\x01name + č.txt", false: "folder/plain + 100%25.txt"}[encodes]
		code := u.jsonDo("GET", api+"/objects?prefix=folder", nil, &list)
		if code != 200 || len(list.Objects) != 1 || list.Objects[0].Key != want || len(list.Prefixes) != 1 || list.Prefixes[0] != "folder/a b/" {
			t.Errorf("encodes %v: %d %+v", encodes, code, list)
		}
	}
}

// A storage answers a copy when it has written all of it, for a large object after minutes. It
// must not be asked again meanwhile.
func TestV14632SlowCopy(t *testing.T) {
	saved := s3AnswerWait
	s3AnswerWait = 100 * time.Millisecond
	defer func() { s3AnswerWait = saved }()
	var mu sync.Mutex
	copies, deleted := 0, 0
	u, api := v14632Storage(t, "slow", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && strings.HasSuffix(r.URL.Path, "to.mp4"):
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPut:
			mu.Lock()
			copies++
			mu.Unlock()
			time.Sleep(400 * time.Millisecond)
			io.WriteString(w, `<CopyObjectResult><ETag>"x"</ETag></CopyObjectResult>`)
		case r.Method == http.MethodDelete:
			mu.Lock()
			deleted++
			mu.Unlock()
		}
	})
	var out struct{ Error string }
	code := u.jsonDo("POST", api+"/move", map[string]string{"from": "from.mp4", "to": "to.mp4"}, &out)
	mu.Lock()
	defer mu.Unlock()
	if code != 200 || copies != 1 || deleted != 1 {
		t.Errorf("%d %s: %d copies, %d deleted", code, out.Error, copies, deleted)
	}
}

// v14632Frames reads RFC 5425 frames until limit bytes in one message, as syslog-ng does.
func v14632Frames(c net.Conn, limit int, got func(string)) (tooLong bool) {
	r := bufio.NewReader(c)
	for {
		head, err := r.ReadString(' ')
		if err != nil {
			return false
		}
		n, _ := strconv.Atoi(strings.TrimSpace(head))
		if n > limit {
			return true
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return false
		}
		got(string(b))
	}
}

// A syslog server that ends the connection at a message it does not take, with or without a reset,
// must not lose the entries after it.
func TestV14632SyslogEndsAtMessage(t *testing.T) {
	saved := siemSyslogWait
	siemSyslogWait = 300 * time.Millisecond
	defer func() { siemSyslogWait = saved }()
	ca, pair := v1458Cert(t)
	for _, how := range []string{"closes", "resets"} {
		t.Run(how, func(t *testing.T) {
			var mu sync.Mutex
			got := map[string]bool{}
			addr := v1458Syslog(t, &tls.Config{Certificates: []tls.Certificate{pair}}, func(c *tls.Conn) {
				tooLong := v14632Frames(c, 2000, func(m string) {
					var ev struct{ Target string }
					json.Unmarshal([]byte(m[strings.Index(m, "] {")+2:]), &ev)
					mu.Lock()
					got[ev.Target] = true
					mu.Unlock()
				})
				if tooLong && how == "resets" {
					c.NetConn().(*net.TCPConn).SetLinger(0)
					c.NetConn().Close()
				} else {
					c.Close()
				}
			})
			admin := newTestUser(t, newTestServer(t), "v14632-"+how, true)
			confirmStepUp(admin)
			sid := newSIEM(t, admin, map[string]interface{}{"name": "v14632 " + how, "kind": "syslog", "url": addr, "config": map[string]interface{}{"ca_pem": ca, "actions": []string{"auth."}}})
			for i := range 9 {
				note := "short"
				if i == 4 {
					note = strings.Repeat("long ", 500)
				}
				auditLogAs(nil, admin.userID, "v14632", "auth.login_failed", fmt.Sprintf("%s %d", how, i), map[string]interface{}{"note": note})
			}
			last := ""
			for range 3 * siemDocTries {
				siemFlush()
				if d, _ := loadSIEM(sid); d.LastError != "" {
					last = d.LastError
				} else if d.Sent >= 8 {
					break
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if len(got) != 8 || got[how+" 4"] {
				t.Errorf("%d of the 8 short entries arrived", len(got))
			}
			if how == "resets" && (!strings.Contains(last, "ends the connection at a message") || fileAudits(siemSkippedAction) == 0) {
				t.Errorf("nobody is told: %q", last)
			}
		})
	}
}

type v14632FullDisk struct{ *os.File }

func (f v14632FullDisk) Write(b []byte) (int, error) {
	n, _ := f.File.Write(b[:len(b)/2])
	return n, errors.New("no space left on device")
}

// Half a line must not stay in the file when the disk is full.
func TestV14632FileOnFullDisk(t *testing.T) {
	p := filepath.Join(t.TempDir(), "audit.jsonl")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := siemAppend(f, []byte("{\"n\":1}\n")); err != nil {
		t.Fatal(err)
	}
	if siemAppend(v14632FullDisk{f}, []byte("{\"n\":2}\n{\"n\":3}\n")) == nil {
		t.Error("the full disk was not noticed")
	}
	siemAppend(f, []byte("{\"n\":2}\n{\"n\":3}\n"))
	if b, _ := os.ReadFile(p); string(b) != "{\"n\":1}\n{\"n\":2}\n{\"n\":3}\n" {
		t.Errorf("%q", b)
	}
}

// Details that were too long for the audit log are cut between two characters, and a SIEM still
// gets an object in the field.
func TestV14632LongDetails(t *testing.T) {
	auditLogAs(nil, 0, "v14632", "admin.v14632", "", map[string]string{"a": "x" + strings.Repeat("č", 3000)})
	var r siemRow
	if err := db.QueryRowContext(context.Background(), `SELECT id, details FROM audit_log WHERE action='admin.v14632' ORDER BY id DESC LIMIT 1`).Scan(&r.ID, &r.Details); err != nil {
		t.Fatal(err)
	}
	if text, ok := utf8Text([]byte(r.Details)); !ok || len(text) < 3990 {
		t.Errorf("%d bytes, whole characters: %v", len(r.Details), ok)
	}
	b, _ := json.Marshal(siemEvent(r))
	var ev struct{ Details struct{ Text string } }
	if err := json.Unmarshal(b, &ev); err != nil || ev.Details.Text != r.Details {
		t.Errorf("%v %.200s", err, b)
	}
}

// A folder made in WRM can be deleted in WRM, but only when nothing is in it.
func TestV14632DeleteEmptyFolder(t *testing.T) {
	keys := map[string]bool{"empty/": true, "full/": true, "full/a.txt": true, "above/": true, "above/below/": true}
	u, api := v14632Storage(t, "folders", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			_, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
			delete(keys, key)
			w.WriteHeader(204)
			return
		}
		prefix := r.URL.Query().Get("prefix")
		fmt.Fprint(w, "<ListBucketResult>")
		for k := range keys {
			if rest, ok := strings.CutPrefix(k, prefix); ok && r.Method == http.MethodGet {
				if dir, _, below := strings.Cut(rest, "/"); below {
					fmt.Fprintf(w, "<CommonPrefixes><Prefix>%s</Prefix></CommonPrefixes>", prefix+dir+"/")
				} else {
					fmt.Fprintf(w, "<Contents><Key>%s</Key></Contents>", k)
				}
			}
		}
		fmt.Fprint(w, "</ListBucketResult>")
	})
	db.Exec(`UPDATE storages SET allow_delete=1 WHERE user_id=?`, u.userID)
	db.Exec(`UPDATE auth_sessions SET step_up_at=? WHERE user_id=?`, nowRFC(), u.userID)
	for _, c := range []struct {
		key  string
		code int
	}{{"full/", 409}, {"above/", 409}, {"empty/", 200}, {"/", 400}, {"a//", 400}, {"../", 400}} {
		req, _ := http.NewRequest("DELETE", u.srv.URL+api+"/object?key="+url.QueryEscape(c.key), nil)
		req.Header.Set("X-WRM-Confirm", "delete")
		req.Header.Set("X-WRM-Request", "1")
		req.Header.Set("Origin", u.srv.URL)
		req.AddCookie(u.cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != c.code {
			t.Errorf("delete %q: %d %s", c.key, resp.StatusCode, body)
		}
	}
	if len(keys) != 4 || keys["empty/"] {
		t.Errorf("left: %v", keys)
	}
}
