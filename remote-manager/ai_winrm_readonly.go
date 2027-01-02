package main

import (
	"regexp"
	"strings"
	"unicode"
)

// ─── AI: READ-ONLY POWERSHELL ───────────────────────
//
// The same idea as for the shell (ai_readonly.go): a script is read-only only when WRM can read
// it word by word like PowerShell does, and when every command, parameter and argument of it is
// in the tables below. What is not in a table asks. When you add a parameter, read its
// documentation first: it must not write a file, name another computer, start anything, wait for
// ever or show a secret.

// psWord is one argument: its elements (a, b is one argument with two), without quotes.
type psWord struct {
	Vals   []string
	Param  string // -Name (without the dash), when it is a parameter
	Quoted bool   // starts with a quote
}

// psStage is one command of a pipeline.
type psStage struct {
	Text  string // as written
	Words []psWord
	Why   string // why it is not read-only ("" when it is)
}

// psTypographic says that PowerShell reads r as a quote or a dash although it is not ' " or -:
// 'a’; Stop-Computer; ‘b' is three statements.
func psTypographic(r rune) bool {
	return r >= 0x2013 && r <= 0x2015 || r >= 0x2018 && r <= 0x201F
}

// psQuote quotes a value as a PowerShell single-quoted string. PowerShell ends such a string at
// every kind of single quote, and a doubled one stands for itself.
func psQuote(v string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range v {
		if r == '\'' || r >= 0x2018 && r <= 0x201B {
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// psPlain writes a script the way PowerShell understands it, for the checks that look for
// destructive commands: ordinary quotes and dashes, no escape characters inside words.
func psPlain(script string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0x2013 && r <= 0x2015:
			return '-'
		case r >= 0x2018 && r <= 0x201B:
			return '\''
		case r >= 0x201C && r <= 0x201F:
			return '"'
		case r == '`':
			return -1
		case unicode.IsSpace(r) && r != '\n' && r != '\r':
			return ' '
		}
		return r
	}, script)
}

// psUnsafe characters make a script more than a plain pipeline of commands.
const psUnsafe = "$;&{}()[]`<>@#\r\n"

// psParse splits a script into the commands of its pipeline and their words. The second result
// says why it is not a plain pipeline.
func psParse(script string) ([]psStage, string) {
	const complex = "it uses variables, script blocks, sub-expressions, redirections or several statements"
	rs := []rune(strings.TrimSpace(script))
	var stages []psStage
	var words []psWord
	var word psWord
	var text strings.Builder
	in, comma := false, false // inside a word; a comma waits for the next element
	begin, start := 0, 0
	odd := "" // a word that WRM would split in another way than PowerShell
	endWord := func(end int) {
		if !in {
			return
		}
		in = false
		v := text.String()
		text.Reset()
		if comma {
			comma = false
			if rs[start] == '-' && !unicode.IsDigit(rs[min(start+1, len(rs)-1)]) {
				odd = "it has a list with a parameter in it" // a,-x:b is a list and one more word
			}
			last := &words[len(words)-1]
			last.Vals = append(last.Vals, v)
			return
		}
		word.Vals = []string{v}
		if raw := string(rs[start:end]); !word.Quoted && len(raw) > 1 && raw[0] == '-' && (raw[1] == '_' || raw[1] >= 'A' && raw[1] <= 'z' || raw[1] >= 0x80) {
			word.Param = v[1:]
		}
		words = append(words, word)
		word = psWord{}
	}
	endStage := func(end int) string {
		endWord(end)
		if len(words) == 0 || comma {
			return "it has an empty pipeline stage"
		}
		stages = append(stages, psStage{Text: strings.TrimSpace(string(rs[begin:end])), Words: words})
		words, begin = nil, end+1
		return ""
	}
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		if psTypographic(c) {
			return nil, "it has a typographic quote or dash (" + string(c) + "), which PowerShell reads like an ordinary one: write ' \" or -"
		}
		begins := func() {
			if !in {
				in, start = true, i
			}
		}
		switch {
		case c == ' ' || c == '\t':
			endWord(i)
		case c == '|':
			if why := endStage(i); why != "" {
				return nil, why
			}
		case c == ',':
			endWord(i)
			if len(words) == 0 || comma || words[len(words)-1].Param != "" && !strings.Contains(words[len(words)-1].Param, ":") {
				return nil, "it has a comma WRM does not understand"
			}
			comma = true
		case c == '\'' || c == '"':
			if !in && !comma {
				word.Quoted = true
			}
			if in && rs[start] == '-' && !strings.HasSuffix(text.String(), ":") {
				return nil, "it has a quote inside a parameter name"
			}
			begins()
			j := i + 1
			for ; j < len(rs); j++ {
				r := rs[j]
				if psTypographic(r) || unicode.IsControl(r) && r != '\t' {
					return nil, "it has a typographic quote, a typographic dash or a control character inside a string"
				}
				if r == c {
					if j+1 < len(rs) && rs[j+1] == c { // a doubled quote inside the string
						j++
					} else {
						break
					}
				}
				if c == '"' && (r == '$' || r == '`') {
					return nil, "it has a double-quoted string with a variable"
				}
				text.WriteRune(r)
			}
			if j >= len(rs) {
				return nil, "it cannot be parsed (unbalanced quotes)"
			}
			// 'a'b are two words, 'a'.Length calls into .NET
			if i = j; i+1 < len(rs) && !strings.ContainsRune(" \t|,", rs[i+1]) {
				return nil, "text follows a quoted string directly"
			}
		case strings.ContainsRune(psUnsafe, c):
			return nil, complex
		case c > unicode.MaxASCII && !unicode.IsLetter(c) && !unicode.IsDigit(c) && !unicode.IsMark(c), c < ' ', c == 0x7f:
			return nil, "it has an unusual character outside quotes"
		default:
			begins()
			text.WriteRune(c)
		}
	}
	if why := nonEmpty(endStage(len(rs)), odd); why != "" {
		return nil, why
	}
	return stages, ""
}

// ─── cmdlets ─────────────────────────────────────────

type psKind int

const (
	psFlag    psKind = iota + 1 // no value
	psValue                     // text
	psPath                      // a path; only names, sizes and rights are shown
	psContent                   // a file whose content is shown
	psText                      // text that is searched for: nothing of it names anything
)

// psSpec holds the reading parameters of a cmdlet.
type psSpec struct {
	kinds map[string]psKind // parameter → kind
	names map[string]string // parameter or alias, lower case → parameter
	pos   []string          // the parameters that are given without a name, in their order
	rest  bool              // any number of words without a name (Write-Output a b c)
	fed   bool              // may read what the command before it in the pipeline returns
	files bool              // the same, but only files and folders listed by Get-ChildItem
	ad    bool              // Active Directory: some attributes are passwords
	check func(c *psCall) string
}

type psCall struct {
	vals map[string][]string
}

func (c *psCall) has(name string) bool { _, ok := c.vals[name]; return ok }

// psCommon are parameters every cmdlet has.
const psCommon = " ErrorAction|EA= WarningAction|WA= Verbose|VB"

// psElsewhere are parameters that reach another computer, use another account, go on in the
// background, never end or write a file. PowerShell accepts abbreviations, so a shortened name
// that could be one of these is refused.
var psElsewhere = strings.Fields("computername cn machinename server session pssession cimsession credential authentication connectionuri vmname containerid " +
	"asjob throttlelimit wait continuous stream outfile outputpath logpath outvariable outbuffer pipelinevariable errorvariable warningvariable informationvariable " +
	"repair install remove begin process end source protocol impersonation proxy")

var psCmdlets = map[string]*psSpec{}

// psAdd adds cmdlets and their aliases with the same parameters. pos names the positional
// parameters. A parameter is written Name (a switch), Name= (text), Name=/ (a path), Name=< (a
// file that is read) or Name=* (text to look for), with its aliases after a bar: Tail|Last=.
// +fed, +files, +rest and +ad set the fields of the same name.
func psAdd(names, pos, params string, check func(c *psCall) string) {
	s := &psSpec{kinds: map[string]psKind{}, names: map[string]string{}, pos: strings.Fields(strings.ToLower(pos)), check: check}
	for _, tok := range strings.Fields(params + psCommon) {
		switch tok {
		case "+fed":
			s.fed = true
			continue
		case "+files":
			s.files = true
			continue
		case "+rest":
			s.rest = true
			continue
		case "+ad":
			s.ad = true
			continue
		}
		kind := psFlag
		body, mark, value := strings.Cut(strings.ToLower(tok), "=")
		if value {
			kind = map[string]psKind{"": psValue, "/": psPath, "<": psContent, "*": psText}[mark]
		}
		all := strings.Split(body, "|")
		if kind == 0 || s.kinds[all[0]] != 0 {
			panic("PowerShell table: " + tok + " of " + names)
		}
		s.kinds[all[0]] = kind
		for _, n := range all {
			if s.names[n] != "" {
				panic("PowerShell table: " + n + " twice in " + names)
			}
			s.names[n] = all[0]
		}
	}
	for _, p := range s.pos {
		if s.kinds[p] == 0 {
			panic("PowerShell table: position " + p + " of " + names)
		}
	}
	for _, n := range strings.Fields(strings.ToLower(names)) {
		if psCmdlets[n] != nil {
			panic("PowerShell table: " + n + " twice")
		}
		psCmdlets[n] = s
	}
}

// param finds the parameter a (possibly shortened) name stands for.
func (s *psSpec) param(name string) (string, string) {
	n := strings.ToLower(name)
	for _, r := range name {
		if r > unicode.MaxASCII {
			return "", "the parameter -" + name + " has an unusual letter"
		}
	}
	if p := s.names[n]; p != "" {
		return p, ""
	}
	found := ""
	for full, p := range s.names {
		if strings.HasPrefix(full, n) && p != found {
			if found != "" {
				return "", "the parameter -" + name + " can mean several: write it in full"
			}
			found = p
		}
	}
	if found != "" {
		for _, e := range psElsewhere {
			if strings.HasPrefix(e, n) && s.names[e] == "" {
				return "", "the parameter -" + name + " can also mean -" + e + ": write it in full"
			}
		}
		return found, ""
	}
	return "", "the parameter -" + name + " is not on the list of reading parameters"
}

// parse reads the parameters of a call and checks its paths.
func (s *psSpec) parse(words []psWord) (*psCall, string) {
	c := &psCall{vals: map[string][]string{}}
	set := func(p string, vals []string) string {
		if c.has(p) {
			return "-" + p + " is given twice"
		}
		c.vals[p] = vals
		for _, v := range vals {
			if why := psWordDenied(v, s.kinds[p]); why != "" {
				return why
			}
			if s.ad && reADSecret.MatchString(v) || s.ad && p == "properties" && strings.Contains(v, "*") {
				return v + " may show passwords stored in Active Directory: name the properties you need"
			}
		}
		return ""
	}
	var free []psWord
	for i := 0; i < len(words); i++ {
		w := words[i]
		if w.Param == "" {
			free = append(free, w)
			continue
		}
		name, val, colon := strings.Cut(w.Param, ":")
		p, why := s.param(name)
		if why != "" {
			return nil, why
		}
		vals := append([]string{val}, w.Vals[1:]...)
		switch flag := s.kinds[p] == psFlag; {
		case colon && (flag || val == ""), flag && len(w.Vals) > 1:
			return nil, "-" + name + " is used in a way WRM does not understand"
		case flag:
			vals = nil
		case !colon:
			if i++; i >= len(words) || words[i].Param != "" {
				return nil, "-" + name + " needs a value"
			}
			vals = words[i].Vals
		}
		if why := set(p, vals); why != "" {
			return nil, why
		}
	}
	// words without a name go to the positional parameters that are not named yet
	next := 0
	for _, w := range free {
		for next < len(s.pos) && c.has(s.pos[next]) {
			next++
		}
		if next >= len(s.pos) {
			if !s.rest {
				return nil, "unexpected " + w.Vals[0]
			}
			for _, v := range w.Vals {
				if why := psWordDenied(v, psValue); why != "" {
					return nil, why
				}
			}
			continue
		}
		if why := set(s.pos[next], w.Vals); why != "" {
			return nil, why
		}
	}
	return c, ""
}

// ─── paths ───────────────────────────────────────────

var (
	reADSecret     = regexp.MustCompile(`(?i)admpwd|laps|managedpassword|recoverypassword|userpassword|unicodepwd|supplementalcredentials`)
	rePSDrive      = regexp.MustCompile(`(?i)^([a-z]|hklm|hkcu|cert|env|wsman):`)
	rePSLocalWSMan = regexp.MustCompile(`(?i)^wsman:\\?(localhost(\\|$)|$)`)
)

// psRegistrySecrets are registry keys whose values are passwords or private keys.
var psRegistrySecrets = []string{
	`hklm:\sam\sam`, `hklm:\security\*`,
	`hklm:\software\microsoft\windows nt\currentversion\winlogon`, // DefaultPassword of an automatic logon
	`hklm:\system\*\services\snmp\parameters\validcommunities`,
	`hkcu:\software\simontatham\putty\sessions\*`, `hkcu:\software\martin prikryl\winscp 2\sessions\*`, `hkcu:\software\openssh\agent\keys\*`,
	`hklm:\software\realvnc\winvnc4`, `hklm:\software\tightvnc\server`, `hklm:\software\orl\winvnc3`,
	`hklm:\software\wow6432node\realvnc\winvnc4`, `hklm:\software\wow6432node\tightvnc\server`, `hklm:\software\wow6432node\orl\winvnc3`,
}

// psCleanPath writes a path the way the checks compare it: backslashes, single, no spaces around.
func psCleanPath(v string) string {
	v = strings.ReplaceAll(strings.TrimSpace(v), "/", `\`)
	for strings.Contains(v, `\\`) {
		v = strings.ReplaceAll(v, `\\`, `\`)
	}
	return strings.TrimPrefix(v, `.\`)
}

// psWordDenied says why an argument may not be used.
func psWordDenied(v string, kind psKind) string {
	t := strings.ReplaceAll(strings.TrimSpace(v), "/", `\`)
	path := kind == psPath || kind == psContent
	switch {
	case kind == psText:
		return ""
	case strings.HasPrefix(t, `\\`), path && strings.HasPrefix(t, `\?`):
		return v + " names another computer"
	case !path:
		return ""
	}
	switch {
	case strings.Contains(v, "::"):
		return v + ": write the path without a provider name"
	case strings.Contains(v, "`"):
		return v + " has an escape character, which hides the name"
	}
	p := psCleanPath(v)
	if i := strings.Index(p, ":"); i >= 0 {
		if !rePSDrive.MatchString(p) || strings.Contains(p[i+1:], ":") {
			return v + " is not a path on a drive WRM knows"
		}
		if len(p[:i]) > 1 {
			if strings.HasPrefix(strings.ToLower(p), "wsman") && !rePSLocalWSMan.MatchString(p) {
				return v + " may be another computer"
			}
			if kind == psContent && strings.EqualFold(p[:i], "env") {
				return v + " shows a variable without its name, and it may be a secret: use Get-ChildItem env:"
			}
			return psRegistryDenied(p, 0)
		}
	}
	if kind == psContent {
		return psContentDenied(v)
	}
	return ""
}

// psRegistryDenied reports whether a registry path is, or shows, a key with passwords. deep is
// how many levels of keys below it are shown too, with their values.
func psRegistryDenied(p string, deep int) string {
	have := strings.Split(strings.TrimSuffix(strings.ToLower(psCleanPath(p)), `\`), `\`)
	if oneOf("..", have...) {
		return p + " hides the key"
	}
	for _, s := range psRegistrySecrets {
		key := strings.Split(s, `\`)
		same := len(have)+deep >= len(key)
		for i := 0; i < min(len(have), len(key)) && same; i++ {
			same = have[i] == key[i] || (hasGlob(have[i]) || hasGlob(key[i])) && globsOverlap(have[i], key[i], false)
		}
		if same {
			return p + " may show passwords stored in the registry (" + s + ")"
		}
	}
	return ""
}

// psPlainExt are file types WRM expects no secrets in. Settings (.config, .xml, .ini, .json) are
// not among them: a name in full is compared with the list of secret files, a wildcard cannot be.
var psPlainExt = strings.Fields(".log .txt .csv .md .out .err .trace .html .htm .css .js .ps1 .psm1 .psd1 .bat .cmd .vbs .cs .sql")

func psPlainPattern(name string) bool {
	i := strings.LastIndex(name, ".")
	return i >= 0 && oneOf(strings.ToLower(name[i:]), psPlainExt...)
}

// psContentDenied says why the content of a file must not be shown without asking.
func psContentDenied(v string) string {
	p := psCleanPath(v)
	for i, part := range strings.Split(p, `\`) {
		switch {
		case part == "..", part == "." && i > 0:
			return v + ": use a path without . or .. components"
		case reWinShortName.MatchString(part):
			return v + ": use the long file name"
		case strings.TrimRight(part, ". ") != part && part != ".":
			return v + ": a name must not end with a dot or a space"
		}
	}
	if why := aiWinReadDenied(p); why != "" {
		return v + " may hold secrets (" + why + ")"
	}
	if dir := p[:strings.LastIndex(p, `\`)+1]; hasGlob(p) && (!psPlainPattern(p) || hasGlob(dir) && strings.HasSuffix(strings.ToLower(p), ".txt")) {
		return v + " may match a file with secrets: end the pattern with a type such as *.log"
	}
	return ""
}

// ─── the pipeline ────────────────────────────────────

var (
	psListing = strings.Fields("get-childitem gci dir ls get-item gi")
	psShaping = strings.Fields("select-object select sort-object sort where-object where ?")
	// psTexts return text: a search after them looks at that text, not at a file they name
	psTexts = strings.Fields("get-content gc cat type select-string sls out-string write-output echo convertto-json convertto-csv convertto-html convertto-xml")
	// psReaders show the content of files
	psReaders = strings.Fields("get-content gc cat type select-string sls")
)

func (s *psStage) name() string { return strings.ToLower(s.Words[0].Vals[0]) }

// native returns the program a stage runs (nil for a cmdlet).
func (s *psStage) native() *psNative {
	name, exe := strings.CutSuffix(s.name(), ".exe")
	if n := psNatives[name]; n != nil && (exe || !n.exe) {
		return n
	}
	return nil
}

// psClassifyStage says why the stage at index i is not read-only.
func psClassifyStage(stages []psStage, i int, calls []*psCall) string {
	w := stages[i].Words
	name, cmd := stages[i].name(), w[0].Vals[0]
	if len(w[0].Vals) != 1 || w[0].Quoted || w[0].Param != "" {
		return "it does not start with a command"
	}
	if n := stages[i].native(); n != nil {
		if i > 0 && !n.fed {
			return cmd + " does not read a pipeline"
		}
		return n.denied(cmd, w[1:], i > 0)
	}
	s := psCmdlets[name]
	switch {
	case s == nil && psNatives[name] != nil:
		return cmd + " is another command in PowerShell: write " + name + ".exe"
	case s == nil && strings.ContainsAny(name, `\/:.`):
		return cmd + " is a path, a program or a module-qualified command"
	case s == nil:
		return cmd + " is not on the list of reading commands"
	}
	c, why := s.parse(w[1:])
	if why == "" && s.check != nil {
		why = s.check(c)
	}
	reader := oneOf(name, psReaders...)
	if why == "" && oneOf(name, psListing...) {
		deep := 1 // the values of the keys in it
		if c.has("recurse") || c.has("depth") {
			deep = 99
		}
		for _, p := range c.paths() {
			if why == "" && len(psCleanPath(p)) > 2 && psCleanPath(p)[1] != ':' && rePSDrive.MatchString(psCleanPath(p)) {
				why = psRegistryDenied(p, deep)
			}
		}
	}
	if why == "" && i == 0 && reader && len(c.paths()) == 0 {
		why = "it needs a file"
	}
	if why != "" {
		return cmd + ": " + why
	}
	calls[i] = c
	if i == 0 || s.fed {
		return ""
	}
	// What the objects of the pipeline name counts like an argument: a file, a computer.
	if !s.files {
		return cmd + " takes its input from the pipeline, and WRM cannot see what that names"
	}
	from, expanded := i-1, false
	for ; from > 0 && oneOf(stages[from].name(), psShaping...); from-- {
		if c := calls[from]; c == nil {
			return cmd + ": WRM cannot see which files " + stages[from].name() + " passes on"
		} else if p := c.vals["expandproperty"]; p != nil && !strings.EqualFold(p[0], "FullName") {
			expanded = true
		}
	}
	src := &stages[from]
	listed := oneOf(src.name(), psListing...)
	switch {
	case oneOf(name, "select-string", "sls") && (src.native() != nil || oneOf(src.name(), psTexts...) || expanded && !listed):
		return ""
	case oneOf(name, "select-string", "sls") && !listed:
		return cmd + " would read the files the objects name: put Out-String -Stream before it"
	case !listed || from != 0 || expanded:
		return cmd + ": WRM cannot see which files " + src.name() + " passes on"
	case reader:
		if why := psListingDenied(calls[0]); why != "" {
			return cmd + ": " + why
		}
	}
	return ""
}

func (c *psCall) paths() []string {
	return append(append([]string{}, c.vals["path"]...), c.vals["literalpath"]...)
}

// psListingDenied says why the files a Get-ChildItem lists may not be read as a whole: a
// pattern such as *.log must limit them.
func psListingDenied(c *psCall) string {
	const hint = "add -Filter *.log (or another plain type), or use win_files with grep"
	if c == nil {
		return hint
	}
	deep := c.has("recurse") || c.has("depth")
	plain := func(pattern string) bool {
		// the history of PowerShell is a text file somewhere below C:\Users
		return psPlainPattern(pattern) && !(deep && strings.HasSuffix(strings.ToLower(pattern), ".txt"))
	}
	limited := false
	for _, k := range []string{"filter", "include"} {
		all := len(c.vals[k]) > 0
		for _, v := range c.vals[k] {
			all = all && plain(v)
		}
		limited = limited || all
	}
	paths := c.paths()
	if len(paths) == 0 {
		paths = []string{"."}
	}
	for _, p := range paths {
		f := psCleanPath(p)
		switch {
		case limited:
			f = strings.TrimRight(f, `\*`) + `\x.log`
		case !plain(f):
			return "the files of " + p + " may hold secrets: " + hint
		}
		if why := psContentDenied(f); why != "" {
			return why
		}
	}
	return ""
}

// psJudge parses a script and judges every command of its pipeline.
func psJudge(script string) ([]psStage, string) {
	stages, why := psParse(script)
	if why != "" {
		return nil, why
	}
	calls := make([]*psCall, len(stages))
	for i := range stages {
		stages[i].Why = psClassifyStage(stages, i, calls)
	}
	return stages, ""
}

// psClassify says whether a script only reads: a pipeline of the commands of the tables with
// plain arguments. Variables, script blocks, sub-expressions, redirections, calls and anything
// WRM cannot see through make it a change, so it asks.
func psClassify(script string) roVerdict {
	if strings.TrimSpace(script) == "" {
		return roVerdict{Reason: "empty"}
	}
	stages, why := psJudge(script)
	if why != "" {
		return roVerdict{Reason: why}
	}
	for _, s := range stages {
		if s.Why != "" {
			return roVerdict{Reason: s.Why}
		}
	}
	// gci env:DB_PASSWORD | select -ExpandProperty Value shows the value without its name
	if env := reEnvDrive.FindStringIndex(script); env != nil && reTakesValue.MatchString(script[env[1]:]) {
		return roVerdict{Reason: "it may show the value of a variable without its name, and it may be a secret"}
	}
	return roVerdict{ReadOnly: true}
}

var (
	reEnvDrive   = regexp.MustCompile(`(?i)\benv:`)
	reTakesValue = regexp.MustCompile(`(?i)\|.*(\bv[a-z]*\b|[*?\[])|-name\b`)
)

// psSecretNamed returns the first word of a script that names a file with secrets.
func psSecretNamed(script string) (string, string) {
	for _, w := range strings.FieldsFunc(psPlain(script), func(r rune) bool { return strings.ContainsRune(" \t\r\n'\"(),;|{}", r) }) {
		if why := aiWinReadDenied(psCleanPath(w)); why != "" {
			return w, why
		}
	}
	return "", ""
}

// ─── programs ────────────────────────────────────────

// psNative is a program: its options and other words.
type psNative struct {
	exe   bool           // only with .exe: sc is Set-Content in Windows PowerShell, where is Where-Object
	fed   bool           // may read what the command before it in the pipeline prints
	opts  *regexp.Regexp // options in full, without the / or -
	value *regexp.Regexp // options whose value is the next word
	words *regexp.Regexp // what the other words must look like, joined with spaces ("" = none)
	check func(opts, words []string, fed bool) string
}

func (n *psNative) denied(name string, args []psWord, fed bool) string {
	var opts, words []string
	for i := 0; i < len(args); i++ {
		v := args[i].Vals[0]
		if len(args[i].Vals) != 1 || strings.ContainsAny(v, "\"\t") || v == "" {
			return name + ": unexpected " + strings.Join(args[i].Vals, ", ")
		}
		if why := psWordDenied(v, psValue); why != "" {
			return name + ": " + why
		}
		if v[0] != '/' && v[0] != '-' {
			words = append(words, v)
			continue
		}
		o := strings.ToLower(v[1:])
		switch {
		case n.value != nil && n.value.MatchString(o):
			if i++; i >= len(args) || len(args[i].Vals) != 1 || strings.ContainsAny(args[i].Vals[0], "\"\t") || psWordDenied(args[i].Vals[0], psValue) != "" || strings.HasPrefix(args[i].Vals[0], "/") {
				return name + ": " + v + " needs a value"
			}
		case n.opts == nil || !n.opts.MatchString(o):
			return name + ": the option " + v + " is not on the list of reading options"
		}
		opts = append(opts, o)
	}
	if w := strings.ToLower(strings.Join(words, " ")); n.words == nil && w != "" || n.words != nil && !n.words.MatchString(w) {
		return name + " " + strings.Join(words, " ") + " may change the system"
	}
	if n.check != nil {
		if why := n.check(opts, words, fed); why != "" {
			return name + ": " + why
		}
	}
	return ""
}

func psRe(s string) *regexp.Regexp { return regexp.MustCompile(`^(?:` + s + `)$`) }

func psOptNeeded(why string, names ...string) func(opts, words []string, fed bool) string {
	return func(opts, _ []string, _ bool) string {
		for _, o := range opts {
			if oneOf(o, names...) {
				return ""
			}
		}
		return why
	}
}

const psName = `[\pL\pN_.$][\pL\pN_.$ @-]*` // a service, share or account

var psNatives = map[string]*psNative{
	"hostname":    {},
	"whoami":      {opts: psRe(`all|user|groups|priv|claims|logonid|upn|fqdn|nh`), value: psRe(`fo`)},
	"ipconfig":    {opts: psRe(`all|allcompartments|displaydns`)},
	"netstat":     {opts: psRe(`[abefnoqrstxy]+`), value: psRe(`p`)}, // a number repeats for ever
	"route":       {opts: psRe(`4|6`), words: psRe(`print( [0-9.*]+)?`)},
	"arp":         {opts: psRe(`a|g|v`), value: psRe(`n`), words: psRe(`|[0-9.]+`), check: psOptNeeded("only arp -a is read-only", "a", "g")},
	"tasklist":    {opts: psRe(`v|svc|m|nh|apps`), value: psRe(`fo|fi`), words: psRe(`|[\w.*-]+`)},
	"systeminfo":  {opts: psRe(`nh`), value: psRe(`fo`)},
	"driverquery": {opts: psRe(`v|si|nh`), value: psRe(`fo`)},
	"getmac":      {opts: psRe(`v|nh`), value: psRe(`fo`)},
	"gpresult":    {opts: psRe(`r|v|z|scope:(user|computer)`), value: psRe(`scope|user`), check: psOptNeeded("only gpresult /r, /v and /z are read-only", "r", "v", "z")},
	"quser":       {words: psRe(`|` + psName)},
	"qwinsta":     {opts: psRe(`mode|flow|connect|counter|vm`), words: psRe(`|` + psName)},
	"query":       {opts: psRe(`mode|flow|connect|counter|vm`), words: psRe(`(user|session|process)( ` + psName + `)?`)},
	"ping":        {opts: psRe(`a|f|4|6`), value: psRe(`n|l|i|w`), words: psRe(`[\w.:%-]+`), check: psLookup}, // -t never ends
	"tracert":     {opts: psRe(`d|4|6`), value: psRe(`h|w`), words: psRe(`[\w.:%-]+`), check: psLookup},
	"pathping":    {opts: psRe(`n|4|6`), value: psRe(`h|q|p|w`), words: psRe(`[\w.:%-]+`), check: psLookup},
	"nslookup":    {opts: psRe(`(type|query|querytype|q|timeout|retry|port)=\w+|debug|nodebug`), words: psRe(`[\w.:%-]+( [\w.:%-]+)?`), check: psLookup},
	"findstr": {fed: true, opts: psRe(`[belrixvnmop]+|c:.+`), words: psRe(`|.+`), check: func(opts, words []string, fed bool) string {
		n := 1
		for _, o := range opts {
			if strings.HasPrefix(o, "c:") {
				n = 0
			}
		}
		if !fed || len(words) != n {
			return "only to filter the output of the command before it"
		}
		return ""
	}},
	"where": {exe: true, opts: psRe(`q|f|t`), value: psRe(`r`), words: psRe(`[\w.*? -]+`)},
	"net": {opts: psRe(`domain`), words: psRe(`(statistics|stats)( (server|workstation))?|accounts|config( (server|workstation))?|session|file|start|use|view|` +
		`(share|user|localgroup|group)( ` + psName + `)?`), check: func(_, words []string, _ bool) string {
		if len(words) > 2 { // net user bob <password>
			return "only one name can be given"
		}
		return ""
	}},
	"sc": {exe: true, words: psRe(`(query|queryex|qc|qdescription|qfailure|qtriggerinfo|qprivs|qsidtype|qprotection|sdshow|enumdepend|getdisplayname|getkeyname)( .+)?`)},
	"wevtutil": {opts: psRe(`(c|count|rd|reversedirection|f|format|q|query|e|element|uni|unicode|l|locale|ge|getevents|gm|getmessage):[^\\]*`),
		words: psRe(`(el|enum-logs|gl|get-log|gli|get-loginfo|qe|query-events|ep|enum-publishers|gp|get-publisher)( [\w ./()%-]+)?`)},
	"w32tm": {opts: psRe(`query|status|source|configuration|peers|verbose|tz`), check: psOptNeeded("only w32tm /query and /tz are read-only", "query", "tz")},
}
