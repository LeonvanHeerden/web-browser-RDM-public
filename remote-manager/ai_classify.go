package main

import (
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"unicode"
)

// ─── AI: READ-ONLY COMMAND CLASSIFIER ────────────────
//
// classifyReadOnly decides whether a command line only reads. It is an allowlist: a
// command is read-only when it parses cleanly (no substitution, here-document, group or
// background job), every simple command in it is a known reading command with options and
// words from its own list (ai_readonly.go, ai_readonly_table.go), no redirection writes
// anywhere but /dev/null, and no argument names a sensitive file (aiReadDenied). Anything
// else, including everything the classifier does not know, is "not read-only".

// hasOpt reports whether args holds a short option cluster (-abc) containing any of the
// letters, or one of the long options, also abbreviated (--recu for --recursive), as GNU
// tools accept them. The guard of destructive commands uses it.
func hasOpt(args []string, letters string, long ...string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if strings.HasPrefix(a, "--") {
			name := a
			if i := strings.Index(a, "="); i > 0 {
				name = a[:i]
			}
			for _, l := range long {
				if name == l || len(name) > 2 && strings.HasPrefix(l, name) {
					return true
				}
			}
			continue
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 && letters != "" {
			if strings.ContainsAny(a[1:], letters) {
				return true
			}
		}
	}
	return false
}

// positionals returns the arguments that are not options. takesValue lists options whose
// value is the next argument.
func positionals(args []string, takesValue ...string) []string {
	var out []string
	skip := false
	for i, a := range args {
		if skip {
			skip = false
			continue
		}
		if a == "--" {
			return append(out, args[i+1:]...)
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			for _, t := range takesValue {
				if a == t {
					skip = true
				}
			}
			continue
		}
		out = append(out, a)
	}
	return out
}

func oneOf(s string, list ...string) bool {
	for _, l := range list {
		if s == l {
			return true
		}
	}
	return false
}

// sedScriptReadOnly accepts sed scripts made of addresses, s/// with harmless flags and
// the printing / flow commands; w, W, e, r, R (files and commands) are refused.
func sedScriptReadOnly(s string) bool {
	rs := []rune(s)
	// part moves behind the delimiter that ends a regex or a replacement. In brackets the
	// delimiter is an ordinary character: s/[/]/x/ has the regex [/].
	part := func(i int, d rune, regex bool) int {
		for ; i < len(rs) && rs[i] != d; i++ {
			switch {
			case rs[i] == '\\':
				i++
			case regex && rs[i] == '[':
				if i = sedBracketEnd(rs, i); i < 0 {
					return -1
				}
			}
		}
		if i >= len(rs) {
			return -1
		}
		return i + 1
	}
	allowed := "0123456789,$!pPdDqQnNgGhHxlz=;{}~+ \t\n"
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '/' || c == '\\':
			// address regex: /re/ or \cREc
			d := '/'
			if c == '\\' {
				if i+1 >= len(rs) {
					return false
				}
				i++
				d = rs[i]
			}
			if strings.ContainsRune("[]\\\n", d) {
				return false
			}
			if i = part(i+1, d, true) - 1; i < 0 {
				return false
			}
			if i+1 < len(rs) && (rs[i+1] == 'I' || rs[i+1] == 'M') {
				i++
			}
		case c == 's' || c == 'y':
			if i+1 >= len(rs) {
				return false
			}
			d := rs[i+1]
			if strings.ContainsRune("[]\\\n", d) {
				return false
			}
			if i = part(i+2, d, c == 's'); i < 0 {
				return false
			}
			if i = part(i, d, false); i < 0 {
				return false
			}
			for i < len(rs) && strings.ContainsRune("gpiIm0123456789", rs[i]) {
				i++
			}
			i--
		case strings.ContainsRune(allowed, c):
		default:
			return false
		}
	}
	return true
}

// sedBracketEnd returns the place of the ] that closes the bracket expression at i, -1 when
// there is none or when programs disagree about it ([\] is closed for some, open for others).
func sedBracketEnd(rs []rune, i int) int {
	i++
	if i < len(rs) && rs[i] == '^' {
		i++
	}
	if i < len(rs) && rs[i] == ']' {
		i++
	}
	for ; i < len(rs); i++ {
		switch {
		case rs[i] == ']':
			return i
		case rs[i] == '\\' && i+1 < len(rs) && rs[i+1] == ']':
			return -1
		case rs[i] == '[' && i+1 < len(rs) && strings.ContainsRune(":.=", rs[i+1]):
			end := strings.Index(string(rs[i+2:]), string(rs[i+1])+"]")
			if end < 0 {
				return -1
			}
			i += 2 + len([]rune(string(rs[i+2:])[:end])) + 1
		}
	}
	return -1
}

// ─── sensitive files ─────────────────────────────────

type pathRule struct {
	Pattern string
	Base    bool // match against the base name only
	Why     string
}

// aiReadDenyDefaults are files whose content the assistant never reads, whatever the mode:
// password hashes, private keys, cloud and tool credentials. Administrators add their own
// patterns with the ai_read_deny_paths policy.
var aiReadDenyDefaults = []pathRule{
	{"/etc/shadow*", false, "password hashes"},
	{"/etc/gshadow*", false, "password hashes"},
	{"/etc/security/opasswd", false, "password hashes"},
	{"/etc/master.passwd*", false, "password hashes"}, // the BSDs
	{"/var/backups/master.passwd*", false, "password hashes"},
	{"spwd.db", true, "password hashes"},
	{"/var/backups/*shadow*", false, "password hashes"},
	{"shadow", true, "password hashes"},
	{"gshadow", true, "password hashes"},
	{"id_rsa*", true, "SSH private key"},
	{"id_dsa*", true, "SSH private key"},
	{"id_ecdsa*", true, "SSH private key"},
	{"id_ed25519*", true, "SSH private key"},
	{"ssh_host_*_key", true, "SSH host private key"},
	{"*.ppk", true, "PuTTY private key"},
	{"/etc/ssl/private/**", false, "TLS private keys"},
	{"/etc/pki/tls/private/**", false, "TLS private keys"},
	{"*.key", true, "private key file"},
	{"privkey*.pem", true, "TLS private key"},
	{"*.keytab", true, "Kerberos keys"},
	{"/etc/wireguard/**", false, "VPN keys"},
	{"/usr/local/etc/wireguard/**", false, "VPN keys"},
	{"ipsec.secrets", true, "VPN keys"},
	{"/etc/ppp/*-secrets*", false, "network passwords"},
	{"/etc/NetworkManager/system-connections/**", false, "network passwords"},
	{"/etc/kubernetes/*.conf", false, "cluster credentials"},
	{"/etc/rancher/*/*.yaml", false, "cluster credentials"},
	{"/run/secrets/**", false, "container secrets"},
	{"/var/run/secrets/**", false, "container secrets"},
	{"/proc/*/environ", false, "process environment (may hold secrets)"},
	{"/proc/*/mem", false, "process memory"},
	{"/proc/*/map_files/*", false, "process memory"},
	{"/proc/*/fd/*", false, "a link that hides which file is read"},
	{"/proc/*/cwd/*", false, "a link that hides which file is read"},
	{"/proc/kcore", false, "kernel memory"},
	{"/dev/**", false, "a device, not a file"},
	{"**/.aws/credentials", false, "cloud credentials"},
	{".aws", true, "cloud credentials"},
	{"**/.config/gcloud/**", false, "cloud credentials"},
	{"**/.azure/**", false, "cloud credentials"},
	{"**/.docker/config.json", false, "registry credentials"},
	{".netrc", true, "credentials"},
	{".pgpass", true, "database credentials"},
	{".my.cnf", true, "database credentials"},
	{".git-credentials", true, "Git credentials"},
	{"**/.kube/config", false, "cluster credentials"},
	{"**/.vault-token", false, "Vault token"},
	{"**/.gnupg/**", false, "GnuPG keys"},
	{".gnupg", true, "GnuPG keys"},
	{".env", true, "environment file (may hold secrets)"},
	{".env.*", true, "environment file (may hold secrets)"},
	{"*.p12", true, "private key bundle"},
	{"*.pfx", true, "private key bundle"},
	{".npmrc", true, "registry token"},
	{".pypirc", true, "registry token"},
	{"wp-config.php", true, "WordPress database secrets"},
	{"terraform.tfvars", true, "infrastructure secrets"},
	{"credentials.json", true, "cloud credentials"},
	{"**/config/database.yml", false, "database credentials"},
	{"smbpasswd", true, "password hashes"},
	{"/var/lib/samba/private/**", false, "password hashes"},
	{".htpasswd", true, "password hashes"},
	{"/etc/dovecot/passwd*", false, "mail passwords"},
	{"/etc/dovecot/users", false, "mail passwords"},
	{"/etc/exim4/passwd*", false, "mail passwords"},
	{"sasl_passwd*", true, "mail passwords"},
	{"/etc/mysql/debian.cnf", false, "database credentials"},
	{"/etc/cifs-credentials*", false, "network passwords"},
	{".smbcredentials*", true, "network passwords"},
	{"ldap.secret", true, "directory password"},
	{"libnss-ldap.secret", true, "directory password"},
	{"pam_ldap.secret", true, "directory password"},
	{"terraform.tfstate*", true, "infrastructure secrets"},
	{"*.tfstate", true, "infrastructure secrets"},
	{"*.tfstate.backup", true, "infrastructure secrets"},
	{"*.tfvars", true, "infrastructure secrets"},
	{"**/.terraform.d/credentials.tfrc.json", false, "infrastructure secrets"},
	{"**/.config/gh/hosts.yml", false, "Git credentials"},
	{"**/.config/glab-cli/config.yml", false, "Git credentials"},
	{"**/.config/rclone/rclone.conf", false, "storage credentials"},
	{".s3cfg", true, "storage credentials"},
	{"**/containers/auth.json", false, "registry credentials"},
	{".boto", true, "cloud credentials"},
	{"**/.m2/settings*.xml", false, "repository credentials"},
	{"settings-security.xml", true, "repository credentials"},
	{"**/.gradle/gradle.properties", false, "repository credentials"},
	{"**/.gem/credentials", false, "registry token"},
	{"**/.cargo/credentials*", false, "registry token"},
	{"**/.composer/auth.json", false, "registry token"},
	{"**/composer/auth.json", false, "registry token"},
	{"NuGet.Config", true, "registry token"},
	{".dockercfg", true, "registry credentials"},
	{"/var/lib/kubelet/config.json", false, "registry credentials"},
	{".msmtprc", true, "mail passwords"},
	{"msmtprc", true, "mail passwords"},
	{".fetchmailrc", true, "mail passwords"},
	{".mbsyncrc", true, "mail passwords"},
	{"/etc/wpa_supplicant/**", false, "network passwords"},
	{"/etc/hostapd/**", false, "network passwords"},
	{"/var/lib/iwd/**", false, "network passwords"},
	{"/etc/openvpn/**/*.ovpn", false, "VPN keys"},
	{"*.ovpn", true, "VPN keys"},
	{"/etc/sssd/**", false, "directory password"},
	{"/etc/snmp/**", false, "network passwords"},
	{"*.jks", true, "private key bundle"},
	{"*.keystore", true, "private key bundle"},
	{"*.kdbx", true, "password safe"},
	{"config.v2.json", true, "container settings (may hold secrets)"}, // the environment of a Docker container
	{"**/overlay-containers/*/userdata/config.json", false, "container settings (may hold secrets)"},
	{"/var/lib/cloud/**/user-data*", false, "first-boot settings (may hold passwords)"},
	{"/var/lib/cloud/**/user-data.txt*", false, "first-boot settings (may hold passwords)"},
	{"/var/lib/cloud/**/cloud-config.txt", false, "first-boot settings (may hold passwords)"},
	{"/var/lib/cloud/**/scripts/part-*", false, "first-boot settings (may hold passwords)"},
	{"/var/lib/cloud/**/obj.pkl", false, "first-boot settings (may hold passwords)"},
	{"/run/cloud-init/instance-data-sensitive.json", false, "first-boot settings (may hold passwords)"},
	// By name and not as .*_history: that could also be what *.log* stands for.
	{".bash_history", true, "command history (may hold passwords)"},
	{".zsh_history", true, "command history (may hold passwords)"},
	{".ash_history", true, "command history (may hold passwords)"},
	{".sh_history", true, "command history (may hold passwords)"},
	{".histfile", true, "command history (may hold passwords)"},
	{"fish_history", true, "command history (may hold passwords)"},
	{".mysql_history", true, "command history (may hold passwords)"},
	{".mariadb_history", true, "command history (may hold passwords)"},
	{".psql_history", true, "command history (may hold passwords)"},
	{".rediscli_history", true, "command history (may hold passwords)"},
	{".python_history", true, "command history (may hold passwords)"},
}

// aiReadRules are the built-in rules and the administrator's patterns.
func aiReadRules() []pathRule {
	rules := append([]pathRule{}, aiReadDenyDefaults...)
	for _, x := range splitPatterns(getSetting("ai_read_deny_paths")) {
		rules = append(rules, pathRule{x, !strings.Contains(x, "/"), "blocked by the administrator"})
	}
	return rules
}

// aiPackagerFiles are the files where Maven and Gradle keep passwords, by names like those of
// ordinary files. A wildcard for a whole type (*.xml) outside a hidden folder is not asked for
// them: what WRM shows of such a file has its passwords redacted.
var aiPackagerFiles = map[string]bool{"**/.m2/settings*.xml": true, "settings-security.xml": true, "**/.gradle/gradle.properties": true}

var reWholeType = regexp.MustCompile(`^\*\.[A-Za-z0-9]+$`)

// aiOnlyByType reports whether a wildcard name in dir can reach a file of r only as one of many
// of its type.
func aiOnlyByType(r pathRule, dir, name string) bool {
	return aiPackagerFiles[r.Pattern] && reWholeType.MatchString(name) && !strings.Contains("/"+dir, "/.")
}

var aiFoldedRules atomic.Pointer[struct {
	setting string
	rules   []pathRule
}]

// aiReadRulesFolded returns the rules in lower case. They are kept until the setting changes,
// because one long command line looks at them thousands of times. Callers must not change them.
func aiReadRulesFolded() []pathRule {
	setting := getSetting("ai_read_deny_paths")
	if c := aiFoldedRules.Load(); c != nil && c.setting == setting {
		return c.rules
	}
	rules := aiReadRules()
	for i := range rules {
		rules[i].Pattern = strings.ToLower(rules[i].Pattern)
	}
	aiFoldedRules.Store(&struct {
		setting string
		rules   []pathRule
	}{setting, rules})
	return rules
}

// aiProcRoots returns other names of a path below /proc: /proc/self/root/etc/shadow is
// /etc/shadow, and /proc/self/r*/etc/shadow may be.
func aiProcRoots(p string) []string {
	parts := strings.Split(p, "/")[1:]
	if len(parts) < 3 || !globMatch(parts[0], "proc", false) && !(hasGlob(parts[0]) && globsOverlap(parts[0], "proc", false)) {
		return nil
	}
	var out []string
	for i := 2; i < len(parts); i++ {
		if parts[i] == "root" || hasGlob(parts[i]) && globsOverlap(parts[i], "root", false) {
			out = append(out, "/"+strings.Join(parts[i+1:], "/"))
		}
	}
	return out
}

// aiPathForms returns the paths a word may stand for, without "." and "..". WRM does not know
// how deep a home folder is, so ~/../../etc/x and ~bin/x are also looked up from the root.
func aiPathForms(p string) []string {
	switch {
	case strings.HasPrefix(p, "/"):
		p = cleanRemotePath(p)
		if rest, ok := strings.CutPrefix(p, "/private/"); ok && oneOf(strings.SplitN(rest, "/", 2)[0], "etc", "var", "tmp") {
			p = "/" + rest // /etc of a Mac is a link
		}
		return append([]string{p}, aiProcRoots(p)...)
	case strings.HasPrefix(p, "~"):
		user, rest, _ := strings.Cut(p, "/")
		var out []string
		climbs := false
		for _, part := range strings.Split(rest, "/") {
			switch part {
			case "", ".":
			case "..":
				if len(out) > 0 {
					out = out[:len(out)-1]
				} else {
					climbs = true
				}
			default:
				out = append(out, part)
			}
		}
		rest = strings.Join(out, "/")
		forms := []string{strings.TrimSuffix(user+"/"+rest, "/")}
		// The home of some logins is /. A folder ~/dev is somebody's projects, not the devices.
		if climbs || user != "~" || !strings.HasPrefix(rest, "dev/") && rest != "dev" {
			forms = append(forms, aiPathForms("/"+rest)...)
		}
		return forms
	}
	return []string{p}
}

// aiReadDenied returns why a path must not be read ("" when it may be read). A path with
// wildcards is refused when it could expand to a sensitive file. Upper and lower case count as
// the same, as they do on a Mac.
func aiReadDenied(p string) string {
	if p == "" {
		return ""
	}
	if reWinPath.MatchString(p) {
		return aiWinReadDenied(p)
	}
	if strings.HasSuffix(p, ".pub") && !hasGlob(p) && !strings.HasPrefix(p, "/dev/") {
		return ""
	}
	rules := aiReadRulesFolded()
	for _, clean := range aiPathForms(aiFoldPath(p)) {
		if why := aiReadDeniedForm(rules, clean); why != "" {
			return why
		}
	}
	return ""
}

// aiFoldPath writes a path the way a file system that ignores case compares it: a Mac finds
// .aws/credentials also as .awſ/credentialſ, and leaves out invisible characters.
func aiFoldPath(p string) string {
	p = strings.Map(func(r rune) rune {
		switch {
		case r == 'ſ':
			return 's'
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return unicode.ToLower(r) // K (the sign for kelvin) becomes k
	}, p)
	return foldLigatures.Replace(p)
}

var foldLigatures = strings.NewReplacer("ß", "ss", "ﬀ", "ff", "ﬁ", "fi", "ﬂ", "fl", "ﬃ", "ffi", "ﬄ", "ffl", "ﬅ", "st", "ﬆ", "st")

func aiReadDeniedForm(rules []pathRule, clean string) string {
	if oneOf(clean, "/dev/null", "/dev/stdin") || strings.HasPrefix(clean, "/dev/shm/") {
		return ""
	}
	base := clean
	if i := strings.LastIndex(strings.TrimSuffix(clean, "/"), "/"); i >= 0 {
		base = strings.TrimSuffix(clean, "/")[i+1:]
	}
	dirGlob := hasGlob(clean[:len(clean)-len(base)])
	for _, r := range rules {
		target := clean
		if r.Base {
			target = base
		}
		if globMatch(r.Pattern, target, false) {
			return r.Why
		}
		if hasGlob(clean) {
			// A wildcard could expand to the file: compare with the exact names (id_rsa, not
			// id_rsa.log). Extension-only rules (*.ppk, *.key …) are checked for explicit
			// paths above, but not through a wildcard: otherwise an ordinary log glob such as
			// follower.log* is refused because it could theoretically match follower.log.ppk.
			if r.Base && strings.HasPrefix(r.Pattern, "*.") && strings.Count(r.Pattern, "*") == 1 {
				continue
			}
			if aiOnlyByType(r, clean[:len(clean)-len(base)], base) {
				continue
			}
			pat := r.Pattern
			if strings.HasSuffix(pat, "*") && !strings.HasSuffix(pat, "**") {
				pat = strings.TrimSuffix(pat, "*")
			}
			if globsOverlap(pat, target, !r.Base) {
				return r.Why
			}
			if r.Base && dirGlob && globsOverlap("**/"+pat, clean, true) {
				return r.Why
			}
		}
	}
	return ""
}

// cleanRemotePath normalises an absolute remote path (., .., double slashes).
func cleanRemotePath(p string) string {
	if p == "" {
		return p
	}
	abs := strings.HasPrefix(p, "/")
	var out []string
	for _, part := range strings.Split(p, "/") {
		switch part {
		case "", ".":
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, part)
		}
	}
	s := strings.Join(out, "/")
	if abs {
		return "/" + s
	}
	return s
}

// splitPatterns splits a policy value on commas and new lines.
func splitPatterns(s string) []string {
	var out []string
	for _, x := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// ─── the classifier ──────────────────────────────────

type roVerdict struct {
	ReadOnly bool
	Reason   string
	// Reads: the command cannot change a file it names, whatever its options are (its spec says
	// so: +reads); only something it was called with is not on the list (ls --new-option /boot).
	Reads bool
	// Git says why the git commands of the line are not read-only although they are written
	// like it: what the repository's own configuration would run (ai_readonly_git.go).
	Git string
}

// innerCommand unwraps sudo -n, timeout, nice, ionice and xargs to the command they run.
// It returns nil when the wrapper itself is used in a way that is not understood.
func innerCommand(words []string) ([]string, string) {
	for len(words) > 0 {
		name, trusted := cmdName(words[0])
		if !trusted {
			return words, ""
		}
		args := words[1:]
		switch name {
		case "sudo":
			i := 0
			nonInteractive := false
			for i < len(args) && strings.HasPrefix(args[i], "-") {
				switch args[i] {
				case "-n", "--non-interactive":
					nonInteractive = true
				case "-u", "--user", "-g", "--group":
					i++
				default:
					return nil, "sudo " + args[i] + " is not allowed (use sudo -n <command>)"
				}
				i++
			}
			if !nonInteractive {
				return nil, "use sudo -n (sudo must not wait for a password)"
			}
			if i >= len(args) {
				return nil, "sudo without a command"
			}
			words = args[i:]
		case "timeout":
			i := 0
			for i < len(args) && strings.HasPrefix(args[i], "-") {
				if args[i] == "-s" || args[i] == "--signal" || args[i] == "-k" || args[i] == "--kill-after" {
					i++
				}
				i++
			}
			if i >= len(args) {
				return nil, "timeout without a command"
			}
			words = args[i+1:]
		case "nice", "ionice":
			i := 0
			for i < len(args) && strings.HasPrefix(args[i], "-") {
				if oneOf(args[i], "-n", "-c", "--adjustment", "--class", "--classdata") {
					i++
				}
				i++
			}
			if i >= len(args) {
				return nil, name + " without a command"
			}
			words = args[i:]
		case "xargs":
			i := 0
			for i < len(args) && strings.HasPrefix(args[i], "-") {
				if oneOf(args[i], "-n", "-I", "-d", "-P", "-L", "-s", "-E", "-a", "--max-args", "--max-procs", "--delimiter", "--arg-file", "--max-lines") {
					i++
				}
				i++
			}
			if i >= len(args) {
				return []string{"echo"}, ""
			}
			words = args[i:]
		default:
			return words, ""
		}
	}
	return nil, "no command"
}

// roWrappers are the commands that run another command. Only their listed options are
// accepted here; innerCommand, for the guard of destructive commands, looks behind any.
var roWrappers = map[string]*roSpec{
	"sudo":    ro("+first -nH -u: -g: --non-interactive --set-home --user= --group=", roWords, nil),
	"timeout": ro("+first -v -s: -k: --signal= --kill-after= --preserve-status --foreground --verbose", roWords, nil),
	"nice":    ro("+first -n: -# --adjustment=", roWords, nil),
	"ionice":  ro("+first -t -c: -n: --class= --classdata= --ignore", roWords, nil),
	"xargs": ro("+first -0rtx -n: -L: -P: -s: -d: -I: -E: -a< --null --no-run-if-empty --verbose --exit --max-args= --max-lines=? --max-procs= --max-chars= --delimiter= --arg-file=<",
		roWords, nil),
}

var reDuration = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[smhd]?$`)

// unwrap returns the command behind the wrappers, their names, and the xargs call among them.
func (st *roState) unwrap(words []roWord) (inner []roWord, wraps []string, xargs *roCall, why string) {
	for len(words) > 0 {
		name, trusted := cmdName(words[0].Text)
		spec := roWrappers[name]
		if !trusted || spec == nil {
			return words, wraps, xargs, ""
		}
		wraps = append(wraps, name)
		c, why := spec.parse(words[1:])
		if why != "" {
			return nil, nil, nil, name + ": " + why
		}
		words = c.Pos
		switch name {
		case "sudo":
			if !c.has("-n", "--non-interactive") {
				return nil, nil, nil, "use sudo -n (sudo must not wait for a password)"
			}
		case "timeout":
			if len(words) == 0 || !reDuration.MatchString(words[0].Text) {
				return nil, nil, nil, "timeout needs a duration and a command"
			}
			words = words[1:]
		case "xargs":
			if xargs != nil {
				return nil, nil, nil, "xargs inside xargs"
			}
			for _, f := range c.Files {
				if why := st.denied(f); why != "" {
					return nil, nil, nil, f + ": " + why
				}
			}
			for _, r := range c.vals("-I") {
				if !oneOf(r, "{}", "%") {
					return nil, nil, nil, "xargs -I: use {} or %"
				}
			}
			xargs = c
			if len(words) == 0 {
				words = []roWord{{Text: "echo", Raw: "echo"}}
			}
		}
	}
	return nil, nil, nil, "no command"
}

// words returns the segment's words with what the parser noted about them. A segment built
// from words alone (the guard of destructive commands) counts every wildcard as unquoted.
func (s shSegment) words() []roWord {
	out := make([]roWord, len(s.Words))
	for i, w := range s.Words {
		out[i] = roWord{Text: w, Raw: w, Wild: w != "" && strings.Contains("*?[", w[:1])}
		if len(s.Raw) == len(s.Words) && len(s.Wild) == len(s.Words) {
			out[i].Raw, out[i].Wild = s.Raw[i], s.Wild[i]
		}
	}
	return out
}

// classifySegment classifies one simple command on its own.
func classifySegment(seg shSegment) roVerdict { return newROState().segment(seg) }

var (
	reLocaleVar = regexp.MustCompile(`^(LC_[A-Z]+|LANG|LANGUAGE|TZ|COLUMNS|LINES|TERM|NO_COLOR|SYSTEMD_COLORS)=[A-Za-z0-9][A-Za-z0-9_.@:/+,-]*$`)
	rePagerVar  = regexp.MustCompile(`^(PAGER|SYSTEMD_PAGER|GIT_PAGER)=(cat)?$`)
)

// segment classifies one simple command at its place in the command line.
func (st *roState) segment(seg shSegment) roVerdict {
	st.redirs = seg.Redirs
	for _, r := range seg.Redirs {
		if r.writes() && r.Target != "/dev/null" {
			return roVerdict{Reason: "writes to " + r.Target}
		}
		if !r.writes() && strings.TrimLeft(r.Op, "0123456789") == "<" {
			if why := st.denied(r.Target); why != "" {
				return roVerdict{Reason: r.Target + ": " + why}
			}
		}
	}
	words := seg.words()
	if len(words) == 0 {
		return roVerdict{ReadOnly: true}
	}
	// LC_ALL=C cmd: harmless locale settings only
	for len(words) > 0 && strings.Contains(words[0].Text, "=") && !strings.HasPrefix(words[0].Text, "=") {
		// ".." leads the lookup of translations out of its folder
		if v := words[0].Text; !rePagerVar.MatchString(v) && (!reLocaleVar.MatchString(v) || strings.Contains(v, "..")) {
			return roVerdict{Reason: "setting " + v[:strings.Index(v, "=")] + " may change what runs"}
		}
		words = words[1:]
	}
	if len(words) == 0 {
		return roVerdict{ReadOnly: true}
	}
	inner, wraps, xargs, why := st.unwrap(words)
	if why != "" {
		return roVerdict{Reason: why}
	}
	name, trusted := cmdName(inner[0].Text)
	if !trusted {
		return roVerdict{Reason: inner[0].Text + " is not a standard command"}
	}
	spec := roCommands[name]
	if spec == nil {
		return roVerdict{Reason: name + " is not a known read-only command"}
	}
	args := inner[1:]
	if xargs != nil {
		why = st.fedByXargs(name, spec, xargs, args)
	}
	if why == "" {
		why = st.run(spec, args)
	}
	switch {
	case why != "":
	case name == "git" && (oneOf("sudo", wraps...) || xargs != nil):
		why = "a repository can name programs for git to run; behind sudo or xargs WRM cannot check that"
	case name == "cd" && len(wraps) > 0:
		why = "cd works only on its own"
	case name == "cd":
		to := ""
		if c, _ := spec.parse(args); c != nil {
			to = c.pos(0)
		}
		why = st.chdir(to, st.sure)
	}
	if why == "" {
		return roVerdict{ReadOnly: true}
	}
	reads := spec.reads
	for _, a := range args {
		v := a.Text
		if i := strings.Index(v, "="); strings.HasPrefix(v, "-") && i > 0 {
			v = v[i+1:]
		}
		reads = reads && st.denied(v) == ""
	}
	return roVerdict{Reason: name + ": " + why, Reads: reads}
}

// aiPathOperands drops the arguments that are patterns or programs, not files: grep's
// pattern (and -e values), sed's and awk's script, find's name/path patterns. A regular
// expression such as '^command=.*' is then not mistaken for a file name.
func aiPathOperands(name string, args []string) []string {
	out := []string{}
	switch name {
	case "grep", "egrep", "fgrep", "zgrep", "rg":
		explicit := false
		for i := 0; i < len(args); i++ {
			if a := args[i]; a == "-e" || a == "--regexp" || a == "-f" || a == "--file" {
				explicit = true
				if a == "-f" || a == "--file" {
					out = append(out, args[min(i+1, len(args)-1)])
				}
				i++
			} else if strings.HasPrefix(a, "--regexp=") || (strings.HasPrefix(a, "-e") && len(a) > 2 && !strings.HasPrefix(a, "--")) {
				explicit = true
			}
		}
		pattern := !explicit
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "-e" || a == "--regexp" || a == "-f" || a == "--file" || a == "-m" || a == "-A" || a == "-B" || a == "-C" || a == "--max-count" || a == "-g" || a == "-t" || a == "-T":
				i++ // the option's value
			case a == "--":
				for _, r := range args[i+1:] {
					if pattern {
						pattern = false
						continue
					}
					out = append(out, r)
				}
				return out
			case strings.HasPrefix(a, "-"):
			case pattern:
				pattern = false
			default:
				out = append(out, a)
			}
		}
		return out
	case "sed", "awk", "gawk", "mawk":
		script := true
		for _, a := range args {
			if a == "-e" || a == "-f" || strings.HasPrefix(a, "--expression") || strings.HasPrefix(a, "--file") {
				script = false
			}
		}
		skip := false
		for _, a := range args {
			switch {
			case skip:
				skip = false
			case a == "-e" || a == "-v" || a == "-F":
				skip = true
			case strings.HasPrefix(a, "-"):
			case script:
				script = false
			default:
				out = append(out, a)
			}
		}
		return out
	case "find":
		for i := 0; i < len(args); i++ {
			switch args[i] {
			case "-name", "-iname", "-path", "-ipath", "-wholename", "-iwholename", "-regex", "-iregex", "-lname", "-ilname":
				i++
			default:
				out = append(out, args[i])
			}
		}
		return out
	}
	return args
}

// aiWritePathOperands returns targets for common commands that write files. It is
// intentionally conservative: if WRM cannot identify a target in auto mode, the
// command still has to match the user's command allow-list and ordinary policy.
func aiWritePathOperands(name string, args []string) []string {
	targetDir := func() string {
		for i, a := range args {
			if a == "-t" || a == "--target-directory" {
				if i+1 < len(args) {
					return args[i+1]
				}
			} else if strings.HasPrefix(a, "--target-directory=") {
				return strings.TrimPrefix(a, "--target-directory=")
			} else if strings.HasPrefix(a, "-t") && len(a) > 2 {
				return strings.TrimPrefix(a, "-t")
			}
		}
		return ""
	}
	switch name {
	case "rm", "rmdir", "unlink", "shred":
		return positionals(args, "-n", "--iterations", "-s", "--size")
	case "chmod", "chown", "chgrp":
		p := positionals(args, "--reference", "--from")
		for _, a := range args {
			if name == "chmod" && reModeOption.MatchString(a) || strings.HasPrefix(a, "--reference") {
				return p // chmod -x file, chown --reference=a file: no mode or owner among the words
			}
		}
		if len(p) > 1 {
			return p[1:]
		}
	case "mv": // its sources go away
		p := positionals(args, "-t", "--target-directory", "-S", "--suffix")
		if dir := targetDir(); dir != "" {
			p = append(p, dir)
		}
		return p
	case "cp", "install":
		if dir := targetDir(); dir != "" {
			return []string{dir}
		}
		p := positionals(args, "-t", "--target-directory", "-S", "--suffix", "--backup", "--preserve", "--no-preserve", "--context")
		if len(p) > 0 {
			return []string{p[len(p)-1]}
		}
	case "tee":
		return positionals(args)
	case "dd":
		var out []string
		for _, arg := range args {
			if strings.HasPrefix(arg, "of=") {
				out = append(out, strings.TrimPrefix(arg, "of="))
			}
		}
		return out
	case "sed":
		if !hasOpt(args, "i", "--in-place") {
			return nil
		}
		var out []string
		script := true
		for i := 0; i < len(args); i++ {
			a := args[i]
			switch {
			case a == "-e" || a == "--expression" || a == "-f" || a == "--file":
				i++
				if a == "-f" || a == "--file" {
					script = false
				}
			case a == "-i" || a == "--in-place":
				// GNU sed's optional suffix is attached (for example -i.bak).
			case strings.HasPrefix(a, "--in-place=") || strings.HasPrefix(a, "-i") && len(a) > 2:
			case a == "--":
				args = args[i+1:]
				i = len(args)
				for _, rest := range args {
					if script {
						script = false
						continue
					}
					out = append(out, rest)
				}
			case strings.HasPrefix(a, "-"):
			case script:
				script = false
			default:
				out = append(out, a)
			}
		}
		return out
	case "truncate":
		return positionals(args, "-s", "--size", "-r", "--reference")
	case "touch":
		return positionals(args, "-t", "--date", "-d", "--reference", "-r")
	case "mkdir":
		return positionals(args)
	case "ln":
		if dir := targetDir(); dir != "" {
			return []string{dir}
		}
		p := positionals(args, "-t", "--target-directory")
		if len(p) > 0 {
			return []string{p[len(p)-1]}
		}
	}
	return nil
}

// reModeOption matches a mode that takes permissions away (chmod -x file).
var reModeOption = regexp.MustCompile(`^-[rwxXst]+$`)

// classifyReadOnly classifies a whole command line.
func classifyReadOnly(cmd string) roVerdict {
	if strings.TrimSpace(cmd) == "" {
		return roVerdict{Reason: "empty command"}
	}
	if len(cmd) > 4000 {
		return roVerdict{Reason: "command too long"}
	}
	p := shParse(cmd)
	switch {
	case p.Err != "":
		return roVerdict{Reason: "cannot parse: " + p.Err}
	case p.Odd != "":
		return roVerdict{Reason: p.Odd}
	case p.Subst:
		return roVerdict{Reason: "command substitution hides what runs"}
	case p.Heredoc:
		return roVerdict{Reason: "here-documents are not read-only"}
	case p.Group:
		return roVerdict{Reason: "subshells and groups are not read-only"}
	case p.Background:
		return roVerdict{Reason: "background jobs are not allowed"}
	case p.Vars:
		return roVerdict{Reason: "variables hide which files are read"}
	case p.Brace:
		return roVerdict{Reason: "brace expansion hides which files are read"}
	}
	st := newROState()
	for i, s := range p.Segs {
		st.at(p.Segs, i)
		if v := st.segment(s); !v.ReadOnly {
			return v
		}
	}
	if _, why := aiGitProbe(p.Segs); why != "" {
		return roVerdict{Reason: why}
	}
	return roVerdict{ReadOnly: true}
}

func (v roVerdict) String() string {
	if v.ReadOnly {
		return "read-only"
	}
	return fmt.Sprintf("not read-only (%s)", v.Reason)
}
