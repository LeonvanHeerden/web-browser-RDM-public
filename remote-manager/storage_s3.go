package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5" // #nosec G501 -- the ETag of S3, not a security check
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── S3 CLIENT ────────────────────────────────────────────────────────────────────────────
//
// A small SigV4 client for the subset WRM needs: list, get (with Range), head, put, copy and
// delete. Deliberately no SDK: the server speaks the same protocol as every provider and the
// dependency list stays as short as the rest of the project. See docs/rfcs/0008-storages-s3.md.

// rctx is the context for work that is not tied to one HTTP request (preflight, status).
func rctx() context.Context { return context.Background() }

type s3Config struct {
	Endpoint      string
	Region        string
	Bucket        string
	Prefix        string
	AccessKey     string
	SecretKey     string
	CAFingerprint string // hex SHA-256 of the leaf certificate; "" verifies the chain normally
	SSE           string // "" | AES256 | aws:kms
	PathStyle     bool
	StorageID     int // for the activity log only (storage_activity.go); 0 = not saved yet
	OwnerID       int
}

// s3RequestURL is the shape every request URL must have: http(s), a host without user info,
// then the path and query. The endpoint itself was checked by guardEgressURL when saved.
var s3RequestURL = regexp.MustCompile(`^https?://[^\s/?#@]+([/?#][^\s]*)?$`)

type s3Client struct {
	cfg  s3Config
	base *url.URL
	http *http.Client
	slow *http.Client // for copies and files: the answer comes when the storage has written all of it
}

// How long a storage may take for the first byte of its answer (variables for the tests).
var (
	s3AnswerWait = 30 * time.Second
	s3CopyWait   = 15 * time.Minute
)

type s3Entry struct {
	Key          string `json:"key"`
	Size         int64  `json:"size"`
	ETag         string `json:"etag"`
	LastModified string `json:"last_modified"`
	StorageClass string `json:"storage_class,omitempty"`
}

type s3List struct {
	Prefixes  []string  `json:"prefixes"`
	Objects   []s3Entry `json:"objects"`
	Next      string    `json:"next,omitempty"`
	Truncated bool      `json:"truncated"`
}

type s3ObjectMeta struct {
	Size         int64
	ETag         string
	ContentType  string
	LastModified string
}

func newS3Client(cfg s3Config) (*s3Client, error) {
	u, err := url.Parse(strings.TrimRight(cfg.Endpoint, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("the endpoint address is not valid")
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	client := func(wait time.Duration) *http.Client {
		return &http.Client{
			Transport: s3TransportFor(u, cfg.CAFingerprint, wait),
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse // a redirect to another host would leak the signature
			},
		}
	}
	return &s3Client{cfg: cfg, base: u, http: client(s3AnswerWait), slow: client(s3CopyWait)}, nil
}

// s3Transports has one transport for each storage server, so that a client for one object uses
// the connection of the object before it: moving thousands of recordings would otherwise open,
// and hold for a while, one connection for each of them. A transport knows no keys; every request
// is signed on its own.
var s3Transports struct {
	sync.Mutex
	m    map[string]*http.Transport
	used map[string]uint64 // the tick of the last use of each transport, for the eviction
	tick uint64
}

const s3TransportsMax = 128

// s3TransportFor: the name holds everything a connection was checked with, so a changed
// fingerprint or egress policy never uses a connection that was opened before.
func s3TransportFor(u *url.URL, fingerprint string, wait time.Duration) *http.Transport {
	pin := strings.ToLower(fingerprint)
	name := strings.Join([]string{u.Scheme, strings.ToLower(u.Host), pin, getSetting("egress_policy"), getSetting("egress_allow_hosts"), wait.String()}, "\n")
	s3Transports.Lock()
	defer s3Transports.Unlock()
	s3Transports.tick++
	if tr := s3Transports.m[name]; tr != nil {
		s3Transports.used[name] = s3Transports.tick
		return tr
	}
	if s3Transports.m == nil {
		s3Transports.m = map[string]*http.Transport{}
		s3Transports.used = map[string]uint64{}
	}
	// The least recently used transport makes room. A client builds its two transports one after
	// the other, so the first one is never the victim of the second; a random victim could be.
	for len(s3Transports.m) >= s3TransportsMax {
		oldest := ""
		for k := range s3Transports.m {
			if oldest == "" || s3Transports.used[k] < s3Transports.used[oldest] {
				oldest = k
			}
		}
		s3Transports.m[oldest].CloseIdleConnections() // whoever has it goes on; its connections end when they are idle
		delete(s3Transports.m, oldest)
		delete(s3Transports.used, oldest)
	}
	tr := newS3Transport(pin)
	tr.ResponseHeaderTimeout = wait
	s3Transports.m[name] = tr
	s3Transports.used[name] = s3Transports.tick
	return tr
}

func newS3Transport(pin string) *http.Transport {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if pin != "" {
		// The certificate is pinned by its SHA-256 digest instead of a public CA, which is the
		// only way to use a self-signed MinIO without trusting every certificate on the host.
		// VerifyConnection also runs for a resumed session, so the pin cannot be bypassed by
		// session resumption; tickets are disabled as well.
		tlsCfg.InsecureSkipVerify = true // #nosec G402 -- replaced by the fingerprint check below
		tlsCfg.SessionTicketsDisabled = true
		tlsCfg.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return fmt.Errorf("the server presented no certificate")
			}
			sum := sha256.Sum256(state.PeerCertificates[0].Raw)
			if hex.EncodeToString(sum[:]) != pin {
				return fmt.Errorf("the certificate fingerprint does not match the pinned one")
			}
			return nil
		}
	}
	return &http.Transport{
		DialContext:         egressDialContext, // re-checks the resolved address on every connection
		TLSClientConfig:     tlsCfg,
		TLSHandshakeTimeout: 10 * time.Second,
		IdleConnTimeout:     15 * time.Second, // before the storage closes it (a request on a closed one fails)
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 8,
		DisableCompression:  true, // an object is passed on as it is stored, see getText
	}
}

// host is the Host header: the bucket is in front of the endpoint with virtual-host style.
func (c *s3Client) host() string {
	if c.cfg.PathStyle {
		return c.base.Host
	}
	return c.cfg.Bucket + "." + c.base.Host
}

// objectPath returns the decoded and the escaped path of an object (or of the bucket when key
// is empty). RawPath is set explicitly so the signed bytes are exactly the escaped ones, even
// for keys with spaces, '+' or other characters Go would encode differently.
func (c *s3Client) objectPath(key string) (string, string) {
	decoded := strings.TrimRight(c.base.Path, "/")
	escaped := decoded
	if c.cfg.PathStyle {
		decoded += "/" + c.cfg.Bucket
		escaped += "/" + c.cfg.Bucket
	}
	if key != "" {
		full := c.fullKey(key)
		decoded += "/" + full
		escaped += "/" + s3EscapePath(full)
	}
	if decoded == "" {
		decoded, escaped = "/", "/"
	}
	return decoded, escaped
}

// s3EscapePath encodes each path segment the way SigV4 expects, keeping the slashes.
func s3EscapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = s3Escape(part)
	}
	return strings.Join(parts, "/")
}

// s3Escape is RFC 3986 encoding with the AWS quirks (no '+' for spaces, '~' unescaped).
func s3Escape(s string) string { return awsURIEncode(s) }

func (c *s3Client) sign(req *http.Request, payload []byte, payloadHash string) {
	now := time.Now().UTC()
	amzDate, date := now.Format("20060102T150405Z"), now.Format("20060102")
	if payloadHash == "" {
		payloadHash = sha256Hex(string(payload))
	}
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	if c.cfg.SSE != "" && req.Method == http.MethodPut {
		req.Header.Set("x-amz-server-side-encryption", c.cfg.SSE)
	}

	canonical := req.Method + "\n" + req.URL.EscapedPath() + "\n" + canonicalQuery(req.URL.Query()) + "\n"
	// Every x-amz-* header is signed: S3 refuses unsigned ones, for example x-amz-copy-source
	// on a rename or x-amz-server-side-encryption on a write.
	headers := map[string]string{"host": c.host()}
	signed := []string{"host"}
	for name, vs := range req.Header {
		if ln := strings.ToLower(name); strings.HasPrefix(ln, "x-amz-") {
			headers[ln] = strings.TrimSpace(strings.Join(vs, ","))
			signed = append(signed, ln)
		}
	}
	sort.Strings(signed)
	for _, h := range signed {
		canonical += h + ":" + headers[h] + "\n"
	}
	canonical += "\n" + strings.Join(signed, ";") + "\n" + payloadHash

	scope := date + "/" + c.cfg.Region + "/s3/aws4_request"
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + sha256Hex(canonical)
	key := hmacSHA256([]byte("AWS4"+c.cfg.SecretKey), date)
	key = hmacSHA256(key, c.cfg.Region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(key, stringToSign))

	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+c.cfg.AccessKey+"/"+scope+
		", SignedHeaders="+strings.Join(signed, ";")+", Signature="+sig)
	req.Host = c.host()
}

func canonicalQuery(v url.Values) string {
	if len(v) == 0 {
		return ""
	}
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), v[k]...)
		sort.Strings(vals)
		for _, val := range vals {
			parts = append(parts, s3Escape(k)+"="+s3Escape(val))
		}
	}
	return strings.Join(parts, "&")
}

// s3Error is a provider error with the code kept for the caller.
type s3Error struct {
	Code    string
	Message string
	Status  int
}

func (e *s3Error) Error() string { return s3ErrorMessage(e) }

func s3ErrorMessage(e *s3Error) string {
	switch e.Code {
	case "NoSuchBucket":
		return "The bucket does not exist (check the name and the region)"
	case "AccessDenied":
		return "Access denied: the key may not allow this operation on the bucket"
	case "InvalidAccessKeyId":
		return "The access key is not valid for this endpoint"
	case "SignatureDoesNotMatch":
		return "The secret key or the region does not match the endpoint"
	case "NoSuchKey":
		return "The object does not exist any more"
	case "PreconditionFailed":
		return "The object changed in the meantime; reload it and try again"
	case "BucketRegionError", "AuthorizationHeaderMalformed":
		return "The endpoint is in another region; check the region field"
	}
	if e.Message != "" {
		return "The storage answered: " + e.Message
	}
	return "The storage answered with HTTP " + strconv.Itoa(e.Status)
}

// do signs and sends one request, with two retries for transient answers.
func (c *s3Client) do(ctx context.Context, method, key string, q url.Values, body []byte, hdr http.Header) (*http.Response, error) {
	if ctx == nil {
		ctx = rctx()
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
			}
		}
		u := *c.base
		u.Path, u.RawPath = c.objectPath(key)
		u.RawQuery = ""
		if q != nil {
			u.RawQuery = q.Encode()
		}
		var rdr io.Reader
		if body != nil {
			rdr = bytes.NewReader(body)
		}
		target := u.String()
		if !s3RequestURL.MatchString(target) {
			return nil, errors.New("the storage endpoint is not a valid http(s) address")
		}
		// #nosec G704 -- the endpoint is entered by an administrator and checked by guardEgressURL (metadata, link-local, egress policy)
		req, err := http.NewRequestWithContext(ctx, method, target, rdr)
		if err != nil {
			return nil, err
		}
		if body != nil {
			req.ContentLength = int64(len(body))
		}
		for k, vs := range hdr {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		c.sign(req, body, "")
		client := c.http
		if hdr.Get("x-amz-copy-source") != "" {
			client = c.slow
		}
		start := time.Now()
		// #nosec G704 -- same endpoint, already validated when the storage was saved
		resp, err := client.Do(req)
		op := storageOp{At: start.UTC().Format(time.RFC3339Nano), Op: s3OpName(method, key, q, hdr), Method: method,
			Key: storageOpKey(c.cfg, key), Ms: time.Since(start).Milliseconds(), Bytes: int64(len(body)), Source: storageSourceOf(ctx)}
		if attempt > 0 {
			op.Source += " (retry)"
		}
		if err != nil {
			op.Error = storageOpError(err)
		} else {
			op.Status = resp.StatusCode
			if resp.ContentLength > 0 && method == http.MethodGet {
				op.Bytes = resp.ContentLength
			}
		}
		recordStorageOp(c.cfg, op)
		if err != nil {
			lastErr = fmt.Errorf("cannot reach the storage: %w", err)
			if ctx.Err() != nil {
				return nil, lastErr
			}
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}
		e := readS3Error(resp)
		if resp.StatusCode >= 500 && resp.StatusCode != http.StatusNotImplemented {
			lastErr = e
			continue
		}
		return nil, e
	}
	return nil, lastErr
}

func readS3Error(resp *http.Response) *s3Error {
	e := &s3Error{Status: resp.StatusCode}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	resp.Body.Close()
	var parsed struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	if xml.Unmarshal(raw, &parsed) == nil && parsed.Code != "" {
		e.Code, e.Message = parsed.Code, parsed.Message
	} else {
		e.Message = strings.TrimSpace(string(raw))
	}
	if e.Code == "" {
		switch resp.StatusCode {
		case http.StatusForbidden:
			e.Code = "AccessDenied"
		case http.StatusNotFound:
			e.Code = "NoSuchKey"
		case http.StatusPreconditionFailed:
			e.Code = "PreconditionFailed"
		}
	}
	return e
}

// headBucket checks that the bucket exists and the key may read it.
func (c *s3Client) headBucket(ctx context.Context) error {
	resp, err := c.do(ctx, http.MethodHead, "", nil, nil, nil)
	if err != nil {
		if e, ok := err.(*s3Error); ok && e.Code == "NoSuchKey" {
			return &s3Error{Code: "NoSuchBucket", Status: e.Status}
		}
		return err
	}
	resp.Body.Close()
	return nil
}

// checkAccess proves that the bucket answers this key, optionally including a listing. A key
// for protected backups may only write, so it can neither HEAD nor list the bucket; being
// allowed to read the bucket's Object Lock configuration proves the same for it.
func (c *s3Client) checkAccess(ctx context.Context, list bool) (writeOnly bool, err error) {
	if err = c.headBucket(ctx); err == nil && list {
		_, err = c.list(ctx, "", "", 1)
	}
	var e *s3Error
	if err == nil || !errors.As(err, &e) || e.Code != "AccessDenied" {
		return false, err
	}
	_, lockErr := c.objectLock(ctx)
	if lockErr == nil {
		return true, nil
	}
	// A HEAD answer has no body. The second one may name the real reason, such as a wrong key.
	if errors.As(lockErr, &e) && e.Code != "AccessDenied" {
		return false, lockErr
	}
	return false, err
}

type listBucketResult struct {
	EncodingType          string `xml:"EncodingType"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
	Contents              []struct {
		Key          string `xml:"Key"`
		LastModified string `xml:"LastModified"`
		ETag         string `xml:"ETag"`
		Size         int64  `xml:"Size"`
		StorageClass string `xml:"StorageClass"`
	} `xml:"Contents"`
	CommonPrefixes []struct {
		Prefix string `xml:"Prefix"`
	} `xml:"CommonPrefixes"`
}

// humanSize formats a byte count for checks and storage views.
func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64) + " KB"
	}
	return strconv.FormatInt(n, 10) + " B"
}

// list returns one page of a prefix listing; relPrefix is relative to the storage prefix.
func (c *s3Client) list(ctx context.Context, relPrefix, cursor string, max int) (s3List, error) {
	// Without the encoding one key with a control character makes the whole answer unreadable XML.
	q := url.Values{"list-type": []string{"2"}, "delimiter": []string{"/"}, "encoding-type": []string{"url"}}
	if p := c.fullKey(relPrefix); p != "" {
		q.Set("prefix", p)
	}
	if cursor != "" {
		q.Set("continuation-token", cursor)
	}
	if max > 0 {
		q.Set("max-keys", strconv.Itoa(max))
	}
	resp, err := c.do(ctx, http.MethodGet, "", q, nil, nil)
	if err != nil {
		return s3List{}, err
	}
	defer resp.Body.Close()
	var parsed listBucketResult
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&parsed); err != nil {
		return s3List{}, fmt.Errorf("the listing could not be read: %w", err)
	}
	out := s3List{Next: parsed.NextContinuationToken, Truncated: parsed.IsTruncated, Prefixes: []string{}, Objects: []s3Entry{}}
	base := storageKeyPrefix(Storage{Prefix: c.cfg.Prefix})
	name := func(v string) string {
		if parsed.EncodingType == "url" { // not every storage does it
			if plain, err := url.QueryUnescape(v); err == nil {
				v = plain
			}
		}
		return strings.TrimPrefix(v, base)
	}
	for _, p := range parsed.CommonPrefixes {
		out.Prefixes = append(out.Prefixes, name(p.Prefix))
	}
	for _, o := range parsed.Contents {
		key := name(o.Key)
		if key == "" || key == relPrefix {
			continue // the marker of the listed folder, which is no file in it
		}
		out.Objects = append(out.Objects, s3Entry{
			Key: key, Size: o.Size, ETag: strings.Trim(o.ETag, `"`),
			LastModified: o.LastModified, StorageClass: o.StorageClass,
		})
	}
	return out, nil
}

// fullKey places a key inside the storage prefix; every request goes through it, so a storage
// configured as "team-a/" can never address anything else in the bucket.
func (c *s3Client) fullKey(key string) string {
	return storageKeyPrefix(Storage{Prefix: c.cfg.Prefix}) + key
}

// get streams an object; rangeHeader (e.g. "bytes=0-1023") makes it a partial read.
func (c *s3Client) get(ctx context.Context, key, rangeHeader string) (*http.Response, error) {
	h := http.Header{}
	if rangeHeader != "" {
		h.Set("Range", rangeHeader)
	}
	return c.do(ctx, http.MethodGet, key, nil, nil, h)
}

// getText is get for the editor: an object that was stored with Content-Encoding: gzip, as web
// servers want their files, comes unpacked.
func (c *s3Client) getText(ctx context.Context, key string) (*http.Response, error) {
	resp, err := c.get(ctx, key, "")
	if err != nil || !strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		return resp, err
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		resp.Body.Close()
		return nil, fmt.Errorf("the compressed object could not be read: %w", err)
	}
	resp.Body = struct {
		io.Reader
		io.Closer
	}{zr, resp.Body}
	return resp, nil
}

func (c *s3Client) head(ctx context.Context, key string) (s3ObjectMeta, error) {
	resp, err := c.do(ctx, http.MethodHead, key, nil, nil, nil)
	if err != nil {
		return s3ObjectMeta{}, err
	}
	resp.Body.Close()
	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	return s3ObjectMeta{
		Size: size, ETag: strings.Trim(resp.Header.Get("ETag"), `"`),
		ContentType: resp.Header.Get("Content-Type"), LastModified: resp.Header.Get("Last-Modified"),
	}, nil
}

// put stores one object. ifMatch makes it a conditional write ("" = unconditional).
func (c *s3Client) put(ctx context.Context, key string, body []byte, contentType, ifMatch string) (string, error) {
	h := http.Header{}
	if ifMatch != "" {
		h.Set("If-Match", `"`+strings.Trim(ifMatch, `"`)+`"`)
	}
	return c.putWith(ctx, key, body, contentType, h)
}

// putNew stores an object only when there is none with this key (nameTaken). A storage that does
// not know the condition answers with an error (conditionUnknown).
func (c *s3Client) putNew(ctx context.Context, key string, body []byte, contentType string) (string, error) {
	etag, err := c.putWith(ctx, key, body, contentType, http.Header{"If-None-Match": {"*"}})
	if nameTaken(err) {
		sum := md5.Sum(body) // #nosec G401 -- the ETag of a simple object, not a security check
		if want := hex.EncodeToString(sum[:]); c.holds(ctx, key, want, int64(len(body))) {
			return want, nil
		}
	}
	return etag, err
}

// holds reports whether the object is there with this content. do repeats a request whose answer
// was lost, and the repeated one then meets the object that the first one wrote.
func (c *s3Client) holds(ctx context.Context, key, etag string, size int64) bool {
	m, err := c.head(ctx, key)
	return err == nil && etag != "" && m.Size == size && strings.EqualFold(m.ETag, etag)
}

func (c *s3Client) putWith(ctx context.Context, key string, body []byte, contentType string, h http.Header) (string, error) {
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	resp, err := c.do(ctx, http.MethodPut, key, nil, body, h)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

// copy copies one object inside the same bucket; onlyNew: not over an existing one, as in putNew.
func (c *s3Client) copy(ctx context.Context, from, to string, onlyNew bool) error {
	err := c.copyOnce(ctx, from, to, onlyNew)
	if onlyNew && nameTaken(err) {
		if src, herr := c.head(ctx, from); herr == nil && c.holds(ctx, to, src.ETag, src.Size) {
			return nil
		}
	}
	return err
}

func (c *s3Client) copyOnce(ctx context.Context, from, to string, onlyNew bool) error {
	h := http.Header{}
	if onlyNew {
		h.Set("If-None-Match", "*")
	}
	h.Set("x-amz-copy-source", "/"+c.cfg.Bucket+"/"+s3EscapePath(c.fullKey(from)))
	resp, err := c.do(ctx, http.MethodPut, to, nil, nil, h)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// S3 reports a failed copy inside a 200 answer.
	var parsed struct {
		Code    string `xml:"Code"`
		Message string `xml:"Message"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if xml.Unmarshal(raw, &parsed) == nil && parsed.Code != "" {
		return &s3Error{Code: parsed.Code, Message: parsed.Message, Status: resp.StatusCode}
	}
	return nil
}

func (c *s3Client) delete(ctx context.Context, key string) error {
	resp, err := c.do(ctx, http.MethodDelete, key, nil, nil, nil)
	if err != nil {
		if e, ok := err.(*s3Error); ok && e.Code == "NoSuchKey" {
			return nil // already gone
		}
		return err
	}
	resp.Body.Close()
	return nil
}

// putFile streams one file as a single PutObject, so a large upload is never held in memory.
// open is called again for each retry. shaHex is the SHA-256 of the content (the signature
// covers it). It returns the answer's headers (x-amz-version-id).
func (c *s3Client) putFile(ctx context.Context, key string, open func() (io.ReadCloser, error), size int64, shaHex string, hdr http.Header) (http.Header, error) {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		h, retry, err := c.putFileOnce(ctx, key, open, size, shaHex, hdr)
		if err == nil {
			return h, nil
		}
		lastErr = err
		if !retry || ctx.Err() != nil {
			break
		}
	}
	return nil, lastErr
}

func (c *s3Client) putFileOnce(ctx context.Context, key string, open func() (io.ReadCloser, error), size int64, shaHex string, hdr http.Header) (http.Header, bool, error) {
	body, err := open()
	if err != nil {
		return nil, false, err
	}
	defer body.Close()
	u := *c.base
	u.Path, u.RawPath = c.objectPath(key)
	u.RawQuery = ""
	target := u.String()
	if !s3RequestURL.MatchString(target) {
		return nil, false, errors.New("the storage endpoint is not a valid http(s) address")
	}
	// #nosec G704 -- the endpoint is entered by an administrator and checked by guardEgressURL (metadata, link-local, egress policy)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, target, body)
	if err != nil {
		return nil, false, err
	}
	req.ContentLength = size
	for k, vs := range hdr {
		req.Header[http.CanonicalHeaderKey(k)] = append([]string(nil), vs...)
	}
	c.sign(req, nil, shaHex)
	start := time.Now()
	// #nosec G704 -- same endpoint, already validated when the storage was saved
	resp, err := c.slow.Do(req)
	op := storageOp{At: start.UTC().Format(time.RFC3339Nano), Op: "PutObject", Method: http.MethodPut,
		Key: storageOpKey(c.cfg, key), Ms: time.Since(start).Milliseconds(), Bytes: size, Source: storageSourceOf(ctx)}
	if err != nil {
		op.Error = storageOpError(err)
	} else {
		op.Status = resp.StatusCode
	}
	recordStorageOp(c.cfg, op)
	if err != nil {
		return nil, true, fmt.Errorf("cannot reach the storage: %w", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		resp.Body.Close()
		return resp.Header, false, nil
	}
	e := readS3Error(resp)
	return nil, resp.StatusCode >= 500 && resp.StatusCode != http.StatusNotImplemented, e
}

// deleteVersion deletes one object version, or without a version the object itself (on a
// versioned bucket that only adds a delete marker). Unlike delete, every refusal is an error.
func (c *s3Client) deleteVersion(ctx context.Context, key, version string) error {
	var q url.Values
	if version != "" {
		q = url.Values{"versionId": []string{version}}
	}
	resp, err := c.do(ctx, http.MethodDelete, key, q, nil, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// s3ObjectLock is a bucket's Object Lock configuration.
type s3ObjectLock struct {
	Enabled bool
	Mode    string // default retention, "" when the bucket has none
	Days    int
}

var errNoObjectLock = errors.New("the storage does not support Object Lock")

// objectLock reads the bucket's Object Lock configuration.
func (c *s3Client) objectLock(ctx context.Context) (s3ObjectLock, error) {
	resp, err := c.do(ctx, http.MethodGet, "", url.Values{"object-lock": []string{""}}, nil, nil)
	if err != nil {
		var e *s3Error
		if errors.As(err, &e) && e.Code == "ObjectLockConfigurationNotFoundError" {
			return s3ObjectLock{}, nil
		}
		if errors.As(err, &e) && (e.Code == "NotImplemented" || e.Status == http.StatusNotImplemented) {
			return s3ObjectLock{}, errNoObjectLock
		}
		return s3ObjectLock{}, err
	}
	defer resp.Body.Close()
	var parsed struct {
		XMLName xml.Name
		Enabled string `xml:"ObjectLockEnabled"`
		Mode    string `xml:"Rule>DefaultRetention>Mode"`
		Days    int    `xml:"Rule>DefaultRetention>Days"`
		Years   int    `xml:"Rule>DefaultRetention>Years"`
	}
	// Storages that do not know the query answer with something else, such as an object listing.
	if err := xml.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil || parsed.XMLName.Local != "ObjectLockConfiguration" {
		return s3ObjectLock{}, errNoObjectLock
	}
	return s3ObjectLock{Enabled: parsed.Enabled == "Enabled", Mode: parsed.Mode, Days: parsed.Days + 365*parsed.Years}, nil
}
