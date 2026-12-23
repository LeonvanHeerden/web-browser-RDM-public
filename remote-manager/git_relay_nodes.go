package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

// ─── CLIENT GITLAB ACCESS WITH SEVERAL NODES ─────────────
//
// The client of a shared Git source talks to the home of the member who started it. Another member
// who needs something that is not in the snapshot can have another home; that node asks the one
// with the job.

const (
	viewRelays     = "git_relays" // []relayThere: the clients that are connected
	streamGitRelay = "git_relay"  // relayAsk → gitRelayResponse
)

type relayThere struct {
	Source     int   `json:"source"`
	Generation int64 `json:"generation"`
}

type relayAsk struct {
	relayThere
	User int    `json:"user"` // who needs it
	URL  string `json:"url"`
}

func init() {
	nodeViews[viewRelays] = func(nodeOrder) interface{} {
		out := []relayThere{}
		gitRelayJobs.Lock()
		defer gitRelayJobs.Unlock()
		for _, j := range gitRelayJobs.m {
			if j.live() {
				out = append(out, relayThere{j.Source.ID, j.Generation})
			}
		}
		return out
	}
	nodeStreams[streamGitRelay] = answerGitRelay
}

// relayConnected tells whether a client for this snapshot of the source is connected somewhere.
func relayConnected(source int, generation int64) bool {
	if liveGitRelay(source, generation) != nil {
		return true
	}
	if clusterOn() {
		for _, x := range fromEveryNode[relayThere](nodeOrder{Do: viewRelays}) {
			if x == (relayThere{source, generation}) {
				return true
			}
		}
	}
	return false
}

// askOtherRelays sends a request of t through a client that is connected to another node; nil when
// there is none.
func (t *gitRelayTransport) askOtherRelays(req *http.Request, generation int64) (*http.Response, error) {
	c := cluster
	if c == nil {
		return nil, nil
	}
	ask := relayAsk{relayThere{t.Source, generation}, t.UserID, req.URL.String()}
	for _, n := range c.others() {
		resp, err := c.nodeOpen(req.Context(), n.Name, streamGitRelay, ask, false)
		if no := (*nodeAnswer)(nil); errors.As(err, &no) && no.status != http.StatusNotFound {
			return nil, err
		} else if err != nil { // no client there, or no node
			continue
		}
		var res gitRelayResponse
		err = json.NewDecoder(io.LimitReader(resp.Body, 2*relayMaxBody)).Decode(&res)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		return relayHTTPResponse(req, res), nil
	}
	return nil, nil
}

func answerGitRelay(w http.ResponseWriter, r *http.Request, in []byte) {
	var ask relayAsk
	if err := json.Unmarshal(in, &ask); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	j := liveGitRelay(ask.Source, ask.Generation)
	if j == nil {
		http.Error(w, "no client is connected here", http.StatusNotFound)
		return
	}
	res, err := func() (out gitRelayResponse, err error) {
		api, err := gitAPIBase("gitlab", j.Source.URL)
		if err != nil {
			return out, err
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, ask.URL, nil)
		if err != nil {
			return out, err
		}
		resp, err := (&gitRelayTransport{Source: ask.Source, UserID: ask.User, Generation: ask.Generation, API: api, Job: j}).RoundTrip(req)
		if err != nil {
			return out, err
		}
		out = gitRelayResponse{Status: resp.StatusCode, Type: resp.Header.Get("Content-Type"), Next: resp.Header.Get("X-Next-Page")}
		out.Body, err = io.ReadAll(resp.Body)
		return out, err
	}()
	if err != nil {
		http.Error(w, truncateStr(err.Error(), 500), http.StatusBadGateway)
		return
	}
	jsonOK(w, res)
}

// live: the snapshot of the job is published and its client asks for work. gitRelayJobs is locked.
func (j *gitRelayJob) live() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.State == "cached" && j.ctx.Err() == nil && time.Since(j.LastSeen) < 5*time.Second
}
