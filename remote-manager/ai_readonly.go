package main

import (
	"path"
	"strings"
)

// ─── AI: WHAT A READ-ONLY COMMAND MAY LOOK LIKE ──────
//
// Every command of the classifier has a roSpec (the table is in ai_readonly_table.go): the
// options that keep it reading, what its other words are (files whose content is read, names,
// plain text) and, where that is not enough, a check of its own. It is an allow list of
// options, not a list of dangerous ones: an option that is not listed, an abbreviation of a
// long option (--outp for --output), an option in a bundle (-tI) or a value where none is
// expected is "not read-only" and goes to the normal approval. So a new option of a tool, or
// one nobody thought of, never runs without asking.
//
// Options are written as in the manual: "-la" (single letters), "-n:" (with a value), "-f<"
// (the value is a file that is read), "-b?" (a value only when attached), "-n~" (a value that
// is attached or, when it is a number, the next word), "-#" (a number: head -20), "--long",
// "--long=" (with a value), "--long=<" (a file), "--long=?" (a value only after =), "--long=="
// (two words follow), and "@name", "@name=", "@name=<" for commands whose options are whole
// words after one dash (find -name, openssl -noout, ip -br). A mark after a bundle counts for
// every letter of it: "-ab -n: -m:", not "-abn:".

type roKind int

const (
	roFlag     roKind = iota + 1 // no value
	roValue                      // attached, after = or the next word
	roFile                       // the same, and the value is a file whose content is read
	roOptional                   // only attached or after =
	roLoose                      // attached, or the next word when it is a number
	roPair                       // two more words: jq --arg name value
)

type roOperands int

const (
	roFiles roOperands = iota // files whose content is read
	roNames                   // names or metadata only: no content is shown
	roWords                   // not files (units, packages, addresses, text)
	roNone                    // no operands at all
)

type roSpec struct {
	short    map[byte]roKind
	word     map[string]roKind
	number   bool     // -20
	first    bool     // options end at the first operand
	inert    bool     // none of the command's options does harm, also not one a wildcard expands to
	any      bool     // every option is fine (echo, printf)
	writes   bool     // the command can change files with other options: sed -i, sort -o
	harm     []string // the options that do harm, when they are few and must match as a whole (find)
	operands roOperands
	check    func(st *roState, c *roCall) string
}

// ro builds a spec from its option string. A malformed one is a programming error.
func ro(options string, operands roOperands, check func(st *roState, c *roCall) string) *roSpec {
	s := &roSpec{short: map[byte]roKind{}, word: map[string]roKind{}, operands: operands, check: check}
	for _, tok := range strings.Fields(options) {
		kind := roFlag
		body := tok
		cut := func(suffix string, k roKind) bool {
			if strings.HasSuffix(body, suffix) && len(body) > len(suffix)+1 {
				body, kind = strings.TrimSuffix(body, suffix), k
				return true
			}
			return false
		}
		switch {
		case tok == "+first":
			s.first = true
		case tok == "+inert":
			s.inert = true
		case tok == "+any":
			s.any, s.inert = true, true
		case tok == "+writes":
			s.writes = true
		case tok == "-#":
			s.number = true
		case strings.HasPrefix(tok, "--") || strings.HasPrefix(tok, "@"):
			_ = cut("=?", roOptional) || cut("=<", roFile) || cut("==", roPair) || cut("=", roValue)
			if strings.HasPrefix(body, "@") {
				body = "-" + body[1:]
			}
			if s.word[body] != 0 {
				panic("read-only table: " + tok + " twice in " + options)
			}
			s.word[body] = kind
		case strings.HasPrefix(tok, "-") && len(tok) > 1:
			_ = cut(":", roValue) || cut("<", roFile) || cut("?", roOptional) || cut("~", roLoose)
			for i := 1; i < len(body); i++ {
				if s.short[body[i]] != 0 {
					panic("read-only table: -" + body[i:i+1] + " twice in " + options)
				}
				s.short[body[i]] = kind
			}
		default:
			panic("read-only table: " + tok)
		}
	}
	return s
}

// roWord is one word of a command line.
type roWord struct {
	Text string
	Raw  string // as written
	Wild bool   // starts with an unquoted wildcard
}

// roCall is a command whose options were all accepted.
type roCall struct {
	Args  []roWord            // everything, as given
	Pos   []roWord            // the words that are not options
	Vals  map[string][]string // option → its values ("" for a flag)
	Files []string            // values of options that name a file to read
}

func (c *roCall) has(names ...string) bool {
	for _, n := range names {
		if _, ok := c.Vals[n]; ok {
			return true
		}
	}
	return false
}

// vals returns the values given with any of the option's names.
func (c *roCall) vals(names ...string) []string {
	var out []string
	for _, n := range names {
		out = append(out, c.Vals[n]...)
	}
	return out
}

// pos returns operand i ("" when there is none).
func (c *roCall) pos(i int) string {
	if i < len(c.Pos) {
		return c.Pos[i].Text
	}
	return ""
}

// numbers counts the operands that are numbers: vmstat 1 never ends, vmstat 1 5 does.
func (c *roCall) numbers() int {
	n := 0
	for _, p := range c.Pos {
		if isAllDigits(p.Text) {
			n++
		}
	}
	return n
}

// parse reads the options of a call. The second result says why a call is not accepted.
func (s *roSpec) parse(args []roWord) (*roCall, string) {
	c := &roCall{Args: args, Vals: map[string][]string{}}
	if s.any {
		c.Pos = args
		return c, ""
	}
	// A file named --compress-program=x turns "sort *" into something else.
	wild := func(a roWord) string {
		if !a.Wild || s.inert {
			return ""
		}
		for _, h := range s.harm {
			if globsOverlap(a.Text, h, false) {
				return "the wildcard " + a.Text + " may expand to " + h + ": quote it"
			}
		}
		if s.harm != nil {
			return ""
		}
		return "the wildcard " + a.Text + " may expand to an option: write ./" + a.Text + " or quote it"
	}
	set := func(name string, k roKind, v string) {
		c.Vals[name] = append(c.Vals[name], v)
		if k == roFile {
			c.Files = append(c.Files, v)
		}
	}
	ended := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		w := a.Text
		// next takes the following word as the value of an option.
		next := func() (string, string) {
			if i+1 >= len(args) {
				return "", w + " needs a value"
			}
			i++
			return args[i].Text, wild(args[i])
		}
		switch {
		case ended || w == "-" || !strings.HasPrefix(w, "-"):
			if why := wild(a); why != "" && !ended {
				return nil, why
			}
			c.Pos = append(c.Pos, a)
			ended = ended || s.first
			continue
		case w == "--":
			ended = true
			continue
		case s.number && isAllDigits(w[1:]):
			c.Vals["-#"] = append(c.Vals["-#"], w[1:])
			continue
		}
		name, val, hasVal := strings.Cut(w, "=")
		if k, ok := s.word[name]; ok {
			switch {
			case k == roFlag && hasVal:
				return nil, name + " takes no value"
			case k == roPair:
				i += 2
				if hasVal || i >= len(args) {
					return nil, name + " needs two values"
				}
			case (k == roValue || k == roFile) && !hasVal:
				v, why := next()
				if why != "" {
					return nil, why
				}
				val = v
			}
			set(name, k, val)
			continue
		}
		if strings.HasPrefix(w, "--") || len(s.short) == 0 {
			return nil, "the option " + name + " is not on the list of reading options"
		}
		for j := 1; j < len(w); j++ {
			opt := "-" + w[j:j+1]
			k, ok := s.short[w[j]]
			if !ok {
				return nil, "the option " + strings.ToValidUTF8(opt, "?") + " is not on the list of reading options"
			}
			rest := w[j+1:]
			switch {
			case k == roFlag:
				set(opt, k, "")
				continue
			case rest != "" || k == roOptional:
			case k == roLoose:
				if i+1 < len(args) && isAllDigits(strings.TrimLeft(args[i+1].Text, "+-")) {
					i++
					rest = args[i].Text
				}
			default:
				v, why := next()
				if why != "" {
					return nil, why
				}
				rest = v
			}
			set(opt, k, rest)
			break
		}
	}
	return c, ""
}

// roState is what the classifier knows while it reads a command line from left to right:
// the folders a relative path may start from. The home folder is where a command starts.
type roState struct {
	dirs   []string
	sure   bool       // what follows this segment runs only when it worked (cd /srv/app && …)
	piped  *shSegment // the command whose output this one reads
	redirs []shRedir  // the redirections of this command
}

func newROState() *roState { return &roState{dirs: []string{"~"}} }

// at moves to segment i of a command line.
func (st *roState) at(segs []shSegment, i int) {
	st.piped, st.sure = nil, segs[i].Op != "|"
	if i > 0 && segs[i-1].Op == "|" {
		st.piped, st.sure = &segs[i-1], false // cd in a pipeline changes only its own shell
	}
	for _, s := range segs[i:] {
		st.sure = st.sure && oneOf(s.Op, "&&", "|", "")
	}
}

// quietInput reports whether the command reads nothing from the user's files: openssl
// s_client sends its input to the other side.
func (st *roState) quietInput() bool {
	for _, r := range st.redirs {
		if !r.writes() && r.Target != "/dev/null" {
			return false
		}
	}
	if st.piped == nil {
		return true
	}
	w := st.piped.Words
	return len(w) > 0 && oneOf(w[0], "echo", "true") && oneOf(strings.Join(w[1:], " "), "", "Q", "q", "x", "-n")
}

// run checks one call against a spec and returns why it is not read-only ("" when it is).
func (st *roState) run(s *roSpec, args []roWord) string {
	c, why := s.parse(args)
	if why != "" {
		return why
	}
	if s.operands == roNone && len(c.Pos) > 0 {
		return "unexpected " + c.pos(0)
	}
	if s.check != nil {
		if why := s.check(st, c); why != "" {
			return why
		}
	}
	files := c.Files
	if s.operands == roFiles {
		for _, p := range c.Pos {
			files = append(files, p.Text)
		}
	}
	for _, f := range files {
		if why := st.denied(f); why != "" {
			return f + ": " + why
		}
	}
	return ""
}

// denied is aiReadDenied for a word of the command line: a relative path is looked up from
// every folder the command may be in (cd ~/.docker && cat config.json).
func (st *roState) denied(p string) string {
	if p == "" || p == "-" {
		return ""
	}
	if strings.HasPrefix(p, "~+") || strings.HasPrefix(p, "~-") {
		return "~+ and ~- hide which file is read"
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || reWinPath.MatchString(p) {
		return aiReadDenied(p)
	}
	for _, d := range st.dirs {
		if why := aiReadDenied(strings.TrimSuffix(d, "/") + "/" + p); why != "" {
			return why
		}
	}
	return ""
}

// chdir follows a cd. sure says that the rest of the line runs only when cd worked, in this
// same shell; otherwise the old folders stay possible.
func (st *roState) chdir(to string, sure bool) string {
	switch {
	case strings.HasPrefix(to, "-") || strings.HasPrefix(to, "~+") || strings.HasPrefix(to, "~-"):
		return "cd " + to + " hides the folder"
	case to == "":
		to = "~"
	}
	var next []string
	for _, d := range st.dirs {
		if !strings.HasPrefix(to, "/") && !strings.HasPrefix(to, "~") {
			next = append(next, strings.TrimSuffix(d, "/")+"/"+to)
		} else if !oneOf(to, next...) {
			next = append(next, to)
		}
	}
	if !sure {
		next = append(next, st.dirs...)
	}
	if len(next) > 32 {
		return "too many folders"
	}
	st.dirs = next
	return ""
}

// ─── reading whole folders ───────────────────────────

// roPlainTrees are folders that hold no secrets of WRM's list, whatever is searched in them.
var roPlainTrees = []string{"/var/log", "/usr/share", "/usr/lib", "/usr/lib64", "/usr/include", "/usr/src", "/lib", "/lib64", "/sys", "/run/systemd", "/run/log"}

// roKeyTrees are folders of /etc that hold private keys next to their settings. Of those that
// end in a slash every subfolder counts too.
var roKeyTrees = []string{"/etc/ssh", "/etc/letsencrypt/", "/etc/openvpn/", "/etc/ipsec.d/", "/etc/swanctl/"}

// deniedTree says why a folder must not be read as a whole (grep -r, diff -r). A direct
// "cat .env" is refused, so a recursive search that prints the same lines is too: it needs a
// folder without secrets, or --include patterns that cannot match one.
func (st *roState) deniedTree(dir string, include []string) string {
	if why := st.denied(dir); why != "" {
		return dir + ": " + why
	}
	for _, inc := range include {
		if why := aiIncludeDenied(inc); why != "" {
			return "--include=" + inc + " also matches a sensitive file (" + why + ")"
		}
	}
	if len(include) > 0 {
		return ""
	}
	full := []string{dir}
	if !strings.HasPrefix(dir, "/") && !strings.HasPrefix(dir, "~") {
		full = nil
		for _, d := range st.dirs {
			full = append(full, strings.TrimSuffix(d, "/")+"/"+dir)
		}
	}
	for _, f := range full {
		for _, p := range aiPathForms(f) {
			if !roPlainTree(p) {
				return "a recursive search of " + dir + " may also read keys, passwords or .env files: search a subfolder of /var/log or /etc, or add --include='*.log' (or another pattern)"
			}
		}
	}
	return ""
}

func roPlainTree(p string) bool {
	// only the part before a wildcard is known: /etc/* is as wide as /etc
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	for i, x := range parts {
		if hasGlob(x) {
			parts = parts[:i]
			break
		}
	}
	if !strings.HasPrefix(p, "/") || len(parts) == 0 || parts[0] == "" {
		return oneOf("logs", parts...) || oneOf("log", parts...)
	}
	fixed := "/" + strings.Join(parts, "/")
	for _, r := range aiReadRules() {
		// /etc/ssl holds /etc/ssl/private/**, /etc holds /etc/shadow*
		known, _, _ := strings.Cut(r.Pattern, "*")
		if !r.Base && strings.HasPrefix(known, "/") && strings.HasPrefix(known[:strings.LastIndex(known, "/")+1], fixed+"/") {
			return false
		}
	}
	for _, t := range roKeyTrees {
		if fixed == strings.TrimSuffix(t, "/") || strings.HasSuffix(t, "/") && strings.HasPrefix(fixed, t) {
			return roPlainName(fixed)
		}
	}
	for _, t := range roPlainTrees {
		if fixed == t || strings.HasPrefix(fixed, t+"/") {
			return true
		}
	}
	if len(parts) > 1 && parts[0] == "etc" || oneOf("logs", parts...) || oneOf("log", parts...) {
		return true
	}
	// a single file: grep -rn text /srv/app/app.log
	return roPlainName(fixed)
}

// roPlainExt are file types that WRM does not expect secrets in.
var roPlainExt = map[string]bool{}

func init() {
	for _, e := range strings.Fields("log txt conf cfg cnf ini xml md rst csv service timer socket mount target rules list repo sources properties toml " +
		"html htm css js mjs ts tsx jsx vue py rb go rs java kt scala c h cc cpp hpp cs php pl pm lua sh bash zsh sql proto gradle cmake mk spec tmpl tpl j2 erb out err trace") {
		roPlainExt["."+e] = true
	}
}

// roPlainName reports whether a file name (or pattern) ends in one of those types: *.log,
// access.log*, not server.* or *key.
func roPlainName(name string) bool { return roPlainExt[path.Ext(strings.TrimRight(name, "*"))] }

// aiIncludeDenied reports whether a file name pattern (grep --include, find -name) can match a
// sensitive file.
func aiIncludeDenied(pattern string) string {
	plain := roPlainName(pattern)
	for _, r := range aiReadRules() {
		if !r.Base && strings.HasPrefix(r.Pattern, "/") {
			continue // a fixed place such as /etc/ssl/private/**
		}
		base := r.Pattern[strings.LastIndex(r.Pattern, "/")+1:]
		if plain { // *.conf is not id_rsa.conf
			base = strings.TrimRight(base, "*")
		}
		if strings.Trim(base, "*") != "" && globsOverlap(base, pattern, false) {
			return r.Why
		}
	}
	return ""
}

// ─── xargs ───────────────────────────────────────────

// roBlind are commands that stay harmless with any words xargs adds, options included.
var roBlind = map[string]bool{"ls": true, "stat": true, "echo": true, "printf": true, "basename": true, "dirname": true,
	"readlink": true, "realpath": true, "id": true, "namei": true, "getfacl": true, "lsattr": true}

// fedByXargs decides about a command that gets more words from xargs. WRM does not see those
// words, so they count as options and as sensitive files, except where that does no harm:
// commands that show no content, options ended with --, a grep that prints only names, and
// files found by find -print0 in a folder that may be read as a whole.
func (st *roState) fedByXargs(name string, spec *roSpec, xargs *roCall, args []roWord) string {
	c, why := spec.parse(args)
	if why != "" {
		return why
	}
	ended := false
	for _, a := range args {
		ended = ended || a.Text == "--"
	}
	switch {
	case roBlind[name], ended && !spec.writes && spec.operands == roNames,
		oneOf(name, "grep", "egrep", "fgrep", "zgrep") && c.has("-l", "-L", "-c", "-q"),
		oneOf(name, "docker", "podman") && c.pos(0) == "inspect":
		return ""
	}
	hint := "WRM cannot see which files xargs passes on: use find … -name '*.log' -print0 | xargs -0 " + name
	if spec.writes || spec.operands != roFiles || !xargs.has("-0", "--null") || xargs.has("-a", "--arg-file") || st.piped == nil {
		return hint
	}
	w := st.piped.words()
	if len(w) == 0 || w[0].Text != "find" {
		return hint
	}
	f, why := roCommands["find"].parse(w[1:])
	if why != "" || !f.has("-print0") || f.has("-L", "-follow") {
		return hint
	}
	// every -name must hold, so the expression may not contain -o, -not or !
	names := f.vals("-name", "-iname")
	roots := []string{}
	for _, p := range f.Pos {
		if oneOf(p.Text, "!", "(", ")", ",") {
			names = nil
			continue
		}
		roots = append(roots, p.Text)
	}
	if f.has("-o", "-or", "-not") {
		names = nil
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	for _, r := range roots {
		if why := st.deniedTree(r, names); why != "" {
			return why
		}
	}
	return ""
}
