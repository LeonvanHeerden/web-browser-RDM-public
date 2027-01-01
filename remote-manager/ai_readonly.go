package main

import (
	"path"
	"regexp"
	"slices"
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
	roFiles   roOperands = iota // files whose content is read
	roNames                     // names or metadata only: no content is shown
	roChecked                   // files whose content is read; the command's own check looks at them (grep, sed)
	roWords                     // not files (units, packages, addresses, text)
	roNone                      // no operands at all
)

type roSpec struct {
	short    map[byte]roKind
	word     map[string]roKind
	number   bool     // -20
	first    bool     // options end at the first operand
	inert    bool     // none of the command's options does harm, also not one a wildcard expands to
	any      bool     // every option is fine (echo, printf)
	reads    bool     // the command cannot write to a file it names, whatever its options are
	harm     []string // the options that do harm, when they are few and must match as a whole (find)
	tests    bool     // -- does not end what looks like options: find -- /srv -delete deletes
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
		case tok == "+reads":
			s.reads = true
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

// globbed reports whether the word has a wildcard outside quotes: the shell may put several
// names, or a name somebody chose, in its place.
func (w roWord) globbed() bool {
	quote := byte(0)
	for i := 0; i < len(w.Raw); i++ {
		switch c := w.Raw[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			} else if c == '\\' && quote == '"' {
				i++
			}
		case c == '\\':
			i++
		case c == '\'' || c == '"':
			quote = c
		case c == '*' || c == '?' || c == '[':
			return true
		}
	}
	return false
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

func severalWords(w roWord) string {
	return "the wildcard in " + w.Text + " may expand to several words: quote it"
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
			if v := args[i].Text; !s.reads && s.harm == nil && len(v) > 1 && v[0] == '-' && !isAllDigits(v[1:2]) {
				// sed -l -i.bak: for GNU sed -i.bak is the value of -l, for BSD sed an option
				return "", v + " after " + w + " may be an option of its own: attach the value"
			}
			if s.harm == nil && args[i].globbed() { // also for +reads: grep -e .* reads .env
				return "", severalWords(args[i])
			}
			return args[i].Text, wild(args[i])
		}
		// A wildcard in a value may become several words: a value, and then operands or options.
		if !s.reads && s.harm == nil && a.globbed() && !ended && strings.HasPrefix(w, "-") {
			return nil, severalWords(a)
		}
		switch {
		case ended || w == "-" || !strings.HasPrefix(w, "-"):
			if why := wild(a); why != "" && !ended {
				return nil, why
			}
			c.Pos = append(c.Pos, a)
			ended = ended || s.first
			continue
		case w == "--" && s.tests:
			return nil, "what follows -- still counts as an action: leave out --"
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
				if args[i-1].globbed() || args[i].globbed() {
					return nil, severalWords(args[i])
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
	sure   bool              // what follows this segment runs only when it worked (cd /srv/app && …)
	piped  *shSegment        // the command whose output this one reads
	sinks  []shSegment       // the commands of the pipeline that its output goes through
	redirs []shRedir         // the redirections of this command
	seen   map[string]string // the answers of aiReadDenied so far
	used   bool              // the output is the names of files that another command reads: cat $(find …)
	left   *int              // how many more files this line may have looked up (spend)
	// lines: the user and the AI see whole lines, in which WRM hides passwords (grep without -o)
	lines bool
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
	st.sinks = nil
	for ; i+1 < len(segs) && segs[i].Op == "|"; i++ {
		st.sinks = append(st.sinks, segs[i+1])
	}
}

// namesStay reports whether every line of output keeps its beginning on the way through the
// pipeline: WRM hides the value of DB_PASSWORD=… only as long as the name is there.
func (st *roState) namesStay() bool {
	for _, s := range st.sinks {
		if len(s.Words) == 0 {
			return false
		}
		args := s.Words[1:]
		switch s.Words[0] {
		case "sort", "uniq", "wc", "cat":
		case "nl":
			if hasOpt(args, "s", "--number-separator") { // 1XTOKEN=…
				return false
			}
		case "cut":
			// the names alone
			if a := strings.Join(args, " "); !oneOf(a, "-d= -f1", "-d = -f 1", "-d = -f1", "-d= -f 1", "-f1 -d=", "-f 1 -d =", "-f1 -d =", "-f 1 -d=") {
				return false
			}
		case "head", "tail":
			if hasOpt(args, "c", "--bytes") {
				return false
			}
		case "grep", "egrep", "fgrep":
			// the marks of --color=always split a name
			if hasOpt(args, "o", "--only-matching") || hasOpt(args, "", "--color", "--colour") && !hasPrefixIn(args, "--color=never", "--color=auto", "--colour=never", "--colour=auto") {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// showsLines notes whether the command prints whole lines (grep without -o) that reach the AI as
// they are, so that WRM can hide the passwords in them.
func (st *roState) showsLines(whole bool) {
	st.lines = whole && st.namesStay() && settingBool("ai_redact_output")
}

// reSecretName finds what a variable name says about its value. Asking once more is better here
// than a value without its name.
var reSecretName = regexp.MustCompile(`(?i)key|pass|secret|token|cred|cookie|priv|auth$|[^d]_?pwd|dsn`)

func hasPrefixIn(args []string, values ...string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return oneOf(a, values...) })
}

// roPrintEnv checks env and printenv: they show variables, and a value alone does not tell that
// it is a password.
func roPrintEnv(st *roState, c *roCall) string {
	for _, p := range c.Pos {
		if _, n := redactSecrets(p.Text + "=x1y2z3"); n > 0 || reSecretName.MatchString(p.Text) {
			return p.Text + " may be a secret, and printenv shows only its value"
		}
	}
	if !st.namesStay() {
		return "variables may hold secrets, and WRM cannot recognise them without their names"
	}
	return ""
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

// roMaxLookups is how many files and patterns one command line may have checked. It is about a
// second of work; a line of 100,000 characters could ask for minutes.
const roMaxLookups = 20000

// spend reports whether n more files may be checked.
func (st *roState) spend(n int) bool {
	if st.left == nil {
		left := roMaxLookups
		st.left = &left
	}
	*st.left -= n
	return *st.left >= 0
}

// lookupCost is what aiReadDenied takes for a path: a wildcard is compared with every rule.
func lookupCost(p string) int {
	if hasGlob(p) {
		return 10 + len(p)/10
	}
	return 1
}

const roTooMany = "too many files and patterns to check"

// denied is aiReadDenied for a word of the command line: a relative path is looked up from
// every folder the command may be in (cd ~/.docker && cat config.json).
func (st *roState) denied(p string) string {
	if p == "" || p == "-" {
		return ""
	}
	if reTildeDir.MatchString(p) {
		return "~+, ~- and ~1 hide which file is read"
	}
	if strings.Contains(p, "://") {
		return "openssl and others download it from there"
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || reWinPath.MatchString(p) {
		if !st.spend(lookupCost(p)) {
			return roTooMany
		}
		return aiReadDenied(p)
	}
	for _, d := range st.dirs {
		full := strings.TrimSuffix(d, "/") + "/" + p
		why, known := st.seen[full]
		if !known {
			if !st.spend(lookupCost(full)) {
				return roTooMany
			}
			why = aiReadDenied(full)
			if st.seen == nil {
				st.seen = map[string]string{}
			}
			st.seen[full] = why
		}
		if why != "" {
			return why
		}
	}
	return ""
}

// reTildeDir matches the names of the folders a shell was in before: ~- and ~0 are not a home.
var reTildeDir = regexp.MustCompile(`^~[-+0-9]`)

// chdir follows a cd. sure says that the rest of the line runs only when cd worked, in this
// same shell; otherwise the old folders stay possible.
func (st *roState) chdir(to string, sure bool) string {
	switch {
	case strings.HasPrefix(to, "-") || reTildeDir.MatchString(to):
		return "cd " + to + " hides the folder"
	case to == "":
		to = "~"
	}
	if len(st.dirs[0])+len(to) > maxDirLength {
		return "too many folders"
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
// folder without secrets, or --include patterns that cannot match one. advice says what else the
// command could do.
func (st *roState) deniedTree(dir string, include, exclude, excludeDirs []string, advice string) string {
	if why := st.denied(dir); why != "" {
		return dir + ": " + why
	}
	full := []string{dir}
	if !strings.HasPrefix(dir, "/") && !strings.HasPrefix(dir, "~") {
		full = nil
		for _, d := range st.dirs {
			full = append(full, strings.TrimSuffix(d, "/")+"/"+dir)
		}
	}
	home := roMayHoldHome(full) && !roConfigLeftOut(full, excludeDirs)
	for _, inc := range include {
		if !st.spend(10 + len(full)) { // a pattern is compared with every rule
			return roTooMany
		}
		if names, why := aiIncludeDenied(inc, exclude, full, home, st.lines); len(names) > 0 {
			hint := ""
			// config.yml is a secret in ~/.config only: leaving out that folder keeps the others
			others, _ := aiIncludeDenied(inc, exclude, full, false, st.lines)
			for _, n := range others {
				if strings.HasPrefix(n, "*") && globMatch(n, inc, false) { // --exclude would leave nothing
					return dir + ": " + why
				}
				hint += " --exclude=" + shellQuote(n)
			}
			if len(others) < len(names) {
				hint += " --exclude-dir=.config"
			}
			return "the pattern " + inc + " also matches " + strings.Join(names, ", ") + " (" + why + "): use grep -r --include=" + shellQuote(inc) + hint
		}
	}
	if len(include) > 0 {
		return ""
	}
	for _, f := range full {
		for _, p := range aiPathForms(f) {
			if !roPlainTree(p) {
				return "reading all of " + dir + " may also read keys, passwords or .env files: " + advice
			}
		}
	}
	return ""
}

// roMayHoldHome reports whether one of the folders can hold somebody's ~/.config: everything but
// the folders of the system.
func roMayHoldHome(dirs []string) bool {
	for _, d := range dirs {
		for _, p := range aiPathForms(d) {
			if !oneOf(p, "/etc", "/usr", "/var/log") && !strings.HasPrefix(p, "/etc/") && !strings.HasPrefix(p, "/var/log/") &&
				(!strings.HasPrefix(p, "/usr/") || strings.HasPrefix(p, "/usr/home")) {
				return true
			}
		}
	}
	return false
}

// roConfigLeftOut reports whether grep --exclude-dir keeps a search in dirs out of every ~/.config.
// It does not when the search starts in one: grep only compares the last name of that folder.
func roConfigLeftOut(dirs, excludeDirs []string) bool {
	for _, d := range dirs {
		if hasGlob(d) || strings.Contains(strings.ToLower(d)+"/", "/.config/") {
			return false
		}
	}
	return oneOf(".config", excludeDirs...)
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

const (
	roElsewhere = iota
	roAbove     // the search starts above the folder and comes to it
	roInside    // it starts in the folder
)

// roReach says where a search in dirs stands towards the folder in which the names of a rule
// start to vary: /var/lib/cloud for /var/lib/cloud/**/part-*.
func roReach(dirs []string, rule string) int {
	known, _, _ := strings.Cut(rule, "*")
	split := func(p string) []string { return strings.FieldsFunc(p, func(c rune) bool { return c == '/' }) }
	folder := split(known[:strings.LastIndex(known, "/")+1])
	reach := roElsewhere
	for _, d := range dirs {
		for _, p := range aiPathForms(d) {
			if !strings.HasPrefix(p, "/") {
				continue
			}
			parts := split(p)
			same := true
			for i := range min(len(parts), len(folder)) {
				same = same && globsOverlap(folder[i], parts[i], false)
			}
			switch {
			case same && len(parts) >= len(folder):
				return roInside
			case same:
				reach = roAbove
			}
		}
	}
	return reach
}

// aiIncludeDenied returns the sensitive file names a pattern (grep --include, find -name) can
// match and that no pattern of exclude leaves out, and why the first of them is sensitive. dirs
// are the folders of the search; home tells whether it can come to a home folder, lines whether
// WRM recognises the passwords in what the search shows.
func aiIncludeDenied(pattern string, exclude, dirs []string, home, lines bool) (names []string, why string) {
	// *.conf is not id_rsa.conf
	plain := roPlainName(pattern) || oneOf(path.Ext(pattern), ".yml", ".yaml", ".json")
	for _, r := range aiReadRules() {
		if !home && strings.HasPrefix(r.Pattern, "**/.config/") {
			continue
		}
		if lines && !slices.ContainsFunc(dirs, func(d string) bool { return !aiOnlyByType(r, d, pattern) }) {
			continue
		}
		name := r.Pattern[strings.LastIndex(r.Pattern, "/")+1:]
		if !r.Base && strings.HasPrefix(r.Pattern, "/") { // a fixed place such as /etc/mysql/debian.cnf
			switch reach := roReach(dirs, r.Pattern); {
			case reach == roElsewhere, reach == roAbove && strings.HasPrefix(name, "*"):
				// *.conf in all of /etc is asked for its many harmless files
				continue
			case name == "**": // everything in it
				names, why = append(names, "*"), nonEmpty(why, r.Why)
				continue
			}
		}
		base := name
		if plain {
			base = strings.TrimRight(base, "*")
		}
		if strings.Trim(base, "*") == "" || !globsOverlap(base, pattern, false) || oneOf(name, names...) {
			continue
		}
		left := false
		for _, x := range exclude {
			// a * of x also covers a * of the name: .env* leaves out .env.*
			left = left || x == name || !strings.ContainsAny(x, "?[\\") && globMatch(x, name, false)
		}
		if !left {
			names, why = append(names, name), nonEmpty(why, r.Why)
		}
	}
	return names, why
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
	st.showsLines(oneOf(name, "grep", "egrep", "fgrep", "cat") && !c.has("-o", "--only-matching"))
	ended := false
	for _, a := range args {
		ended = ended || a.Text == "--"
	}
	switch {
	case roBlind[name], ended && spec.operands == roNames && !oneOf(name, "find", "tree", "unzip"),
		oneOf(name, "grep", "egrep", "fgrep", "zgrep") && c.has("-l", "-L", "-c", "-q"),
		oneOf(name, "docker", "podman") && c.pos(0) == "inspect":
		return ""
	}
	switch {
	case spec.operands != roFiles && !roFeedable[name], oneOf(name, "uniq", "xxd"): // uniq a b writes b
		return "WRM cannot see which words xargs adds: run it without xargs"
	case spec.operands == roChecked && len(c.Pos) == 0 && !c.has("-e", "-f", "--expression", "--regexp", "--file"):
		return "the pattern or the program must be written before the files xargs adds"
	case st.piped == nil || xargs.has("-a", "--arg-file"):
		return "WRM cannot see which files xargs passes on"
	}
	piped, _, inner, why := st.unwrap(st.piped.words())
	finder := ""
	if why == "" && inner == nil {
		finder, _ = cmdName(piped[0].Text)
	}
	if finder != "find" {
		return "WRM cannot see which files xargs passes on: let find name them (find <folder> -type f -print0 | xargs -0 …)"
	}
	f, why := roCommands["find"].parse(piped[1:])
	switch {
	case why != "":
		return "find: " + why
	case !f.has("-print0") || !xargs.has("-0", "--null"):
		return "names with spaces fall apart: end find with -print0 and start xargs with -0"
	case xargs.has("-d", "--delimiter", "-E"):
		return "leave out the options of xargs that divide the names"
	case f.has("-print", "-printf", "-ls"):
		return "find must print only the names it found: leave out -print, -printf and -ls"
	case f.has("-L", "-H", "-follow"):
		return "find must not follow links here: leave out -L, -H and -follow"
	}
	for _, r := range xargs.vals("-I") {
		for _, a := range args {
			if a.Text != r && strings.Contains(a.Text, r) {
				return a.Text + " may lead out of the folder find looked in: use " + r + " as a word of its own"
			}
		}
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
		if strings.HasPrefix(r, "-") {
			return "the names " + r + " begins may count as options"
		}
		if why := st.deniedTree(r, names, nil, nil, "name a subfolder of /var/log or /etc, or add -name '*.log' (or another pattern) to find"); why != "" {
			return why
		}
	}
	return ""
}

// roFeedable are commands that look at their files themselves and may still get them from
// find: their first word is a pattern or a program, the rest are files.
var roFeedable = map[string]bool{"grep": true, "egrep": true, "fgrep": true, "zgrep": true, "bzgrep": true, "xzgrep": true,
	"sed": true, "awk": true, "gawk": true, "mawk": true, "nawk": true, "jq": true}
