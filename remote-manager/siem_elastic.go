package main

// Documents that Elasticsearch / OpenSearch does not take (siem.go).
//
// The answer of _bulk says for every document whether it was stored. One that does not fit the
// mapping of the index is refused every time, and the export would stand still at it for ever,
// sending the entries around it again and again. So WRM remembers which entries of a batch are
// stored, sends only the others again, and leaves out one that was refused siemDocTries times,
// with an audit entry and an alert. That happens only to a document refused for its content (400)
// while the index takes others: a missing index, missing rights, a full disk or an overloaded
// server concern all documents and end one day, so those wait.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

const siemDocTries = 5

type siemDocAnswer struct {
	Status int
	Reason string
}

// siemRefused: the server took the request, but not these documents (their place in the request).
// siemSendSyslog uses it for a message at which the server ends the connection.
type siemRefused struct {
	docs  map[int]siemDocAnswer
	by    string // the text for the administrator, "" for Elasticsearch
	alive bool   // the server was just seen to work, so only the entry can be the reason
}

func (e *siemRefused) Error() string {
	msg := nonEmpty(e.by, "Elasticsearch refused some documents (check the index and its mapping)")
	for _, a := range e.docs {
		return msg + ": " + a.Reason
	}
	return msg
}

// siemElasticAnswer reads the answer to a _bulk request.
func siemElasticAnswer(body []byte) error {
	var res struct {
		Errors bool `json:"errors"`
		Items  []map[string]struct {
			Status int             `json:"status"`
			Error  json.RawMessage `json:"error"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		return fmt.Errorf("the answer is not one of Elasticsearch, so it is not known whether the documents were stored: %v", err)
	}
	if !res.Errors {
		return nil
	}
	refused := &siemRefused{docs: map[int]siemDocAnswer{}}
	for i, item := range res.Items {
		for _, a := range item { // one: "create"
			if a.Status >= 200 && a.Status < 300 {
				continue
			}
			var why struct{ Type, Reason string }
			if json.Unmarshal(a.Error, &why) != nil {
				why.Reason = string(a.Error)
			}
			refused.docs[i] = siemDocAnswer{a.Status, truncateStr(redactText(strings.TrimSpace(fmt.Sprintf("HTTP %d %s %s", a.Status, why.Type, why.Reason))), 200)}
		}
	}
	if len(refused.docs) == 0 {
		return errors.New("Elasticsearch refused some documents (check the index and its mapping)")
	}
	return refused
}

// siemParts is what is known about the entries after the cursor of one destination. It is only in
// memory: after a restart they are sent again and get a new count.
type siemParts struct {
	target string
	taken  map[int64]bool
	tries  map[int64]int
	why    map[int64]string
	works  bool // the index took an entry and has not refused all new ones since
	sent   int
}

var siemPartsByDest = struct {
	sync.Mutex
	m map[int]*siemParts
}{m: map[int]*siemParts{}}

// siemPartsOf returns the parts of a destination; another address or index starts anew.
func siemPartsOf(d *siemDest) *siemParts {
	target := d.Kind + "\x00" + d.URL + "\x00" + d.Config.Index
	siemPartsByDest.Lock()
	defer siemPartsByDest.Unlock()
	p := siemPartsByDest.m[d.ID]
	if p == nil || p.target != target {
		p = &siemParts{target: target, taken: map[int64]bool{}, tries: map[int64]int{}, why: map[int64]string{}}
		siemPartsByDest.m[d.ID] = p
	}
	return p
}

func siemForgetParts(destID int) {
	siemPartsByDest.Lock()
	delete(siemPartsByDest.m, destID)
	siemPartsByDest.Unlock()
}

// open returns the entries that are not stored yet.
func (p *siemParts) open(batch []siemRow) []siemRow {
	left := batch[:0:0]
	p.sent = 0
	for _, r := range batch {
		if p.taken[r.ID] {
			p.sent++
		} else {
			left = append(left, r)
		}
	}
	return left
}

// settle takes the answer for sent. Either the batch is done, without the entries it returns, or
// the error says what waits.
func (p *siemParts) settle(sent []siemRow, answer *siemRefused) ([]siemRow, error) {
	var waits, hopeless []siemRow
	// An index that takes nothing, not even entries it never saw before, is broken (closed, for
	// example). That says nothing about the entries.
	fresh := false
	for _, r := range sent {
		fresh = fresh || p.tries[r.ID] == 0
	}
	broken := fresh && len(answer.docs) >= len(sent) && !answer.alive
	p.works = (p.works || answer.alive) && !broken
	for i, r := range sent {
		a, bad := answer.docs[i]
		if !bad {
			p.taken[r.ID], p.works = true, true
			continue
		}
		p.why[r.ID] = a.Reason
		if a.Status == 400 && !broken {
			p.tries[r.ID]++
		}
		if p.tries[r.ID] >= siemDocTries {
			hopeless = append(hopeless, r)
		} else {
			waits = append(waits, r)
		}
	}
	if len(waits) == 0 && p.works {
		return hopeless, nil
	}
	first := append(waits, hopeless...)[0]
	if answer.by != "" {
		return nil, fmt.Errorf("%s; audit entry %d: %s", answer.by, first.ID, p.why[first.ID])
	}
	return nil, fmt.Errorf("Elasticsearch refused %d of %d documents (check the index and its mapping); audit entry %d: %s",
		len(waits)+len(hopeless), len(sent), first.ID, p.why[first.ID])
}

const siemSkippedAction, siemSkippedRule = "siem.entries_skipped", "siem_skipped"

// siemReportSkipped tells which entries are missing at a destination. The entries that say so are
// audit entries too: when the index refuses just them, only the program log says it, or every
// report would bring the next one.
func siemReportSkipped(d *siemDest, skipped []siemRow, p *siemParts) {
	var ids []string
	reason, own := "", true
	for _, r := range skipped {
		logLine("SIEM export %s: audit entry %d was refused %d times and is left out: %s", logSafe(d.Name), r.ID, siemDocTries, logSafe(p.why[r.ID]))
		own = own && (r.Action == siemSkippedAction || r.Action == "security.alert" && r.Target == siemSkippedRule)
		if reason == "" {
			reason = p.why[r.ID]
		}
		if len(ids) < 50 {
			ids = append(ids, strconv.FormatInt(r.ID, 10))
		}
	}
	if own { // also with nothing skipped
		return
	}
	auditLogAs(nil, 0, "system", siemSkippedAction, d.Name, map[string]interface{}{"siem_id": d.ID, "skipped": len(skipped), "entry_ids": strings.Join(ids, ", "), "reason": reason})
}
