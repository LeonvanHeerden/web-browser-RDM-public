package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ─── STORAGE OBJECT ROUTES ────────────────────────────────────────────────────────────────
//
// Reading is always allowed; saving needs allow_write, adding a new object needs allow_upload
// and deleting needs allow_delete with an explicit confirmation. Everything is relative to the
// storage prefix: a key can never address anything outside it.

func storageObjectBytes(s Storage) int64 { return int64(s.MaxObjectMB) << 20 }

// storageTextBody is the largest request that carries limit bytes of text: JSON writes each
// line break, quote and backslash as two characters.
func storageTextBody(limit int64) int64 { return 2*limit + 64<<10 }

func storageEditBytes() int64 {
	kb := settingInt("storage_edit_kb")
	if kb <= 0 {
		kb = storageDefaultEditKB
	}
	if kb > storageMaxEditKB {
		kb = storageMaxEditKB
	}
	return int64(kb) << 10
}

// storageQueryKey reads and validates the key parameter.
func storageQueryKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := r.URL.Query().Get("key")
	if err := validStorageKey(key); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return "", false
	}
	return key, true
}

// apiStorageObjects lists one page of a prefix.
func apiStorageObjects(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s, _, ok := requireStorage(w, r, "read")
	if !ok {
		return
	}
	rel := strings.TrimSpace(r.URL.Query().Get("prefix"))
	rel = strings.TrimPrefix(rel, "/")
	if rel != "" {
		if err := validStorageKey(strings.TrimSuffix(rel, "/")); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
		if !strings.HasSuffix(rel, "/") {
			rel += "/"
		}
	}
	c, err := s.clientFor()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	res, err := c.list(r.Context(), rel, r.URL.Query().Get("cursor"), 1000)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	jsonOK(w, map[string]interface{}{
		"prefix": rel, "prefixes": res.Prefixes, "objects": res.Objects,
		"next": res.Next, "truncated": res.Truncated,
		"capabilities": s.capabilities(), "max_object_mb": s.MaxObjectMB,
	})
}

// apiStorageObject serves, stores and deletes one object.
func apiStorageObject(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		storageServeObject(w, r)
	case http.MethodPut:
		storageStoreObject(w, r)
	case http.MethodDelete:
		storageDeleteObject(w, r)
	default:
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// storageInlineTypes are the types an object may be shown as in a tab of WRM's own origin.
// They hold no script. Everything else is downloaded: an HTML, SVG or other XML document would
// run script with the signed-in user's session, and the type is whatever the bucket says.
var storageInlineTypes = map[string]bool{
	"image/png": true, "image/apng": true, "image/jpeg": true, "image/jpg": true, "image/gif": true, "image/webp": true, "image/avif": true,
	"image/bmp": true, "image/tiff": true, "image/heic": true, "image/heif": true, "image/x-icon": true, "image/vnd.microsoft.icon": true,
	"application/pdf": true, "application/ogg": true, "text/plain": true, "text/vtt": true,
}

// reMediaType: one type only. Of a list ("video/a,text/html") a browser takes the last.
var reMediaType = regexp.MustCompile(`^(video|audio)/[a-z0-9.+-]+$`)

var reCharset = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// storageObjectHeaders sets the headers under which an object leaves the storage: its type,
// whether it may be shown, and a policy that lets a shown document run nothing.
func storageObjectHeaders(h http.Header, ct, key string, inline bool) {
	base := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	safe := storageInlineTypes[base] || reMediaType.MatchString(base)
	switch {
	case safe:
		// Only what is understood goes on: browsers read "image/png;x,text/html" as HTML.
		_, params, _ := mime.ParseMediaType(ct)
		ct = base
		if strings.HasPrefix(base, "text/") {
			charset := params["charset"]
			if !reCharset.MatchString(charset) {
				charset = "utf-8"
			}
			ct += "; charset=" + charset
		}
	case strings.HasSuffix(base, "html"), strings.HasSuffix(base, "xml"), strings.HasSuffix(base, "script"), strings.Contains(base, "javascript"):
		ct = "text/plain; charset=utf-8"
	}
	h.Set("Content-Type", ct)
	h.Set("X-Content-Type-Options", "nosniff")
	disposition := "attachment"
	if safe && inline {
		disposition = "inline"
	}
	h.Set("Content-Disposition", contentDisposition(disposition, key))
	if base == "application/pdf" {
		h.Set("Content-Security-Policy", previewPDFCSP) // the PDF viewer of the browser does not start in a sandbox
	} else {
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
	}
}

func storageContentType(ct, key string) string {
	if ct == "" || strings.EqualFold(ct, "binary/octet-stream") || strings.EqualFold(ct, "application/octet-stream") {
		if byExt := mime.TypeByExtension(path.Ext(key)); byExt != "" {
			return byExt
		}
	}
	return ct
}

func storageServeObject(w http.ResponseWriter, r *http.Request) {
	s, _, ok := requireStorage(w, r, "read")
	if !ok {
		return
	}
	key, ok := storageQueryKey(w, r)
	if !ok {
		return
	}
	c, err := s.clientFor()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	resp, err := c.get(r.Context(), key, r.Header.Get("Range"))
	if err != nil {
		status := http.StatusBadGateway
		var e *s3Error
		if errors.As(err, &e) && e.Status == http.StatusRequestedRangeNotSatisfiable {
			status = e.Status
		}
		jsonError(w, err.Error(), status)
		return
	}
	defer resp.Body.Close()
	h := w.Header()
	storageObjectHeaders(h, storageContentType(resp.Header.Get("Content-Type"), key), key, r.URL.Query().Get("inline") == "1")
	for _, name := range []string{"Content-Range", "Accept-Ranges", "ETag", "Last-Modified"} {
		if v := resp.Header.Get(name); v != "" {
			h.Set(name, v)
		}
	}
	if h.Get("Accept-Ranges") == "" {
		h.Set("Accept-Ranges", "bytes")
	}
	switch enc := strings.ToLower(resp.Header.Get("Content-Encoding")); enc {
	case "gzip", "br", "zstd", "deflate": // some storages also name the encoding of the upload (aws-chunked)
		h.Set("Content-Encoding", enc)
	}
	if resp.ContentLength >= 0 {
		// Without it an answer that the storage broke off would look like the whole file.
		h.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	if resp.StatusCode == http.StatusPartialContent {
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	io.Copy(w, resp.Body)
}

func storageStoreObject(w http.ResponseWriter, r *http.Request) {
	s, userID, ok := requireStorage(w, r, "read")
	if !ok {
		return
	}
	key, ok := storageQueryKey(w, r)
	if !ok {
		return
	}
	c, err := s.clientFor()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	// The HEAD decides between the upload and write permissions and tells the audit log whether
	// the object was created or replaced (one Tier-2 request on AWS).
	look, err := storageLook(r.Context(), c, key)
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	denied := func(capability string) {
		auditLog(r, userID, "storage.denied", s.Name, map[string]interface{}{"capability": capability, "key": key})
		jsonError(w, capabilityMessage(capability), http.StatusForbidden)
	}
	capability := "upload"
	if look == objectThere {
		capability = "write"
	}
	if !s.capabilities()[capability] {
		denied(capability)
		return
	}
	limit := storageObjectBytes(s)
	if limit <= 0 {
		limit = int64(storageDefaultMaxObjectMB) << 20
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		jsonError(w, fmt.Sprintf("the file is larger than %d MB", limit>>20), http.StatusRequestEntityTooLarge)
		return
	}
	if int64(len(body)) > limit {
		jsonError(w, fmt.Sprintf("the file is larger than %d MB", limit>>20), http.StatusRequestEntityTooLarge)
		return
	}
	ct := storageContentType(r.Header.Get("Content-Type"), key)
	if ct == "" {
		ct = "application/octet-stream"
	}
	exists, ifMatch := look == objectThere, r.Header.Get("If-Match")
	var etag string
	if exists || ifMatch != "" {
		etag, err = c.put(r.Context(), key, body, ct, ifMatch)
	} else {
		etag, err = c.putNew(r.Context(), key, body, ct)
		if look == objectUnknown && (nameTaken(err) || conditionUnknown(err)) {
			// It is there after all, or nobody can tell: this is a change of an existing object.
			if !s.AllowWrite {
				denied("write")
				return
			}
			exists = nameTaken(err)
			etag, err = c.put(r.Context(), key, body, ct, "")
		} else if conditionUnknown(err) {
			etag, err = c.put(r.Context(), key, body, ct, "")
		}
	}
	if err != nil {
		jsonError(w, err.Error(), s3ErrorStatus(err))
		return
	}
	s.auditFile(r, userID, "storage.file_written", key, int64(len(body)), map[string]interface{}{"created": !exists})
	jsonOK(w, map[string]interface{}{"key": key, "etag": etag, "size": len(body)})
}

// What a storage says about a key.
const (
	objectMissing = iota
	objectThere
	objectUnknown // the key of the storage may not list the bucket: 403 also for a missing object
)

// storageLook asks whether an object is there. An error that says neither (throttling, a
// timeout) stops the request: taken for "missing", it would let WRM replace an object that this
// storage or this user does not want replaced.
func storageLook(ctx context.Context, c *s3Client, key string) (int, error) {
	_, err := c.head(ctx, key)
	var e *s3Error
	switch {
	case err == nil:
		return objectThere, nil
	case errors.As(err, &e) && e.Status == http.StatusNotFound:
		return objectMissing, nil
	case errors.As(err, &e) && e.Status == http.StatusForbidden:
		return objectUnknown, nil
	}
	return objectUnknown, fmt.Errorf("nothing was changed, because the storage did not say whether the object is there: %w", err)
}

func storageDeleteObject(w http.ResponseWriter, r *http.Request) {
	s, userID, ok := requireStorage(w, r, "delete")
	if !ok {
		return
	}
	if r.Header.Get("X-WRM-Confirm") != "delete" {
		jsonError(w, "Deleting needs an explicit confirmation", http.StatusBadRequest)
		return
	}
	if !requireStepUp(w, r, "storage.delete") {
		return
	}
	key := r.URL.Query().Get("key")
	dir, isDir := strings.CutSuffix(key, "/")
	if err := validStorageKey(dir); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	c, err := s.clientFor()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if isDir { // only the marker of an empty folder, see apiStorageDir
		in, err := c.list(r.Context(), key, "", 2)
		if err != nil {
			jsonError(w, err.Error(), http.StatusBadGateway)
			return
		}
		if len(in.Objects)+len(in.Prefixes) > 0 || in.Truncated {
			jsonError(w, "The folder is not empty. Delete what is in it first.", http.StatusConflict)
			return
		}
	}
	var size int64
	if meta, err := c.head(r.Context(), key); err == nil {
		size = meta.Size
	}
	if err := c.delete(r.Context(), key); err != nil {
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	s.auditFile(r, userID, "storage.file_deleted", key, size, nil)
	jsonOK(w, map[string]bool{"ok": true})
}

// apiStorageDir creates an empty "folder" (a zero-byte marker object).
func apiStorageDir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s, userID, ok := requireStorage(w, r, "write")
	if !ok {
		return
	}
	dir := strings.Trim(strings.TrimSpace(r.URL.Query().Get("prefix")), "/")
	if dir == "" {
		jsonError(w, "give the folder a name", http.StatusBadRequest)
		return
	}
	if err := validStorageKey(dir); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	c, err := s.clientFor()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	if _, err := c.put(r.Context(), dir+"/", nil, "application/x-directory", ""); err != nil {
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	s.auditFile(r, userID, "storage.folder_created", dir+"/", 0, nil)
	jsonOK(w, map[string]string{"prefix": dir + "/"})
}

// apiStorageMove renames (copies and deletes) one object.
func apiStorageMove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s, userID, ok := requireStorage(w, r, "write")
	if !ok {
		return
	}
	var in struct {
		From      string `json:"from"`
		To        string `json:"to"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		jsonError(w, "Invalid request", http.StatusBadRequest)
		return
	}
	for _, k := range []string{in.From, in.To} {
		if err := validStorageKey(k); err != nil {
			jsonError(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	if in.From == in.To {
		jsonOK(w, map[string]string{"key": in.To})
		return
	}
	c, err := s.clientFor()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch look, err := storageLook(r.Context(), c, in.From); {
	case err != nil:
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	case look != objectThere:
		jsonError(w, "The source object does not exist", http.StatusNotFound)
		return
	}
	const taken = "An object with that name already exists"
	if !in.Overwrite { // otherwise the copy replaces the target anyway
		look, err := storageLook(r.Context(), c, in.To)
		if err != nil {
			jsonError(w, err.Error(), http.StatusBadGateway)
			return
		}
		if look == objectThere {
			jsonError(w, taken, http.StatusConflict)
			return
		}
	}
	err = c.copy(r.Context(), in.From, in.To, !in.Overwrite)
	if !in.Overwrite && conditionUnknown(err) {
		err = c.copy(r.Context(), in.From, in.To, false)
	}
	if !in.Overwrite && nameTaken(err) {
		jsonError(w, taken, http.StatusConflict)
		return
	}
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadGateway)
		return
	}
	if err := c.delete(r.Context(), in.From); err != nil {
		jsonError(w, "Copied, but the old object could not be removed: "+err.Error(), http.StatusBadGateway)
		return
	}
	s.auditFile(r, userID, "storage.file_moved", in.From, 0, map[string]interface{}{"to": in.To})
	jsonOK(w, map[string]string{"key": in.To})
}

// apiStorageText reads and writes a small text object for the editor, preserving the BOM and
// the line endings so a save does not rewrite the whole file.
func apiStorageText(w http.ResponseWriter, r *http.Request) {
	s, userID, ok := requireStorage(w, r, "read")
	if !ok {
		return
	}
	key, ok := storageQueryKey(w, r)
	if !ok {
		return
	}
	c, err := s.clientFor()
	if err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	limit := storageEditBytes()
	switch r.Method {
	case http.MethodGet:
		resp, err := c.getText(r.Context(), key)
		if err != nil {
			jsonError(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err != nil {
			jsonError(w, "The object could not be read", http.StatusBadGateway)
			return
		}
		if int64(len(raw)) > limit {
			jsonError(w, fmt.Sprintf("This file is larger than %d KB; open it as a download instead", limit>>10), http.StatusRequestEntityTooLarge)
			return
		}
		bom := len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF
		if bom {
			raw = raw[3:]
		}
		text, okText := utf8Text(raw)
		if !okText {
			jsonOK(w, map[string]interface{}{
				"key": key, "binary": true, "size": len(raw), "etag": strings.Trim(resp.Header.Get("ETag"), `"`),
			})
			return
		}
		crlf := strings.Contains(text, "\r\n")
		text = strings.ReplaceAll(text, "\r\n", "\n")
		jsonOK(w, map[string]interface{}{
			"key": key, "content": text, "etag": strings.Trim(resp.Header.Get("ETag"), `"`),
			"size": len(raw), "bom": bom, "crlf": crlf, "binary": false,
		})
	case http.MethodPut:
		if !s.AllowWrite {
			auditLog(r, userID, "storage.denied", s.Name, map[string]interface{}{"capability": "write", "key": key})
			jsonError(w, capabilityMessage("write"), http.StatusForbidden)
			return
		}
		var in struct {
			Content string `json:"content"`
			ETag    string `json:"etag"`
			BOM     bool   `json:"bom"`
			CRLF    bool   `json:"crlf"`
		}
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, storageTextBody(limit))).Decode(&in)
		var tooBig *http.MaxBytesError
		if err != nil && !errors.As(err, &tooBig) {
			jsonError(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if tooBig != nil || int64(len(in.Content)) > limit {
			jsonError(w, fmt.Sprintf("The text is larger than %d KB", limit>>10), http.StatusRequestEntityTooLarge)
			return
		}
		text := strings.ReplaceAll(in.Content, "\r\n", "\n")
		if in.CRLF {
			text = strings.ReplaceAll(text, "\n", "\r\n")
		}
		data := []byte(text)
		if in.BOM {
			data = append([]byte{0xEF, 0xBB, 0xBF}, data...)
		}
		if err := storageNewObjectAllowed(r.Context(), c, s, key, in.ETag); err != nil {
			auditLog(r, userID, "storage.denied", s.Name, map[string]interface{}{"capability": "upload", "key": key})
			jsonError(w, err.Error(), http.StatusForbidden)
			return
		}
		etag, err := c.put(r.Context(), key, data, storageContentType("", key), in.ETag)
		if err != nil {
			jsonError(w, err.Error(), s3ErrorStatus(err))
			return
		}
		s.auditFile(r, userID, "storage.file_written", key, int64(len(data)), map[string]interface{}{"edited": true})
		jsonOK(w, map[string]interface{}{"key": key, "etag": etag, "size": len(data)})
	default:
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// utf8Text reports whether the bytes are valid UTF-8 and contain no NUL, so the editor can show
// them instead of a binary placeholder.
func utf8Text(b []byte) (string, bool) {
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", false
	}
	return string(b), true
}

// storageNewObjectAllowed refuses a save that would create a new object when the storage does
// not allow uploads. A conditional save (etag given) can only replace an existing object.
func storageNewObjectAllowed(ctx context.Context, c *s3Client, s Storage, key, etag string) error {
	if etag != "" || s.AllowUpload {
		return nil
	}
	look, err := storageLook(ctx, c, key)
	if err == nil && look != objectThere {
		err = errors.New(capabilityMessage("upload"))
	}
	return err
}

// contentDisposition quotes the object's file name, so a key with quotes or semicolons cannot
// add parameters to the header; non-ASCII names use the RFC 2231 form.
func contentDisposition(kind, key string) string {
	if v := mime.FormatMediaType(kind, map[string]string{"filename": path.Base(key)}); v != "" {
		return v
	}
	return kind
}

// auditFile logs one object operation with the storage as the target and the key in the
// details, so the audit log stays readable and never holds the secret.
func (s Storage) auditFile(r *http.Request, userID int, action, key string, size int64, extra map[string]interface{}) {
	d := map[string]interface{}{"key": key, "size": size}
	for k, v := range extra {
		d[k] = v
	}
	auditLog(r, userID, action, s.Name, d)
}
