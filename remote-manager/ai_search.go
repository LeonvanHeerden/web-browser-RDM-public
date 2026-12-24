package main

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Sensitive files that a command reads without naming them as its own files: find with something
// that reads what it finds, a grep through a folder of them, and commands within a command
// (sh -c '…', $( … )). aiAutoAllow asks for them also when the session allows every command. A
// search through a whole project, which may also come to a .env file, runs without a question.

// hiddenSecrets says why a command reads such files.
func (st *roState) hiddenSecrets(s shSegment, depth int) string {
	return nonEmpty(nonEmpty(st.searchesSecrets(s.Words), st.pipesSecrets(s.Words)), st.innerSecrets(s, depth))
}

// shNames print the names that they get: ls ~/.ssh/id_* | xargs cat.
var shNames = []string{"ls", "echo", "printf", "realpath", "readlink"}

// pipesSecrets looks at names that go through a pipe to a command that reads those files.
func (st *roState) pipesSecrets(words []string) string {
	words = shProgram(words)
	if len(words) == 0 {
		return ""
	}
	if name, _ := cmdName(words[0]); !oneOf(name, shNames...) ||
		!slices.ContainsFunc(st.sinks, func(s shSegment) bool { touches, _ := feedsFiles(s.command().Words); return touches }) {
		return ""
	}
	for _, w := range words[1:] {
		if why := st.denied(w); why != "" {
			return w + ": " + why
		}
	}
	return ""
}

func (st *roState) searchesSecrets(words []string) string {
	outer, _ := cmdName(shFirst(words))
	grepped := false
	for i, w := range words {
		name, _ := cmdName(w)
		if name != "find" && !shGreps[name] {
			continue
		}
		inner := shHoldsCommand(words[:i])                                                        // cat $(sudo find …) comes here as cat, $, sudo, find
		if before, _ := cmdName(shFirst(words[:i])); !inner && oneOf(before, shTextCommands...) { // echo find …
			return ""
		}
		if name == "find" {
			return st.findsSecrets(words[i+1:], inner && shUsesNames(outer))
		}
		if grepped { // the words behind a grep are its own, but for a find in $( … )
			continue
		}
		if why := st.grepsSecrets(name, words[i+1:]); why != "" {
			return why
		}
		grepped = true
	}
	return ""
}

var shGreps = map[string]bool{"grep": true, "egrep": true, "fgrep": true, "zgrep": true, "rg": true}

// shFirst is the first word of the program that a command runs, behind sudo, env and the like.
func shFirst(words []string) string {
	if p := shProgram(words); len(p) > 0 {
		return p[0]
	}
	return ""
}

// shProgram leaves out variables and programs that run another one: X=1 sudo -n timeout 5 cat x.
func shProgram(words []string) []string {
	for len(words) > 0 {
		name, _ := cmdName(words[0])
		switch {
		case reAssignment.MatchString(words[0]), shKeywords[words[0]]:
			words = words[1:]
		case oneOf(name, "sudo", "doas", "env", "nohup", "exec", "command", "builtin", "setsid", "stdbuf", "nice", "ionice", "timeout", "busybox", "time"):
			words = skipWrapperArgs(words[1:])
			if at := slices.IndexFunc(words, reDuration.MatchString); name == "timeout" && at >= 0 {
				words = words[at:]
			}
			for len(words) > 0 && reDuration.MatchString(words[0]) { // timeout 5, nice -n 5
				words = words[1:]
			}
		default:
			return words
		}
	}
	return nil
}

// shUsesNames reports whether a command does more with file names than to show them.
func shUsesNames(name string) bool {
	touches, _ := takesFiles([]string{name})
	return touches && !oneOf(name, "echo", "printf")
}

// takesFiles says what a program does with the files whose names it gets: touches when their
// content goes somewhere, whole when all of it is shown.
func takesFiles(words []string) (touches, whole bool) {
	words = shProgram(words)
	if len(words) == 0 {
		return false, false
	}
	name, _ := cmdName(words[0])
	switch {
	case roBlind[name], oneOf(name, "rm", "rmdir", "unlink", "chmod", "chown", "chgrp", "touch", "test", "[", "file", "wc", "du", "setfacl", "chcon", "restorecon", "true",
		"md5sum", "sha1sum", "sha224sum", "sha256sum", "sha384sum", "sha512sum", "b2sum", "cksum", "sum"):
		return false, false
	case oneOf(name, "cp", "mv", "ln", "tar", "rsync", "install", "zip", "gzip", "xz", "zstd", "bzip2"):
		return true, false
	case shGreps[name]:
		g := readGrep(name, words[1:])
		return !g.has("l", "L", "c", "q"), !g.has("l", "L", "c", "q") && g.showsAll()
	}
	return true, true
}

// feedsFiles is takesFiles for the command behind a pipe, which reads names from its input.
func feedsFiles(words []string) (touches, whole bool) {
	words = shProgram(words)
	if len(words) == 0 {
		return false, false
	}
	name, _ := cmdName(words[0])
	switch args := words[1:]; {
	case name == "cpio", name == "pax", name == "zip" && slices.Contains(args, "-@"), slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--files-from") }),
		name == "tar" && hasOpt(args, "T"):
		return true, false
	case !oneOf(name, "xargs", "parallel"):
		loop := oneOf(name, "while", "until", "read") || oneOf(name, shStringRunners...) || strings.HasPrefix(name, "python") || oneOf(name, "perl", "ruby", "node")
		return loop, loop
	}
	return takesFiles(xargsCommand(words)) // xargs alone is echo
}

// xargsCommand returns the command that xargs runs. --replace and --max-lines take a value only
// behind a =, the others also as the next word.
func xargsCommand(words []string) []string {
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "--":
			return words[i+1:]
		case !strings.HasPrefix(w, "-") || w == "-":
			return words[i:]
		case strings.HasPrefix(w, "--"):
			if !strings.Contains(w, "=") && slices.ContainsFunc([]string{"--arg-file", "--delimiter", "--max-args", "--max-procs", "--max-chars", "--process-slot-var"},
				func(o string) bool { return strings.HasPrefix(o, w) }) {
				i++
			}
			continue
		}
		for j := 1; j < len(w); j++ {
			if strings.IndexByte("adEILnPsJRS", w[j]) >= 0 {
				if j == len(w)-1 {
					i++
				}
				break
			}
			if strings.IndexByte("eil", w[j]) >= 0 { // the rest is its value
				break
			}
		}
	}
	return nil
}

var (
	reGrepBracket = regexp.MustCompile(`\[\^?\]?[^\]]*\]|\\[A-Za-z]|\{[0-9,]*\}`)
	reTwoWords    = regexp.MustCompile(`[A-Za-z_]\s+[A-Za-z_~./'"$-]`)
	reGrepWord    = regexp.MustCompile(`[\pL\pN_]{3}`)
	reGrepChar    = regexp.MustCompile(`[\pL\pN_]`)
)

// grepOptions are the options of grep and rg by one letter. Behind the colon stand those that take
// a value.
var grepOptions = map[string]string{
	"recursive": "r", "dereference-recursive": "R", "files-with-matches": "l", "files-without-match": "L", "count": "c", "count-matches": "c", "quiet": "q", "silent": "q",
	"invert-match": "v", "files": "l",
	"regexp": "e:", "file": "f:", "after-context": "A:", "before-context": "B:", "context": "C:", "max-count": "m:", "directories": "d:", "devices": "D:", "include": "i:",
	"exclude": "x:", "exclude-dir": "x:", "exclude-from": "x:", "glob": "g:", "iglob": "g:", "type": "x:", "type-not": "x:", "threads": "x:", "max-columns": "x:", "replace": "x:",
	"encoding": "x:", "max-depth": "x:", "colors": "x:", "ignore-file": "x:", "sort": "x:", "sortr": "x:", "label": "x:", "binary-files": "x:",
}

// grepCall is a grep or rg with its options read: vals["r"] is there for -r, --recursive, -rn …
type grepCall struct {
	vals map[string][]string
	pos  []string
}

func (g grepCall) has(options ...string) bool {
	return slices.ContainsFunc(options, func(o string) bool { _, ok := g.vals[o]; return ok })
}

func readGrep(name string, args []string) grepCall {
	g := grepCall{vals: map[string][]string{}}
	valued, other := "efABCmdD", ""
	if name == "rg" { // for rg -L follows links and -d is a depth
		valued, other = "efABCmg", "tTjMrEdL"
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i++; i < len(args) {
				return args[i]
			}
			return ""
		}
		switch {
		case a == "--":
			g.pos = append(g.pos, args[i+1:]...)
			return g
		case strings.HasPrefix(a, "--"):
			long, v, attached := strings.Cut(a[2:], "=")
			opt, ok := grepOptions[long]
			for full, o := range grepOptions {
				if !ok && len(long) > 2 && strings.HasPrefix(full, long) {
					opt = o
				}
			}
			opt, takes := strings.CutSuffix(opt, ":")
			if takes && !attached {
				v = next()
			}
			if opt != "" {
				g.vals[opt] = append(g.vals[opt], v)
			}
		case strings.HasPrefix(a, "-") && a != "-":
			for j := 1; j < len(a); j++ {
				opt, rest := a[j:j+1], a[j+1:]
				if opt >= "0" && opt <= "9" { // -20 is -C 20
					g.vals["C"] = append(g.vals["C"], strings.TrimRight(a[j:], "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"))
					break
				}
				if strings.Contains(other, opt) {
					if opt != "L" && rest == "" {
						next()
					}
					if opt != "L" {
						break
					}
					continue
				}
				if !strings.Contains(valued, opt) {
					g.vals[opt] = append(g.vals[opt], "")
					continue
				}
				if rest == "" {
					rest = next()
				}
				g.vals[opt] = append(g.vals[opt], rest)
				break
			}
		default:
			g.pos = append(g.pos, a)
		}
	}
	return g
}

// patterns returns what a grep looks for, and the files or folders it reads.
func (g grepCall) patterns() (patterns, files []string) {
	if g.has("e", "f") {
		return g.vals["e"], g.pos
	}
	if len(g.pos) == 0 {
		return nil, nil
	}
	return g.pos[:1], g.pos[1:]
}

// showsAll reports whether a grep prints more or less whole files: an empty pattern, a dot, -v.
func (g grepCall) showsAll() bool {
	if g.has("v", "f") {
		return true
	}
	for _, o := range []string{"A", "B", "C"} {
		for _, v := range g.vals[o] {
			if len(v) > 1 { // ten lines around every match
				return true
			}
		}
	}
	patterns, _ := g.patterns()
	for _, p := range patterns {
		for _, one := range strings.Split(strings.ReplaceAll(p, `\|`, "|"), "|") {
			one = reGrepBracket.ReplaceAllString(one, " ")
			if !reGrepWord.MatchString(one) && len(reGrepChar.FindAllString(one, 5)) < 5 { // 10.0.0.1
				return true
			}
		}
	}
	return len(patterns) == 0
}

// grepsSecrets is searchesSecrets for the arguments of grep and rg.
func (st *roState) grepsSecrets(name string, args []string) string {
	g := readGrep(name, args)
	recursive := name == "rg" || g.has("r", "R") || slices.ContainsFunc(g.vals["d"], func(v string) bool { return strings.HasPrefix(v, "r") })
	touches, whole := takesFiles(append([]string{name}, args...))
	if !recursive || !touches {
		return ""
	}
	names := g.vals["i"]
	for _, v := range g.vals["g"] {
		if !strings.HasPrefix(v, "!") {
			names = append(names, path.Base(v))
		}
	}
	_, dirs := g.patterns()
	if len(dirs) == 0 {
		dirs = []string{"."}
	}
	return st.treeSecret(dirs, names, false, whole)
}

// findsSecrets is searchesSecrets for the arguments of find. used: another command reads the files.
func (st *roState) findsSecrets(args []string, used bool) string {
	var names []string
	dirs, args := findStart(args)
	if len(dirs) == 0 {
		dirs = []string{"."}
	}
	used = used || st.used
	touches, whole := used, used
	for _, s := range st.sinks {
		t, w := feedsFiles(s.command().Words)
		touches, whole = touches || t, whole || w
	}
	var paths []string
	either := false // -name '*.log' -o -type f also finds the others
	for i := 0; i < len(args); i++ {
		a, v := args[i], ""
		if i+1 < len(args) {
			v = args[i+1]
		}
		left := i > 0 && oneOf(args[i-1], "!", "-not") || i+2 < len(args) && args[i+2] == "-prune"
		switch a {
		case "-o", "-or", ",": // -path /proc -prune -o … only leaves something out
			either = either || i == 0 || args[i-1] != "-prune"
		case "-exec", "-execdir", "-ok", "-okdir":
			end := i + 1
			for end < len(args) && !oneOf(args[end], ";", "+", `\;`) {
				end++
			}
			t, w := takesFiles(args[i+1 : end])
			touches, whole = touches || t, whole || w
			i = end
		case "-name", "-iname":
			if i++; !left {
				names = append(names, v)
			}
		case "-path", "-ipath", "-wholename", "-iwholename", "-regex", "-iregex":
			if i++; left {
				continue
			}
			if strings.HasSuffix(a, "regex") {
				v = strings.Trim(strings.ReplaceAll(strings.ReplaceAll(v, ".*", "*"), `\`, ""), "^$")
			} else {
				paths = append(paths, v)
			}
			names = append(names, strings.FieldsFunc(v, func(c rune) bool { return strings.ContainsRune("/()|", c) })...)
		}
	}
	if !touches {
		return ""
	}
	for _, p := range paths {
		if why := st.pathSecret(p); why != "" {
			return p + ": " + why
		}
	}
	return st.treeSecret(dirs, names, either, whole)
}

// pathSecret says why find -path looks for a sensitive file. A * also stands for a slash there.
func (st *roState) pathSecret(p string) string {
	if strings.HasPrefix(p, "*") { // */.kube/config, */wireguard/*.conf
		folder, name := path.Split(strings.ToLower(p))
		if folder = path.Base(folder); folder == "" || folder == "." || strings.Trim(folder, "*?") == "" || !st.spend(10) {
			return ""
		}
		for _, r := range aiReadRulesFolded() {
			if path.Base(path.Dir(r.Pattern)) == folder && globsOverlap(path.Base(r.Pattern), name, false) {
				return r.Why
			}
		}
		return ""
	}
	if !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "~") {
		return ""
	}
	if !hasGlob(p) {
		return st.denied(p)
	}
	known := p[:strings.IndexAny(p, "*?[")]
	folder, begun := path.Split(known)
	if begun == "" {
		if folder == "/" {
			return ""
		}
		return st.denied(folder + "x")
	}
	if len(begun) > 2 { // /etc/wire* is /etc/wireguard/…
		for _, r := range aiReadRulesFolded() {
			if !r.Base && strings.HasPrefix(r.Pattern, strings.ToLower(known)) {
				return r.Why
			}
		}
	}
	return ""
}

// treeSecret says why a search in dirs for names comes to sensitive files. either: it finds other
// files too. whole: it shows all that is in them.
func (st *roState) treeSecret(dirs, names []string, either, whole bool) string {
	chosen := len(names) > 0 && !either // -name '*.conf' leaves out the keys next to the settings
	narrow := false
	for _, n := range names {
		if why := st.namesSecret(n, dirs); why != "" {
			return n + ": " + why
		}
		any := strings.Trim(n, "*?") == ""
		narrow = narrow || !any
		chosen = chosen && !any && (roPlainName(n) || !hasGlob(n) || strings.HasSuffix(n, ".pub"))
	}
	for _, d := range dirs {
		if why := nonEmpty(st.denied(d), st.denied(strings.TrimSuffix(d, "/")+"/x")); why != "" {
			return d + ": " + why
		}
		if chosen {
			continue
		}
		if why := st.folderSecret(d, whole, whole && (either || !narrow)); why != "" {
			return d + ": " + why
		}
	}
	return ""
}

// folderSecret says why a folder holds sensitive files next to others. whole: their content is
// shown, all: that of every file.
func (st *roState) folderSecret(dir string, whole, all bool) string {
	full := []string{dir}
	if !strings.HasPrefix(dir, "/") && !strings.HasPrefix(dir, "~") {
		full = nil
		for _, d := range st.dirs {
			full = append(full, strings.TrimSuffix(d, "/")+"/"+dir)
		}
	}
	for _, f := range full {
		if !st.spend(1) {
			return roTooMany
		}
		for _, p := range aiPathForms(f) {
			p = strings.TrimSuffix(strings.TrimSuffix(p, "/."), "/")
			if path.Base(p) == ".ssh" {
				return "SSH private keys"
			}
			for _, r := range aiReadRulesFolded() { // ~/.docker holds config.json
				if folder := path.Dir(strings.TrimPrefix(r.Pattern, "**")); folder != "/" && strings.HasPrefix(r.Pattern, "**/.") && !aiPackagerFiles[r.Pattern] && strings.HasSuffix(strings.ToLower(p), folder) {
					return r.Why
				}
			}
			for _, t := range roKeyTrees {
				if whole && (p == strings.TrimSuffix(t, "/") || strings.HasSuffix(t, "/") && strings.HasPrefix(p, t)) {
					return "private keys"
				}
			}
			if all && (oneOf(p, "", "/", "/etc", "/root", "/home", "~", "/Users") || path.Dir(p) == "/home" || path.Dir(p) == "/Users") {
				return "all of it, with password hashes or private keys"
			}
		}
	}
	return ""
}

// namesSecret says why a name or pattern of a search in dirs asks for a sensitive file. *.json and
// *config* are asked for their many harmless files; *.key, .env and id_* are not.
func (st *roState) namesSecret(n string, dirs []string) string {
	n = strings.ToLower(n)
	bare := strings.Trim(n, "*")
	switch {
	case strings.Trim(n, "*?") == "":
		return ""
	case bare == ".ssh":
		return "SSH private keys"
	case bare == "environ" && slices.ContainsFunc(dirs, func(d string) bool { return d == "/" || strings.HasPrefix(d, "/proc") }):
		return "the environment of processes"
	case reWholeType.MatchString(n):
		n = "x" + n[1:]
	}
	for _, exact := range []string{n, bare} {
		if hasGlob(exact) {
			continue
		}
		if why := st.denied(exact); why != "" {
			return why
		}
		for _, d := range dirs {
			if why := st.denied(strings.TrimSuffix(d, "/") + "/" + exact); why != "" {
				return why
			}
		}
	}
	if !hasGlob(n) || strings.HasPrefix(n, "*") {
		return ""
	}
	if !st.spend(1) {
		return roTooMany
	}
	for _, r := range aiReadRulesFolded() {
		// id_* is id_rsa, shad* is shadow
		known := strings.ReplaceAll(strings.TrimSuffix(r.Pattern, "*"), "*", "x")
		if r.Base && !strings.HasPrefix(r.Pattern, "*") && !aiPackagerFiles[r.Pattern] && r.Pattern != "config.v2.json" && globMatch(n, known, false) {
			return r.Why
		}
	}
	return ""
}

// ─── commands within a command ───────────────────────

// shHoldsCommand reports whether a command within this one was taken apart into its words:
// echo $(cat x) becomes echo, $, cat and x.
func shHoldsCommand(words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.HasSuffix(w, "$") || strings.Contains(w, "`") })
}

// shMaxInner is how many commands within one command are looked at.
const shMaxInner = 64

// innerSecrets looks for sensitive files in the commands within a command: the text of sh -c '…',
// eval or ssh, and "$( … )", `…` and <( … ).
func (st *roState) innerSecrets(s shSegment, depth int) string {
	type text struct {
		cmd  string
		used bool
	}
	var texts []text
	outer, _ := cmdName(shFirst(s.Words))
	runner := func(name string) bool { return oneOf(name, shStringRunners...) || oneOf(name, "flock", "sg") }
	runs := runner(outer)
	last := outer
	for _, w := range s.Words {
		if last == "env" && reAssignment.MatchString(w) { // env MSG="don't stop" ./run.sh
			continue
		}
		if runs && strings.ContainsAny(w, " \t\n;<|&") && strings.Trim(w, " \t\n;<|&") != "" {
			texts = append(texts, text{w, false})
		}
		name, known := cmdName(w) // /etc/ssh is no program
		if known && runner(name) {
			runs, last = true, name
		}
		if !runs && oneOf(name, shTextCommands...) {
			break // echo "sh -c …" is text
		}
	}
	raw := s.Raw
	if len(raw) != len(s.Words) {
		raw = s.Words
	}
	used := outer == "" || shUsesNames(outer) // X=$(find …) is read later
	for _, sub := range shSubstitutions(strings.Join(raw, " ")) {
		texts = append(texts, text{sub, used})
	}
	if len(texts) == 0 {
		return ""
	}
	if depth == 0 || len(texts) > shMaxInner || !st.spend(len(texts)*50) {
		return "too many commands within the command to check"
	}
	for _, x := range texts {
		p := shParse(x.cmd)
		if p.Err != "" { // a case, a loop with < <( … ): only its words
			if why := st.wordsSecret(x.cmd); why != "" {
				return why
			}
			continue
		}
		for i := range p.Segs {
			p.Segs[i] = p.Segs[i].command()
		}
		in := &roState{dirs: st.dirs, used: x.used, left: st.left}
		for i, seg := range p.Segs {
			in.at(p.Segs, i)
			for _, r := range seg.Redirs {
				if !r.writes() && strings.TrimLeft(r.Op, "0123456789") == "<" {
					if why := in.denied(r.Target); why != "" {
						return r.Target + ": " + why
					}
				}
			}
			if why := in.hiddenSecrets(seg, depth-1); why != "" {
				return why
			}
			if len(seg.Words) == 0 {
				continue
			}
			name, _ := cmdName(seg.Words[0])
			operands := aiPathOperands(name, seg.Words[1:])
			if reads := in.segment(seg).ReadOnly; x.used && oneOf(name, shNames...) { // cat "$(ls ~/.ssh/id_*)"
				operands = seg.Words[1:]
			} else if reads && !shHoldsCommand(seg.Words) { // follows a cd
				continue
			}
			for _, w := range operands {
				if why := in.operandDenied(w); why != "" {
					return w + ": " + why
				}
			}
		}
	}
	return ""
}

// operandDenied is denied for a word of a command that may do more than read: an address is no file
// for curl or git, and curl reads the file behind an @.
func (st *roState) operandDenied(w string) string {
	if strings.Contains(w, "://") {
		return ""
	}
	why := st.denied(w)
	if _, file, ok := strings.Cut(w, "@"); why == "" && ok {
		why = st.denied(file)
	}
	return why
}

// wordsSecret looks for sensitive files among the words of a command that WRM cannot parse.
func (st *roState) wordsSecret(cmd string) string {
	for _, w := range strings.FieldsFunc(cmd, func(c rune) bool { return strings.ContainsRune(" \t\n;|&()<>`\"'=$", c) }) {
		why := st.denied(w)
		if strings.HasPrefix(w, "/") || strings.HasPrefix(w, "~") {
			why = nonEmpty(why, st.treeSecret([]string{w}, nil, false, false))
		} else {
			why = nonEmpty(why, st.namesSecret(w, []string{"/"}))
		}
		if why != "" && !strings.Contains(w, "://") { // an address is no file
			return w + ": " + why
		}
	}
	return ""
}

// shSubstitutions returns the commands in $( … ), <( … ), >( … ) and `…` of a line as it was
// written. Those within them are found when they are parsed.
func shSubstitutions(raw string) []string {
	if !strings.ContainsAny(raw, "(`") {
		return nil
	}
	var out []string
	double := false
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; {
		case c == '\\':
			i++
		case c == '"':
			double = !double
		case c == '\'' && !double:
			end := strings.IndexByte(raw[i+1:], '\'')
			if end < 0 {
				return out
			}
			i += end + 1
		case c == '`':
			end := i + 1
			for end < len(raw) && raw[end] != '`' {
				if raw[end] == '\\' {
					end++
				}
				end++
			}
			out = append(out, strings.ReplaceAll(raw[i+1:min(end, len(raw))], "\\`", "`"))
			i = end
		case c == '(' && i > 0 && (raw[i-1] == '$' || !double && (raw[i-1] == '<' || raw[i-1] == '>')):
			end := shClosing(raw, i+1)
			if inner := raw[i+1 : end]; strings.HasPrefix(inner, "(") && !reTwoWords.MatchString(inner) { // $((a + 1)) is a number
				out = append(out, shSubstitutions(inner)...)
			} else {
				out = append(out, inner)
			}
			i = end
		}
	}
	return out
}

// shClosing finds the parenthesis that closes the one before at.
func shClosing(raw string, at int) int {
	open := 1
	double := false
	for i := at; i < len(raw); i++ {
		switch c := raw[i]; {
		case c == '\\':
			i++
		case c == '"':
			double = !double
		case c == '\'' && !double:
			end := strings.IndexByte(raw[i+1:], '\'')
			if end < 0 {
				return len(raw)
			}
			i += end + 1
		case c == '(' && (!double || raw[i-1] == '$'):
			if double { // "$( … )" within: its quotes are its own
				i = shClosing(raw, i+1)
				continue
			}
			open++
		case c == ')' && !double:
			if open--; open == 0 {
				return i
			}
		}
	}
	return len(raw)
}
