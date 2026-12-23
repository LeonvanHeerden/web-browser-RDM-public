package main

import (
	"encoding/json"
	"errors"
	"sort"
	"time"
)

// ─── THE FILE STORAGE WITH SEVERAL NODES (see cluster.go) ─
//
// Every node uploads the files on its own disk and keeps count of its own failures. What concerns
// the storage itself (deletions, objects without a file, the daily check, objects in another
// storage) is done by the leader.

// fileWork is how the uploads of one server go.
type fileWork struct {
	Failures   int    `json:"failures,omitempty"`
	FailSince  string `json:"fail_since,omitempty"`
	NextTry    string `json:"next_try,omitempty"`
	LastError  string `json:"last_error,omitempty"`
	LastOK     string `json:"last_ok,omitempty"`
	NotifiedAt string `json:"notified_at,omitempty"`
}

// mine is the part of this node; without nodes there is only one.
func (st *fileStorageState) mine() *fileWork {
	if !clusterOn() {
		return &st.fileWork
	}
	name := clusterNodeName()
	if st.Nodes[name] == nil {
		if st.Nodes == nil {
			st.Nodes = map[string]*fileWork{}
		}
		st.Nodes[name] = &fileWork{}
	}
	return st.Nodes[name]
}

// everyWork calls f for the part of every node.
func (st *fileStorageState) everyWork(f func(*fileWork)) {
	f(&st.fileWork)
	for _, w := range st.Nodes {
		f(w)
	}
}

// shown is the work an administrator should see: that of the running node which has been failing
// longest, or of the one that did something last. node is its name, "" without nodes.
func (st *fileStorageState) shown() (w fileWork, node string) {
	c := cluster
	if c == nil {
		return st.fileWork, ""
	}
	names := make([]string, 0, len(st.Nodes))
	for name := range st.Nodes {
		if c.usable(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		n := *st.Nodes[name]
		switch {
		case n.FailSince != "" && (w.FailSince == "" || n.FailSince < w.FailSince),
			n.FailSince == "" && w.FailSince == "" && n.LastOK > w.LastOK:
			w, node = n, name
		}
	}
	return w, node
}

// notifiedLately: were the administrators told about a failure during the last day?
func (st *fileStorageState) notifiedLately(now time.Time) bool {
	told := false
	st.everyWork(func(w *fileWork) {
		if t, ok := parseTS(w.NotifiedAt); ok && now.Sub(t) < 24*time.Hour {
			told = true
		}
	})
	return told
}

// Messages to the other nodes about their files.
const (
	msgFilesWake  = "files_wake"  // start the next pass now
	msgFilesRetry = "files_retry" // also give every file with a problem a new chance
)

func init() {
	nodeMessages[msgFilesWake] = func(nodeMessage) { fileStorageWake() }
	nodeMessages[msgFilesRetry] = func(nodeMessage) { clearFileProblems(); fileStorageWake() }
}

// wakeFileStorages starts the next pass on every node.
func wakeFileStorages() {
	fileStorageWake()
	tellNodes(msgFilesWake, 0, nil)
}

func retryFileStorages() {
	clearFileProblems()
	fileStorageWake()
	tellNodes(msgFilesRetry, 0, nil)
}

// ── a move ──

// fileMoveNode is the part of one node in a move to the storage.
type fileMoveNode struct {
	Done   bool `json:"done,omitempty"`
	Failed int  `json:"failed,omitempty"`
}

func (m *fileMoveRun) mine() *fileMoveNode {
	name := clusterNodeName()
	if m.Nodes[name] == nil {
		if m.Nodes == nil {
			m.Nodes = map[string]*fileMoveNode{}
		}
		m.Nodes[name] = &fileMoveNode{}
	}
	return m.Nodes[name]
}

// fail counts a file this server could not move.
func (m *fileMoveRun) fail(reason string) {
	m.LastError = reason
	if !clusterOn() {
		m.Failed++
		return
	}
	m.mine().Failed++
	m.sumFailed()
}

func (m *fileMoveRun) sumFailed() {
	m.Failed = 0
	for _, n := range m.Nodes {
		m.Failed += n.Failed
	}
}

// begin forgets what this process counted before it was started again.
func (m *fileMoveRun) begin() {
	if !clusterOn() {
		m.Failed, m.Missing = 0, 0
		return
	}
	*m.mine() = fileMoveNode{}
	m.sumFailed()
}

// moveDoneHere: this server has nothing left to move. It tells whether that ends the whole move:
// the leader ends it when every running node is done. What is left then is on nodes that do not
// run, or nowhere.
func moveDoneHere(target Storage) (end bool) {
	c := cluster
	if c == nil {
		return true
	}
	updateMove(func(m *fileMoveRun) { m.mine().Done = true })
	if !fileMoveLeads || !c.leads() { // it led while it looked for the files too
		return false
	}
	st, err := readFileState()
	if err != nil || st.Move == nil {
		return false
	}
	for _, n := range c.others() {
		if p := st.Move.Nodes[n.Name]; p == nil || !p.Done {
			return false
		}
	}
	left, err := filesNotIn(target.ID)
	if err != nil {
		logLine("file storage: %v", err)
		return false
	}
	updateMove(func(m *fileMoveRun) { m.Missing = max(left-m.Failed, 0) })
	return true
}

// filesNotIn counts the recordings, addons and drafts that are not in a storage.
func filesNotIn(storageID int) (n int, err error) {
	if err = db.QueryRow(`SELECT COUNT(*) FROM session_recordings r WHERE NOT EXISTS (SELECT 1 FROM file_objects o WHERE o.kind=? AND o.ref=r.path AND o.state=? AND o.storage_id=?)`,
		fileKindRecording, fileStored, storageID).Scan(&n); err != nil {
		return 0, err
	}
	addons, err := addonsToStore(storageID)
	return n + len(addons), err
}

var errMoveDownNodes = errors.New("files come back to the disk of one server. Stop the other WRM nodes first, or leave the files in the storage: every node can read them there")

// ── what the other nodes know ──

const callFiles = "files"

// nodeFiles is what a node says about the files on its disk.
type nodeFiles struct {
	Problems []fileProblem `json:"problems"`
	Waiting  int           `json:"waiting"`
	Bytes    int64         `json:"bytes"`
	Oldest   string        `json:"oldest"`
}

func init() {
	nodeCalls[callFiles] = func(*clusterState, string, []byte) (interface{}, error) {
		st, err := readFileState()
		if err != nil {
			return nil, err
		}
		return filesHere(st), nil
	}
}

func filesHere(st fileStorageState) nodeFiles {
	f := nodeFiles{Problems: listFileProblems()}
	f.Waiting, f.Bytes, f.Oldest = fileBacklog(st)
	for i := range f.Problems {
		f.Problems[i].Node = clusterNodeName()
	}
	return f
}

// filesEverywhere asks the other nodes as well.
func filesEverywhere(st fileStorageState) nodeFiles {
	out := filesHere(st)
	if c := cluster; c != nil {
		for _, raw := range c.callOthers(callFiles, struct{}{}, nodeCallTimeout) {
			var f nodeFiles
			if json.Unmarshal(raw, &f) != nil {
				continue
			}
			out.Problems = append(out.Problems, f.Problems...)
			out.Waiting += f.Waiting
			out.Bytes += f.Bytes
			if out.Oldest == "" || f.Oldest != "" && f.Oldest < out.Oldest {
				out.Oldest = f.Oldest
			}
		}
	}
	return out
}
