package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// ─── STORAGES: S3 ACTIVITY (v14.4.0) ──────────────────────────────────────────────────────
//
// Every HTTP request WRM sends to a bucket is recorded here, one entry per attempt (a retried
// request is two billable requests at a provider that bills them): the S3 operation, the key,
// the answer, the time it took, the bytes and what caused it (the user in the file window, the
// background check, a chain, an AI connection). The file window shows the list live, with the
// count per operation and what the provider bills for it (storage_pricing.go). Memory only: a
// restart starts the counts again, and nothing here holds a secret or object content. With several
// nodes each one records its own requests, and the view puts them together: backups are made by the
// leader, recordings are stored by the node that made them.

const storageActivityKept = 300

type storageOp struct {
	At     string `json:"at"`
	Op     string `json:"op"`
	Method string `json:"method"`
	Key    string `json:"key,omitempty"`
	Status int    `json:"status"`
	Ms     int64  `json:"ms"`
	Bytes  int64  `json:"bytes,omitempty"`
	Source string `json:"source"`
	Error  string `json:"error,omitempty"`
}

type storageOpCount struct {
	Total int `json:"total"`
	Today int `json:"today"`
}

type storageActivityLog struct {
	ops    []storageOp
	counts map[string]*storageOpCount
	day    string
	since  string
}

var storageActivity = struct {
	sync.Mutex
	m map[int]*storageActivityLog
}{m: map[int]*storageActivityLog{}}

type storageSourceKey struct{}

// withStorageSource names what caused the S3 requests made with this context.
func withStorageSource(ctx context.Context, source string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, storageSourceKey{}, source)
}

func storageSourceOf(ctx context.Context) string {
	if ctx != nil {
		if s, ok := ctx.Value(storageSourceKey{}).(string); ok && s != "" {
			return s
		}
	}
	return "user"
}

// s3OpName maps a request to the S3 API operation name a provider's price list uses.
func s3OpName(method, key string, q url.Values, hdr http.Header) string {
	switch method {
	case http.MethodHead:
		if key == "" {
			return "HeadBucket"
		}
		return "HeadObject"
	case http.MethodGet:
		if key == "" && q.Has("object-lock") {
			return "GetObjectLockConfiguration"
		}
		if key == "" && q.Get("list-type") == "2" {
			return "ListObjectsV2"
		}
		if key == "" {
			return "ListObjects"
		}
		return "GetObject"
	case http.MethodPut:
		if hdr.Get("x-amz-copy-source") != "" {
			return "CopyObject"
		}
		return "PutObject"
	case http.MethodDelete:
		return "DeleteObject"
	}
	return method
}

// recordStorageOp stores one request and tells the owner's open windows.
func recordStorageOp(cfg s3Config, op storageOp) {
	if cfg.StorageID <= 0 {
		return // a draft being tested is not a saved storage yet
	}
	now := time.Now()
	day := now.Format("2006-01-02")
	storageActivity.Lock()
	log := storageActivity.m[cfg.StorageID]
	if log == nil {
		log = &storageActivityLog{counts: map[string]*storageOpCount{}, day: day, since: now.UTC().Format(time.RFC3339)}
		storageActivity.m[cfg.StorageID] = log
	}
	if log.day != day {
		for _, c := range log.counts {
			c.Today = 0
		}
		log.day = day
	}
	c := log.counts[op.Op]
	if c == nil {
		c = &storageOpCount{}
		log.counts[op.Op] = c
	}
	c.Total++
	c.Today++
	log.ops = append(log.ops, op)
	if len(log.ops) > storageActivityKept {
		log.ops = append([]storageOp(nil), log.ops[len(log.ops)-storageActivityKept:]...)
	}
	storageActivity.Unlock()
	if cfg.OwnerID > 0 && hub != nil {
		b, _ := json.Marshal(map[string]interface{}{"type": "storage_op", "storage_id": cfg.StorageID, "op": op})
		hub.sendTo(cfg.OwnerID, b)
	}
}

const (
	viewStorageActivity   = "storage_activity" // []storageActivityHere of the storage IDs[0]: at most one
	orderStorageForgotten = "storage_forgotten"
)

func init() {
	nodeViews[viewStorageActivity] = func(o nodeOrder) interface{} { return storageActivityOf(o.IDs[0]) }
	nodeWork[orderStorageForgotten] = func(o nodeOrder) map[string]int {
		storageActivity.Lock()
		delete(storageActivity.m, o.IDs[0])
		storageActivity.Unlock()
		return nil
	}
}

// storageActivityHere are the requests of this process to one storage.
type storageActivityHere struct {
	Since  string                    `json:"since"`
	Ops    []storageOp               `json:"ops"`
	Counts map[string]storageOpCount `json:"counts"`
}

func storageActivityOf(id int) []storageActivityHere {
	storageActivity.Lock()
	defer storageActivity.Unlock()
	log := storageActivity.m[id]
	if log == nil {
		return []storageActivityHere{}
	}
	here := storageActivityHere{Since: log.since, Ops: append([]storageOp(nil), log.ops...), Counts: map[string]storageOpCount{}}
	today := time.Now().Format("2006-01-02")
	for k, v := range log.counts {
		c := *v
		if log.day != today {
			c.Today = 0
		}
		here.Counts[k] = c
	}
	return []storageActivityHere{here}
}

// storageActivityView is the answer of GET /api/storages/{id}/activity: the requests of all nodes.
func storageActivityView(s Storage) map[string]interface{} {
	ops := []storageOp{}
	counts := map[string]storageOpCount{}
	since := ""
	parts := fromEveryNode[storageActivityHere](nodeOrder{Do: viewStorageActivity, IDs: []int{s.ID}})
	for _, part := range parts {
		ops = append(ops, part.Ops...)
		for k, v := range part.Counts {
			c := counts[k]
			c.Total, c.Today = c.Total+v.Total, c.Today+v.Today
			counts[k] = c
		}
		if since == "" || part.Since < since {
			since = part.Since
		}
	}
	if len(parts) > 1 {
		at := func(i int) string { return strings.TrimSuffix(ops[i].At, "Z") } // the fraction has as many digits as it needs
		sort.SliceStable(ops, func(i, j int) bool { return at(i) < at(j) })
		ops = ops[max(len(ops)-storageActivityKept, 0):]
	}
	p := storageProviderFor(s)
	return map[string]interface{}{"storage_id": s.ID, "since": since, "ops": ops, "counts": counts,
		"provider": p.ID, "pricing": p, "estimate": storageCostEstimate(p, counts)}
}

func forgetStorageActivity(id int) {
	everyNode(nodeOrder{Do: orderStorageForgotten, IDs: []int{id}})
}

// storageOpKey strips the storage prefix, so the list shows the key as the file window does.
func storageOpKey(cfg s3Config, key string) string {
	base := storageKeyPrefix(Storage{Prefix: cfg.Prefix})
	return truncateStr(strings.TrimPrefix(key, base), 300)
}

func storageOpError(err error) string {
	if err == nil {
		return ""
	}
	return truncateStr(fmt.Sprint(err), 160)
}
