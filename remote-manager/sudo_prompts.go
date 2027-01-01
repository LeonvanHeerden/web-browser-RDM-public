// sudo_prompts.go — the "needs root" catalogue for the terminal (v14.65.0).
//
// The terminal never answers a password prompt. The stored sudo password is
// used only by WRM's own flows, which pass it to sudo -S on standard input
// (sudoWrapScript), so a program on the server can never cause it to be typed
// anywhere. The terminal only scans its output for errors that say a command
// needs root, and shows the user a hint once.

package main

import "bytes"

// sudoPromptRule is one catalogue entry. needle is text as bytes, prepared in
// init so the pump's scan allocates nothing per output chunk.
type sudoPromptRule struct {
	os     string // OS family the text belongs to ("" = any Unix family)
	text   string // the error text, for documentation
	needle []byte // text as bytes
}

// sudoPromptRules — the errors that say root is required on each OS family.
var sudoPromptRules = []sudoPromptRule{
	{os: "", text: "you cannot perform this operation unless you are root"},
	{os: "", text: "root access require"},
	{os: "", text: "need sudo"},
	{os: "", text: "must be root"},
	// sudo -n failing on Linux (a password is needed but none was given).
	{os: "linux", text: "sudo: a password is required"},
}

// init prepares the needles once.
func init() {
	for i := range sudoPromptRules {
		sudoPromptRules[i].needle = []byte(sudoPromptRules[i].text)
	}
}

// sudoScanCarry is how many output bytes the terminal pump keeps between
// reads, so a message split across two reads is still recognised. The longest
// catalogue text is 53 bytes; 64 leaves room for a split plus context.
const sudoScanCarry = 64

// sudoPromptScan reports whether output text contains a "needs root" error of
// the connection's OS family.
//
// The check is strict: an empty or "windows" OS family matches nothing, and a
// rule that names an OS family only matches that exact family.
func sudoPromptScan(osHint string, text []byte) bool {
	if osHint == "" || osHint == "windows" {
		return false
	}
	for i := range sudoPromptRules {
		r := &sudoPromptRules[i]
		if r.os != "" && r.os != osHint {
			continue // the text belongs to a different OS family than the connection declared
		}
		if bytes.Contains(text, r.needle) {
			return true
		}
	}
	return false
}
