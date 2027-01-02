package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
)

// ─── RECORDINGS WITH SEVERAL NODES ───────────────────────
//
// A recording lies on the disk of the node where the session ran (terminal_sessions.node), until a
// file storage takes it over. Without one, a node that is asked for a recording gets it from the
// node that has it.

const streamRecording = "recording" // recordingAsk → the file as it is on the disk

type recordingAsk struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256,omitempty"` // the checksum of its row; the node that has the file compares it
}

func init() {
	nodeStreams[streamRecording] = func(w http.ResponseWriter, _ *http.Request, in []byte) {
		var ask recordingAsk
		if err := json.Unmarshal(in, &ask); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		abs, here := localRecording(ask.Path)
		if !here {
			http.Error(w, "no such recording", http.StatusNotFound)
			return
		}
		f, _, err := openLocalRecording(abs, ask.Path, ask.SHA256)
		if d := (*fileDamagedError)(nil); errors.As(err, &d) {
			http.Error(w, d.reason, http.StatusUnprocessableEntity)
			return
		}
		if err != nil {
			http.Error(w, "the recording cannot be read", http.StatusInternalServerError)
			return
		}
		defer f.Close()
		if st, err := os.Stat(abs); err == nil {
			w.Header().Set("Content-Length", strconv.FormatInt(st.Size(), 10))
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		if _, err := io.Copy(w, f); err != nil {
			logLine("send a recording to another node: %v", err)
		}
	}
}

// openRecordingAtNode opens a recording that is on the disk of another node.
func openRecordingAtNode(ctx context.Context, rel, sha string) (io.ReadCloser, error) {
	c := cluster
	if c == nil {
		return nil, errRecordingMissing
	}
	node, err := recordingNode(rel)
	if err != nil {
		return nil, err
	}
	ask := []string{node}
	if node == "" { // from the time before there were nodes
		ask = ask[:0]
		for _, n := range c.others() {
			ask = append(ask, n.Name)
		}
	} else if node == c.name {
		return nil, errRecordingMissing
	} else if _, known := c.node(node); !known {
		return nil, errRecordingMissing
	} else if !c.usable(node) {
		return nil, &nodeAwayError{node}
	}
	for _, name := range ask {
		resp, err := c.nodeOpen(ctx, name, streamRecording, recordingAsk{rel, sha}, false)
		if no := (*nodeAnswer)(nil); errors.As(err, &no) && no.status == http.StatusNotFound {
			continue
		} else if no != nil && no.status == http.StatusUnprocessableEntity {
			return nil, &fileDamagedError{no.text}
		} else if err != nil {
			logLine("recording %s at node %s: %v", rel, name, err)
			return nil, &nodeAwayError{name}
		}
		return &nodeFile{resp.Body, name}, nil
	}
	return nil, errRecordingMissing
}

// recordingNode is the node where the session of a recording ran.
func recordingNode(rel string) (string, error) {
	var node string
	err := db.QueryRow(`SELECT s.node FROM session_recordings r JOIN terminal_sessions s ON s.id=r.session_id WHERE r.path=?`, rel).Scan(&node)
	return node, noRow(err)
}

// nodeAwayError: the file is at a node that cannot be reached now.
type nodeAwayError struct{ node string }

func (e *nodeAwayError) Error() string {
	return "it is on the disk of the WRM node " + e.node + ", which does not answer now"
}

// nodeFile is a file that comes from another node. A transfer that breaks off is an error of its
// own, so that a part is not taken for a recording that a crash cut off.
type nodeFile struct {
	io.ReadCloser
	node string
}

func (f *nodeFile) Read(p []byte) (int, error) {
	n, err := f.ReadCloser.Read(p)
	if err != nil && err != io.EOF { //nolint:errorlint // as io.Reader wants it
		err = &nodeAwayError{f.node}
	}
	return n, err
}
