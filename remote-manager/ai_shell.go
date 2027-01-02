package main

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ─── AI: SHELL COMMAND PARSING ───────────────────────
//
// The permission engine never trusts a command it cannot read. shParse splits a POSIX
// shell command line into simple commands (segments) joined by | && || ; & and newlines,
// removes quotes, collects redirections, and flags everything that makes the command
// opaque: command or process substitution, here-documents, subshells and groups,
// background jobs. The classifier treats an opaque command as "not read-only".

type shRedir struct {
	Op     string // "<" ">" ">>" ">|" ">&" "&>" "&>>" "<>" with an optional fd prefix ("2>")
	Target string
}

// writes reports whether the redirection writes to its target.
func (r shRedir) writes() bool {
	op := strings.TrimLeft(r.Op, "0123456789")
	if op == ">&" {
		// 2>&1 duplicates a descriptor; >&file writes a file
		return !isAllDigits(r.Target) && r.Target != "-"
	}
	return op != "<"
}

type shSegment struct {
	Words  []string
	Raw    []string // the words as written, with their quotes (same length as Words)
	Wild   []bool   // the word starts with an unquoted wildcard: it may expand to an option
	Redirs []shRedir
	Op     string // operator after this segment: "|" "&&" "||" ";" "&" or ""
	// Subshells: how many parentheses are open where the segment begins and where it ends, and
	// the fewest since the segment before it.
	depth, end, low int
}

type shParsed struct {
	Segs       []shSegment
	Subst      bool // $( … ), `…`, <( … ), >( … ), $(( … ))
	Heredoc    bool
	Group      bool // ( … ) or { … }
	Background bool
	Vars       bool // $NAME / ${NAME} expansions
	Glob       bool // unquoted * ? [
	Brace      bool // unquoted brace expansion: a{b,c} or {1..9}
	Err        string
	Odd        string  // shells read this line in different ways: only a session that allows every command runs it without a question
	fixes      []shFix // how to write the operators only bash has in plain sh
}

// opaque reports whether the command hides what it runs.
func (p shParsed) opaque() bool {
	return p.Subst || p.Heredoc || p.Group || p.Background || p.Brace || p.Err != ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// shFix replaces del characters at a place of the line.
type shFix struct {
	at, del int
	ins     string
}

// shPlain writes a line the way every /bin/sh reads it: &> and |& exist only in bash, and in
// another shell "a &>/dev/null" starts a in the background.
func shPlain(cmd string) string {
	p := shParse(cmd)
	if p.Err != "" || len(p.fixes) == 0 {
		return cmd
	}
	rs := []rune(cmd)
	var b strings.Builder
	done := 0
	for _, f := range p.fixes {
		b.WriteString(string(rs[done:f.at]))
		b.WriteString(f.ins)
		done = f.at + f.del
	}
	b.WriteString(string(rs[done:]))
	return b.String()
}

// shCommand returns the line for an SSH server that runs script in /bin/sh, the shell WRM
// checked it for, whatever the login shell of the account is. fish, csh, zsh and cmd.exe quote
// in other ways: what is text for sh can be a command for them. So only letters, digits and
// a few signs are sent as they are, the rest as octal numbers, which no shell touches.
func shCommand(script string) string {
	var b strings.Builder
	b.WriteString(`exec /bin/sh -c 'eval "$(printf %b "$1")"' sh '`)
	for i := 0; i < len(script); i++ {
		c := script[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(" ./_-:=,@+", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, `\0%03o`, c)
		}
	}
	b.WriteByte('\'')
	return b.String()
}

var reShArray = regexp.MustCompile(`^"?\$\{\w+\[|^\w+\[[^\]]*\]\+?=`)

// shQuoteInBracket finds a quoted character in an unquoted bracket: shado[w"]"] is shadow or
// shado], and without its quotes the word reads differently.
func shQuoteInBracket(raw []rune) bool {
	quote, open := rune(0), false
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '\\' && quote == '"' {
				i++
			}
		case c == '\\' || c == '\'' || c == '"':
			if open {
				return true
			}
			if c == '\\' {
				i++
			} else {
				quote = c
			}
		case c == '[':
			open = true
		case c == ']':
			open = false
		}
	}
	return false
}

const shErrJoined = "a backslash at the end of a line joins two halves of a word: write it on one line"

// shJoinsWord reports whether the line continuation at i (a backslash and a newline) has a word
// on both sides. The shell takes it out before it reads anything else, so "$\" and "(id)" on the
// next line are $(id). Between words, where people break long lines, it does no harm.
func shJoinsWord(rs []rune, i int) bool {
	from, to := i, i+2
	for from >= 2 && rs[from-1] == '\n' && rs[from-2] == '\\' {
		from -= 2
	}
	for to+1 < len(rs) && rs[to] == '\\' && rs[to+1] == '\n' {
		to += 2
	}
	if from == 0 || to >= len(rs) || strings.ContainsRune(" \t\n", rs[from-1]) || strings.ContainsRune(" \t\n", rs[to]) {
		return false
	}
	// "a &&\" and "b" on the next line; but "&\" and "&" are one operator
	return !strings.ContainsRune("&|;", rs[from-1]) || strings.ContainsRune("&|;<>()", rs[to])
}

// shHidden returns a control character that a command must not have: the shell drops a NUL, so
// "shado\x00w" is shadow, and a person who approves the command does not see it either.
func shHidden(cmd string) bool {
	return strings.ContainsFunc(cmd, func(r rune) bool { return r < ' ' && !strings.ContainsRune("\t\n\r", r) || r == 0x7f })
}

func shParse(cmd string) shParsed {
	var p shParsed
	var seg shSegment
	var word strings.Builder
	inWord, quotedWord, wild := false, false, false
	pendingRedir := "" // operator waiting for its target
	rs := []rune(cmd)
	n := len(rs)
	pos, start := 0, 0 // the character being read, and where the current word began
	depth, low := 0, 0 // open parentheses now, and the fewest since the last segment ended
	begin := func() {
		if len(seg.Words) == 0 && len(seg.Redirs) == 0 {
			seg.depth, seg.low = depth, low
		}
	}
	fix := func(at, del int, ins string) { p.fixes = append(p.fixes, shFix{at, del, ins}) }

	endWord := func() {
		if !inWord {
			return
		}
		w, isWild := word.String(), wild
		word.Reset()
		inWord, quotedWord, wild = false, false, false
		begin()
		if pendingRedir != "" {
			if strings.Contains(pendingRedir, "&>") {
				fix(pos, 0, " 2>&1")
			}
			seg.Redirs = append(seg.Redirs, shRedir{Op: pendingRedir, Target: w})
			pendingRedir = ""
			return
		}
		if raw := rs[start:pos]; shQuoteInBracket(raw) {
			const why = "a quote inside […] hides which files match"
			if reShArray.MatchString(string(raw)) { // ${m["a"]} and m["a"]=1 are no file names
				p.Odd = why
			} else {
				p.Err = why
			}
		}
		seg.Words = append(seg.Words, w)
		seg.Raw = append(seg.Raw, string(rs[start:pos]))
		seg.Wild = append(seg.Wild, isWild)
	}
	endSeg := func(op string) {
		endWord()
		if pendingRedir != "" {
			p.Err = "redirection without a target"
			pendingRedir = ""
		}
		seg.Op, seg.end = op, depth
		if len(seg.Words) > 0 || len(seg.Redirs) > 0 {
			p.Segs = append(p.Segs, seg)
		} else if op != ";" && op != "" {
			p.Err = "empty command before " + op
		}
		seg, low = shSegment{}, depth
	}
	startRedir := func(op string) {
		// a word made only of digits right before > or < is the descriptor ("2>")
		if inWord && !quotedWord && isAllDigits(word.String()) {
			if word.Len() > 1 { // for dash the 12 in "uniq a 12>x" is a word of its own
				p.Odd = "a descriptor with more than one digit: not every shell reads it as one"
			}
			op = word.String() + op
			word.Reset()
			inWord = false
		} else {
			endWord()
		}
		if pendingRedir != "" {
			p.Err = "redirection without a target"
		}
		pendingRedir = op
	}
	dollar := func(i int, quoted bool) int {
		// rs[i] == '$'
		if i+1 < n {
			switch c := rs[i+1]; {
			case !quoted && (c == '\'' || c == '"') || c == '[':
				// $'…' decodes escapes (\x2f is /), $"…" translates, $[…] is arithmetic, for
				// bash also inside double quotes ("id_ed$[25519]" is id_ed25519): what runs cannot be read from the text, so the command is not understood.
				p.Err = "ANSI-C or locale quoting ($'…', $\"…\") and $[…] are not supported"
			case c == '(':
				p.Subst = true
			case c == '{' || c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '?' || c == '@' || c == '*' || c == '#' || c == '!' || c == '$' || c == '-':
				p.Vars = true
			}
		}
		word.WriteRune('$')
		inWord = true
		_ = quoted
		return i
	}

	for i := 0; i < n; i++ {
		c := rs[i]
		pos = i
		if !inWord {
			start = i
		}
		switch {
		case c == '\\':
			if i+1 == n { // the shell keeps it: uniq a \ writes a file called \
				p.Err = "a backslash at the end"
			}
			if i+1 < n {
				if rs[i+1] == '\n' { // line continuation
					if shJoinsWord(rs, i) {
						p.Err = shErrJoined
					}
					i++
					continue
				}
				word.WriteRune(rs[i+1])
				inWord, quotedWord = true, true
				i++
			}
		case c == '\'':
			j := i + 1
			for j < n && rs[j] != '\'' {
				j++
			}
			if j >= n {
				p.Err = "unterminated quote"
				return p
			}
			word.WriteString(string(rs[i+1 : j]))
			inWord, quotedWord = true, true
			i = j
		case c == '"':
			j := i + 1
			for ; j < n && rs[j] != '"'; j++ {
				switch rs[j] {
				case '\\':
					if j+1 < n && strings.ContainsRune("\"\\$`\n", rs[j+1]) {
						j++
						if rs[j] != '\n' {
							word.WriteRune(rs[j])
						} else if shJoinsWord(rs, j-1) {
							p.Err = shErrJoined
						}
						continue
					}
					word.WriteRune('\\')
				case '`':
					p.Subst = true
					word.WriteRune('`')
				case '$':
					dollar(j, true)
				default:
					word.WriteRune(rs[j])
				}
			}
			if j >= n {
				p.Err = "unterminated quote"
				return p
			}
			inWord, quotedWord = true, true
			i = j
		case c == '`':
			p.Subst = true
			word.WriteRune(c)
			inWord = true
		case c == '$':
			dollar(i, false)
		case c == ' ' || c == '\t':
			endWord()
		case c == '\n' || c == ';':
			if c == ';' && i+1 < n && rs[i+1] == ';' {
				p.Err = "unexpected ;;"
				return p
			}
			endSeg(";")
		case c == '|':
			if i+1 < n && rs[i+1] == '|' {
				endSeg("||")
				i++
			} else {
				endSeg("|")
				if i+1 < n && rs[i+1] == '&' { // |& pipes stderr too
					fix(i, 0, " 2>&1 ")
					fix(i+1, 1, "")
					i++
				}
			}
		case c == '&':
			switch {
			case i+1 < n && rs[i+1] == '&':
				endSeg("&&")
				i++
			case i+1 < n && rs[i+1] == '>':
				op := "&>"
				fix(i, 1, " ")
				i++
				if i+1 < n && rs[i+1] == '>' {
					op = "&>>"
					i++
				}
				startRedir(op)
			default:
				p.Background = true
				endSeg("&")
			}
		case c == '>':
			op := ">"
			if i+1 < n {
				switch rs[i+1] {
				case '>':
					op = ">>"
					i++
				case '|':
					op = ">|"
					i++
				case '&':
					op = ">&"
					i++
				case '(':
					p.Subst = true
				}
			}
			startRedir(op)
		case c == '<':
			op := "<"
			if i+1 < n {
				switch rs[i+1] {
				case '<':
					p.Heredoc = true
					op = "<<"
					i++
				case '(':
					p.Subst = true
				case '>':
					op = "<>"
					i++
				case '&':
					op = "<&"
					i++
				}
			}
			startRedir(op)
		case c == '(' || c == ')':
			p.Group = true
			endWord()
			if c == '(' {
				depth++
			} else if depth > 0 {
				depth--
				low = min(low, depth)
			}
		case c == '#' && !inWord:
			// comment to the end of the line
			for i+1 < n && rs[i+1] != '\n' {
				i++
			}
		default:
			if (c == '{' || c == '}') && !inWord && (i+1 >= n || rs[i+1] == ' ' || rs[i+1] == '\t' || rs[i+1] == ';' || rs[i+1] == '\n') {
				p.Group = true
				continue
			}
			if c == '*' || c == '?' || c == '[' {
				p.Glob = true
				wild = wild || word.Len() == 0
			}
			if c == '{' && braceExpansion(rs[i+1:]) {
				p.Brace = true
			}
			word.WriteRune(c)
			inWord = true
		}
	}
	pos = n
	endSeg("")
	if len(p.Segs) == 0 && p.Err == "" {
		p.Err = "empty command"
	}
	return p
}

// braceExpansion reports whether the text after an unquoted { holds a brace expansion
// ({a,b} or {1..9}) closed within the same word: cat /etc/shado{w,} reads /etc/shadow.
func braceExpansion(rs []rune) bool {
	comma := false
	for j := 0; j < len(rs); j++ {
		switch c := rs[j]; {
		case c == '}':
			return comma || strings.Contains(string(rs[:j]), "..")
		case c == ',':
			comma = true
		case c == '\'' || c == '"':
			// a quoted part belongs to the word: skip to its end
			k := j + 1
			for k < len(rs) && rs[k] != c {
				k++
			}
			j = k
		case c == '\\':
			j++
		case strings.ContainsRune(" \t\n;|&<>()", c):
			return false
		}
	}
	return false
}

// text renders a segment back as one line (words and redirections separated by spaces).
func (s shSegment) text() string {
	parts := append([]string{}, s.Words...)
	for _, r := range s.Redirs {
		parts = append(parts, r.Op+r.Target)
	}
	return strings.Join(parts, " ")
}

// cmdName returns the base name of a command word and whether it may be trusted as that
// command: a bare name or one of the standard binary directories (not ./ls or /tmp/ls).
func cmdName(w string) (string, bool) {
	if !strings.Contains(w, "/") {
		return w, w != ""
	}
	dir, base := path.Split(w)
	switch strings.TrimSuffix(dir, "/") {
	case "/bin", "/usr/bin", "/sbin", "/usr/sbin", "/usr/local/bin", "/usr/local/sbin":
		return base, base != ""
	}
	return base, false
}

// ─── glob matching ───────────────────────────────────

func cutWildcard(pattern string) (text, rest string, found bool) {
	for i := range len(pattern) {
		if pattern[i] == '*' || pattern[i] == '?' {
			return pattern[:i], pattern[i+1:], true
		}
	}
	return pattern, "", false
}

// globMatch matches s against a pattern with * (any run of characters) and ? (one
// character). In path mode * does not cross "/" and ** does.
func globMatch(pattern, s string, pathMode bool) bool {
	// Most patterns are told apart by the text around their wildcards, which costs nothing. An
	// invalid character in a pattern matches any other one, so such a pattern takes the long way.
	if !strings.ContainsRune(pattern, utf8.RuneError) {
		text, rest, more := cutWildcard(pattern)
		if !more {
			return pattern == s
		}
		left, ok := strings.CutPrefix(s, text)
		for ok && more {
			text, rest, more = cutWildcard(rest)
			if !more {
				ok = strings.HasSuffix(left, text)
			} else if text != "" {
				_, left, ok = strings.Cut(left, text)
			}
		}
		if !ok {
			return false
		}
	}
	p, t := []rune(pattern), []rune(s)
	// at[j] says that the pattern read so far matches the first j characters
	at, next := append(make([]bool, len(t)), false), append(make([]bool, len(t)), false)
	at[0] = true
	for i := 0; i < len(p); i++ {
		some := false
		if p[i] == '*' {
			double := i+1 < len(p) && p[i+1] == '*'
			if double {
				i++
			}
			for j := range at {
				if pathMode && !double && j > 0 && t[j-1] == '/' {
					some = false
				}
				some = some || at[j]
				next[j] = some
			}
			at, next = next, at
			continue
		}
		next[0] = false
		for j, r := range t {
			next[j+1] = at[j] && (r == p[i] || p[i] == '?' && (!pathMode || r != '/'))
			some = some || next[j+1]
		}
		if !some {
			return false
		}
		at, next = next, at
	}
	return at[len(t)]
}

// globsOverlap reports whether two glob patterns (* ? and [..] treated as ?) can match a
// common string. It is used to refuse a wildcard argument that could expand to a
// sensitive file (cat /etc/sha*). In path mode a single * does not cross "/" (as in the
// shell) and ** does.
func globsOverlap(a, b string, pathMode bool) bool {
	if len(a)+len(b) > 1024 { // no file has such a name, and comparing them would take seconds
		return true
	}
	const dstar = '\x00'
	norm := func(s string) []rune {
		var out []rune
		rs := []rune(s)
		for i := 0; i < len(rs); i++ {
			switch {
			case rs[i] == '[':
				j := i + 1
				for j < len(rs) && rs[j] != ']' {
					j++
				}
				if in := string(rs[i+1 : min(j, len(rs))]); in == "" || in == "!" || in == "^" || strings.Contains(in, "[") {
					// []x] and [[:alpha:]]: a ] that does not end it. Anything up to the last ] may
					// belong to it.
					last := j
					for k := j; k < len(rs) && rs[k] != '/'; k++ {
						if rs[k] == ']' {
							last = k
						}
					}
					if last < len(rs) {
						out = append(out, '*')
						i = last
						continue
					}
				}
				if j < len(rs) {
					out = append(out, '?')
					i = j
					continue
				}
			case rs[i] == '*' && i+1 < len(rs) && rs[i+1] == '*':
				out = append(out, dstar)
				i++
				continue
			}
			out = append(out, rs[i])
		}
		return out
	}
	p, q := norm(a), norm(b)
	isStar := func(c rune) bool { return c == '*' || c == dstar }
	// can the star c consume the character (or wildcard) x?
	eats := func(c, x rune) bool { return c == dstar || !pathMode || x != '/' }
	memo := map[[2]int]bool{}
	var m func(i, j int) bool
	m = func(i, j int) bool {
		key := [2]int{i, j}
		if v, ok := memo[key]; ok {
			return v
		}
		memo[key] = false
		var r bool
		switch {
		case i == len(p) && j == len(q):
			r = true
		case i < len(p) && isStar(p[i]):
			r = m(i+1, j) || (j < len(q) && eats(p[i], q[j]) && m(i, j+1))
		case j < len(q) && isStar(q[j]):
			r = m(i, j+1) || (i < len(p) && eats(q[j], p[i]) && m(i+1, j))
		case i == len(p) || j == len(q):
			r = false
		case p[i] == '?' || q[j] == '?':
			r = (!pathMode || (p[i] != '/' && q[j] != '/')) && m(i+1, j+1)
		case p[i] == q[j]:
			r = m(i+1, j+1)
		}
		memo[key] = r
		return r
	}
	return m(0, 0)
}

func hasGlob(s string) bool { return strings.ContainsAny(s, "*?[") }
