package main

import (
	"regexp"
	"strings"
)

// ─── AI: REDACTION ───────────────────────────────────
//
// redactSecrets removes secrets from text before it leaves WRM (to a model provider, when
// the ai_redact_output policy is on) and always before it is stored in the AI transcript
// and the audit log. It uses the key names of the audit redaction (password, secret,
// token, credential, private key, passphrase …) for key = value / key: value pairs, plus
// the common formats of private keys, cloud and SaaS tokens, JWTs, Authorization headers,
// passwords in URLs and password hashes from shadow files.

const aiRedacted = "[REDACTED]"

var aiSecretKeyWords = append(append([]string{}, secretKeys...),
	"api_key", "apikey", "api-key", "access_key", "accesskey", "secret_key", "client_secret", "auth_token", "access_token",
	"pgpass", "encryption_key", "signing_key", "master_key", "app_key", "session_key", "jwt_key", "hmac_key", "cookie_key", "license_key", "webhook_key",
	"refresh_token", "session_token", "private-key", "pass", "pwd_hash", "sas", "connectionstring", "account_key", "accountkey")

// Forms in which the name and the value of a secret stand apart.
var (
	aiSecretRow  *regexp.Regexp // the three are set with the rules
	aiSecretCSV  *regexp.Regexp
	aiSecretPair *regexp.Regexp
	// The table of Get-ChildItem env: and its CSV. Without the header the same form is ordinary
	// text (password  required  pam_unix.so).
	reTwoColumns = regexp.MustCompile(`(?m)^[ \t]*Name[ \t]+Value[ \t]*\r?\n[ \t]*-+[ \t]+-+`)
	reTwoCSV     = regexp.MustCompile(`(?m)^"Name","Value"[ \t]*\r?\n`)
	rePlainValue = regexp.MustCompile(`^(?:true|false|null|""|'')?[ \t]*(?:[,}\r\n]|$)`)
	reNumberHere = regexp.MustCompile(`^["']?\d{1,6}["']?[ \t]*(?:[,}\r\n]|$)`)
)

// redactPairs hides the value of name: DB_PASSWORD and value: … below it, as Kubernetes, Docker
// and Format-List write it, also as a block of lines (value: |).
func redactPairs(s string) (string, int) {
	var b strings.Builder
	n, done := 0, 0
	for _, at := range aiSecretPair.FindAllStringSubmatchIndex(s, -1) {
		from := at[1]
		if from < done {
			continue
		}
		rest := s[from:]
		num := reNumberHere.FindString(rest)
		if rePlainValue.MatchString(rest) || rest[0] == '{' || rest[0] == '[' || strings.HasPrefix(strings.Trim(rest[:min(len(rest), 12)], `"'`), aiRedacted) ||
			num != "" && reKeyNumber.MatchString(s[at[2]:at[3]]+"="+strings.Trim(num, "\"', }\t\r\n")) {
			continue
		}
		line := strings.IndexAny(rest, "\r\n")
		if line < 0 {
			line = len(rest)
		}
		end, shown := line, aiRedacted
		switch c := rest[0]; {
		case c == '"' || c == '\'':
			for end = 1; end < len(rest) && rest[end] != c; end++ {
				if c == '"' && rest[end] == '\\' {
					end++
				}
			}
			end, shown = min(end+1, len(rest)), string(c)+aiRedacted+string(c)
		case c == '|' || c == '>':
			// the lines of the block stand further in than the word value
			key := s[strings.LastIndexByte(s[:from], '\n')+1 : from]
			column := strings.Index(strings.ToLower(key), "value")
			for end < len(rest) {
				next := end + strings.IndexByte(rest[end:], '\n') + 1
				if next <= end {
					break
				}
				text := strings.TrimLeft(rest[next:], " ")
				if in := len(rest) - next - len(text); in <= column && text != "" && text[0] != '\n' && text[0] != '\r' {
					break
				}
				if end = next + strings.IndexByte(rest[next:], '\n'); end < next {
					end = len(rest)
				}
			}
		case strings.HasSuffix(strings.TrimRight(s[at[0]:from], " \t"), `":`): // JSON
			if i := strings.IndexAny(rest[:line], ",}"); i >= 0 {
				end = i
			}
		}
		b.WriteString(s[done:from] + shown)
		done = from + end
		n++
	}
	return b.String() + s[done:], n
}

// redactBelow hides the values of secrets in the lines after a header.
func redactBelow(s string, header, row *regexp.Regexp, repl string) (string, int) {
	at, n := header.FindStringIndex(s), 0
	if at == nil {
		return s, 0
	}
	return s[:at[1]] + row.ReplaceAllStringFunc(s[at[1]:], func(r string) string {
		if strings.Contains(r, aiRedacted) {
			return r
		}
		n++
		return row.ReplaceAllString(r, repl)
	}), n
}

var aiRedactRules = func() []struct {
	re   *regexp.Regexp
	repl string
} {
	keys := []string{}
	for _, k := range aiSecretKeyWords {
		keys = append(keys, regexp.QuoteMeta(k))
	}
	keyRe := `\b((?:[A-Za-z0-9_.-]*[_.-])?(?:` + strings.Join(keys, "|") + `)(?:[_.-][A-Za-z0-9_.-]*)?` +
		// names written without a separator: PGPASSWORD, dbPassword, clientSecret, accessToken
		`|[A-Za-z0-9_.-]*(?:password|passwd|passphrase|secret|accesstoken|authtoken|authtok)` +
		// short names that need one: SMTP_PWD (but not PWD, the current directory), db_pw, wpa_psk
		`|[A-Za-z0-9_.-]*[_.-](?:pwd|pw|psk|passcode)|psk|rootpw)`
	aiSecretRow = regexp.MustCompile(`(?im)^([ \t]*)` + keyRe + `([ \t]+)(\S[^\r\n]*)`)
	aiSecretCSV = regexp.MustCompile(`(?im)^(")` + strings.TrimPrefix(keyRe, `\b`) + `(",")((?:[^"]|"")*)"`)
	aiSecretPair = regexp.MustCompile(`(?i)\bname["']?[ \t]*:[ \t]*["']?` + keyRe + `["']?\s*,?\s*["']?value["']?[ \t]*:[ \t]*`)
	keyRe = `(?i)` + keyRe
	return []struct {
		re   *regexp.Regexp
		repl string
	}{
		// PEM / OpenSSH private keys, also cut off at the end of the output
		{regexp.MustCompile(`-----BEGIN ([A-Z0-9 ]*)PRIVATE KEY( BLOCK)?-----[\s\S]*?(-----END ([A-Z0-9 ]*)PRIVATE KEY( BLOCK)?-----|$)`), "-----BEGIN ${1}PRIVATE KEY----- " + aiRedacted + " -----END ${1}PRIVATE KEY-----"},
		// the end of one whose beginning was cut off (tail)
		{regexp.MustCompile(`(?:[ \t]*[A-Za-z0-9+/=]{16,}\r?\n)+(?:[ \t]*[A-Za-z0-9+/=]{1,15}\r?\n)?[ \t]*(-----END [A-Z0-9 ]*PRIVATE KEY( BLOCK)?-----)`), aiRedacted + "\n${1}"},
		{regexp.MustCompile(`(?s)PuTTY-User-Key-File-[0-9]+:.*?(Private-MAC:[^\n]*|$)`), "PuTTY-User-Key-File " + aiRedacted},
		// the temporary password printed by wrm -reset-password
		{regexp.MustCompile(`(New temporary password for [^\n:]{1,80}: )(\S+)`), "${1}" + aiRedacted},
		// Authorization headers
		{regexp.MustCompile(`(?i)\b(authorization|proxy-authorization)(\s*[:=]\s*)(bearer|basic|token|digest|negotiate)?\s*[^\s"',;]+`), "${1}${2}${3} " + aiRedacted},
		{regexp.MustCompile(`(?i)\b(bearer)\s+[A-Za-z0-9\-._~+/]{16,}=*`), "${1} " + aiRedacted},
		// passwords in URLs (scheme://user:password@host)
		{regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9+.-]{1,20}://[^/\s:@'"]*):([^@\s/'"]+)@`), "${1}:" + aiRedacted + "@"},
		// well-known token formats
		{regexp.MustCompile(`\b(AKIA|ASIA|AGPA|AIDA|AROA|ANPA|ANVA|AIPA)[A-Z0-9]{16}\b`), aiRedacted},
		{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{30,}\b`), aiRedacted},
		{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`), aiRedacted},
		{regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`), aiRedacted},
		{regexp.MustCompile(`\bgl(ptt|dt|rt|cbt|ft|imt|oas|sa)-[A-Za-z0-9_-]{20,}\b`), aiRedacted},
		{regexp.MustCompile(`\bxox[abposre]-[A-Za-z0-9-]{10,}`), aiRedacted},
		{regexp.MustCompile(`\bsk-(ant-)?[A-Za-z0-9_-]{20,}`), aiRedacted},
		{regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), aiRedacted},
		{regexp.MustCompile(`\bya29\.[0-9A-Za-z_-]{20,}`), aiRedacted},
		{regexp.MustCompile(`\b[rsp]k_(live|test)_[A-Za-z0-9]{16,}\b`), aiRedacted},
		{regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`), aiRedacted},
		{regexp.MustCompile(`\bpypi-[A-Za-z0-9_-]{50,}`), aiRedacted},
		{regexp.MustCompile(`\bhv[sbr]\.[A-Za-z0-9_-]{20,}`), aiRedacted},
		{regexp.MustCompile(`\bdop_v1_[a-f0-9]{64}\b`), aiRedacted},
		{regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}`), aiRedacted},
		{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), aiRedacted},
		{regexp.MustCompile(`(?i)\b(AccountKey|SharedAccessKey|sig)=([^;&\s"']+)`), "${1}=" + aiRedacted},
		// password hashes (shadow lines and bare crypt hashes)
		{regexp.MustCompile(`(?m)^([a-z_][a-z0-9_.-]*\$?):\$(1|2[abxy]?|5|6|7|y|gy|sha1|md5)\$[^:\s]+:`), "${1}:" + aiRedacted + ":"},
		// the old ones look like any word: only with the day of the last change, or a user ID, behind
		{regexp.MustCompile(`(?m)^([a-z_][a-z0-9_.-]*\$?):(?:[!*]?[A-Za-z0-9.][A-Za-z0-9./]{12,}|/[A-Za-z0-9.][A-Za-z0-9./]{11}):(\d*:)`), "${1}:" + aiRedacted + ":${2}"},
		{regexp.MustCompile(`\$(2[abxy]|5|6|y|gy|argon2id?)\$[A-Za-z0-9./$=,+-]{20,}`), aiRedacted},
		// Uid=app;Pwd=… in a connection string
		{regexp.MustCompile(`(?i)(;\s*pwd\s*=\s*)([^;"'\s]+)`), "${1}" + aiRedacted},
		// <password>…</password>
		{regexp.MustCompile(`(?i)<((?:[a-z0-9_.:-]*)(?:password|passwd|passphrase|secret|token|apikey|api-key|privatekey|private-key|credentials?))(\s[^<>]*)?>(\s*[^<>\s][^<>]*)</`), "<${1}${2}>" + aiRedacted + "</"},
		// the master password of Maven
		{regexp.MustCompile(`<master>[^<]+</master>`), "<master>" + aiRedacted + "</master>"},
		// options and statements that take a password without saying so
		{regexp.MustCompile(`(\bsshpass` + shellGap + `+(?:-(?:[ev]+|P` + shellGap + `*[^\s-][^\s]*)` + shellGap + `+)*-p` + shellGap + `*)` + shellWord), "${1}" + aiRedacted},
		{regexp.MustCompile(`(?m)((?:^|[\s;&|('"` + "`" + `]|(?:bin|mysql[\w.-]*|mariadb[\w.-]*)/)(?:mysql|mariadb)[a-z_-]*` + shellGap + `(?:` + shellArgs + shellGap + `)?-p)` + shellWord), "${1}" + aiRedacted},
		{regexp.MustCompile(`(\bredis-cli` + shellGap + `(?:` + shellArgs + shellGap + `)?-a` + shellGap + `*)` + shellWord), "${1}" + aiRedacted},
		{regexp.MustCompile(`(\b(?:docker|podman|nerdctl|helm registry|oras|skopeo)` + shellGap + `+login` + shellGap + `(?:` + shellArgs + shellGap + `)?-p` + shellGap + `*)` + shellWord), "${1}" + aiRedacted},
		{regexp.MustCompile(`((?:echo|printf)\s+)` + shellText + `(` + shellPipe + `(?:[^|;&\n]*[\s/])?chpasswd\b)`), "${1}" + aiRedacted + "${2}"},
		{regexp.MustCompile(`(\bchpasswd\b[^|;&\n]*<<<\s*['"]?[^\s:'"]*:)[^'"\n]*`), "${1}" + aiRedacted},
		{regexp.MustCompile(`(\bchpasswd\b[^\n]*[^<\n]<<-?[ \t]*['"\\]?\w+['"]?[^\n]*\n)(?:[^\n:]+:[^\n]*(?:\n|$))+`), "${1}" + aiRedacted + "\n"},
		{regexp.MustCompile(`([({]\s*(?:echo|printf)\s)[^|&\n(){}]+([)}]` + shellPipe + toPasswd + `)`), "${1}" + aiRedacted + "${2}"},
		{regexp.MustCompile(`((?:echo|printf)\s+)` + shellText + `(` + shellPipe + toPasswd + `)`), "${1}" + aiRedacted + "${2}"},
		// the same as /proc/<pid>/cmdline has it, an argument in each line
		{regexp.MustCompile(`(?m)(^(?:\S*/)?(?:(?:mysql|mariadb)[a-z_-]*\r?\n(?:[^\n]*\n){0,30}?-p|redis-cli\r?\n(?:[^\n]*\n){0,30}?-a(?:\r?\n)?|sshpass\r?\n(?:[^\n]*\n){0,5}?-p(?:\r?\n)?|(?:docker|podman)\r?\nlogin\r?\n(?:[^\n]*\n){0,30}?-p(?:\r?\n)?))([^\r\n]+)`), "${1}" + aiRedacted},
		{regexp.MustCompile(`(?i)(\b(?:password|identified\s+(?:with\s+\S+\s+)?by)\s+)` + sqlText), "${1}'" + aiRedacted + "'"},
		{regexp.MustCompile(`(?i)(\b(?:create|alter|grant)\b[^;\n]*\sidentified\s+by\s+)[^\s'"\\;]+`), "${1}" + aiRedacted},
		{regexp.MustCompile(`(?i)(\bset\s+password\b[^=;\n]*=\s*(?:(?:old_)?password\s*\(\s*)?)` + sqlText), "${1}'" + aiRedacted + "'"},
		// Redis: in its file, as an option, set and shown by redis-cli
		{regexp.MustCompile(`(?im)(^\s*(?:requirepass|masterauth)[ \t]+)(\S.*)$`), "${1}" + aiRedacted},
		{regexp.MustCompile(`(?i)((?:--|\bconfig\s+set\s+['"]?)(?:requirepass|masterauth)(?:['"]?\s*,\s*|['"]?[ \t=]+))` + shellWord), "${1}" + aiRedacted},
		{regexp.MustCompile(`(?im)^((?:\s*\d+\)[ \t]*)?"?(?:requirepass|masterauth)"?[ \t]*\r?\n[ \t]*(?:\d+\)[ \t]*)?)([^\s][^\r\n]*)`), "${1}" + aiRedacted},
		// .pgpass: host:port:database:user:password
		{regexp.MustCompile(`(?m)^((?:localhost|\*|[\w-]+\.[\w.-]+):(?:1?[56]\d{3}|2506\d|\*):[^:\s]+:[^:\s]+:)([^:\s]+)$`), "${1}" + aiRedacted},
		// Quoted assignments can contain spaces; redact the complete value first.
		{regexp.MustCompile(keyRe + `(\s*[:=]\s*|"\s*:\s*|'\s*:\s*)(")(?:\\.|[^"\\])*(")`), "${1}${2}${3}" + aiRedacted + "${4}"},
		{regexp.MustCompile(keyRe + `(\s*[:=]\s*|"\s*:\s*|'\s*:\s*)(')(?:\\.|[^'\\])*(')`), "${1}${2}${3}" + aiRedacted + "${4}"},
		// key = value, key: value, "key": "value", --key value
		{regexp.MustCompile(keyRe + `(\s*[:=]\s*|"\s*:\s*"?|'\s*:\s*'?)(["']?)([^\s"',;}{]+)`), "${1}${2}${3}" + aiRedacted},
		{regexp.MustCompile(`(?i)(--?(?:password|passwd|pass|token|secret|api-key|apikey|client-secret|access-key|secret-key)(?:[= ]))("?)([^\s"']+)`), "${1}${2}" + aiRedacted},
	}
}()

// Commands as people write them. A backslash at the end of a line goes on in the next one.
const (
	shellWord = `('[^'\n]+'|"[^"\n]+"|(?:[^\s'";|&\\]|\\[^\r\n])+)` // one argument
	shellGap  = `(?:[ \t]|\\\r?\n)`                                 // what is between two
	// what echo prints, with quotes and a redirection such as 2>/dev/null or 2>&1
	shellText = `(?:'[^'\n]*'|"(?:\\.|[^"\\\n])*"|\\.|>&|[^|;&\n'"\\])+?`
	shellArgs = `(?:[^|;&\n\\]|\\\r?\n|\\[^\r\n])*?` // other arguments
	shellPipe = `(?:\s|\\\r?\n)*\|\s*`
	// passwd, also when another program starts it
	toPasswd = `(?:\w+=[^\s|;&]*\s+)*(?:(?:/[\w./-]*/)?(?:sudo|doas|su|runuser|(?:arch-)?chroot|docker|podman|nerdctl|kubectl|oc|ssh|env|timeout|nice|ionice|nohup|setsid|stdbuf|command|exec|(?:busy|toy)box|pct|lxc(?:-attach)?|incus|machinectl|systemd-(?:run|nspawn)|nsenter|unshare)\s(?:[^|;&\n]*?[\s'"])?)?` +
		`(?:(?:/usr(?:/local)?)?/s?bin/)?(?:smb)?passwd(?:[\s;|&)}'"` + "`" + `]|$)`
	sqlText = `(?:\\?'(?:''|[^'\n])+'|\\?"(?:""|[^"\n])+")`
)

// Pairs whose name only looks like a secret: the NOPASSWD: of sudoers, a passed Go test, and a
// small number that counts or measures something (key_length = 32, token_ttl: 60).
var (
	reNoPasswd = regexp.MustCompile(`^(?i:nopasswd)\s*:`)
	reGoPassed = regexp.MustCompile(`^PASS: (?:Test|Benchmark|Example|Fuzz)[^\s]* \(\d+\.\d+s\)`)
	// -p after the word mysql is no password when another program gets it, which is seen before it
	// in the line: docker run --name mysql -p3306:3306, journalctl -u mysql -p3, tar -C /srv mysql -pxf
	otherP = []struct{ program, value *regexp.Regexp }{
		{regexp.MustCompile(`(?:^|[\s;|&(/])(?:docker|podman|nerdctl)(?:-compose)?\s(?:[^;|&]*\s)?(?:run|create)\s[^;|&]*$`), regexp.MustCompile(`\s-p(?:[\d.]+:)?\d+:\d+(?:/(?:tcp|udp))?$`)},
		{regexp.MustCompile(`(?:^|[\s;|&(/])nmap\s[^;|&]*$`), regexp.MustCompile(`\s-p\d[\d,-]*$`)},
		{regexp.MustCompile(`(?:^|[\s;|&(/])journalctl\s[^;|&]*$`), regexp.MustCompile(`\s-p(?:[0-7]|emerg|alert|crit|err|warning|notice|info|debug)$`)},
		{regexp.MustCompile(`(?:^|[\s;|&(/])(?:tar|install|systemctl|mkdir|cp|find)\s[^;|&]*$`), regexp.MustCompile(`\s-p(?:ath|ager|retty|xf|cf|v|r|rint[0f]?|rune|erm)$`)},
	}
	// from the start: ?token=…&user_id=42 is no number
	reKeyNumber  = regexp.MustCompile(`(?i)^[A-Za-z0-9_.-]*[_.-](?:id|count|length|len|size|bits|version|ttl|age|days|hours|minutes|seconds|timeout|limit)["']?\s*[:=]\s*["']?\d{1,6}["']?$`)
	reEnvCommand = regexp.MustCompile("(?:^|[\\s;&|('\"`\\\\]|/bin/)(?:print)?env(?:[\\s;&|)'\"`<>]|$)")
	// with what grep -n, -b and -H, uniq -c and nl put before it, and cat -A behind it
	reLongLine = regexp.MustCompile(`(?m)^(?:\(standard input\)[:-])?[ \t\d:-]*[A-Za-z0-9+/]{40,}={0,2}(?:\^M)?\$?\r?$`)
)

// redactEnv is redactSecrets for what env and printenv print: a value with several lines, such
// as a private key, shows lines without a name, and a pipe may have sorted them.
func redactEnv(s string) (string, int) {
	s, n := redactSecrets(s)
	return reLongLine.ReplaceAllStringFunc(s, func(string) string { n++; return aiRedacted }), n
}

// redactSecrets returns the text with secrets replaced and the number of replacements.
func redactSecrets(s string) (string, int) {
	if s == "" {
		return s, 0
	}
	// colours can split a name (grep --color=always): without them where there is a secret
	if plain := ansiRe.ReplaceAllString(s, ""); plain != s {
		if out, n := redactPlain(plain); n > 0 {
			return out, n
		}
	}
	return redactPlain(s)
}

// commandBefore is the last line of s with the lines that a backslash at their end joins to it.
func commandBefore(s string) string {
	at := len(s)
	for {
		at = strings.LastIndexByte(s[:at], '\n')
		if at < 0 || !strings.HasSuffix(strings.TrimSuffix(s[:at], "\r"), "\\") {
			return s[at+1:]
		}
	}
}

// onlyLooksSecret: the match of a rule in s is one of the pairs above.
func onlyLooksSecret(s string, from, to int) bool {
	m := s[from:to]
	if reNoPasswd.MatchString(m) || reKeyNumber.MatchString(m) {
		return true
	}
	if strings.HasPrefix(m, "PASS: ") {
		return strings.HasSuffix(s[:from], "--- ") && reGoPassed.MatchString(s[from:min(len(s), to+300)])
	}
	for _, o := range otherP {
		if o.value.MatchString(m) {
			if o.program.MatchString(commandBefore(s[max(0, from-4000):from]) + m[:1]) {
				return true
			}
		}
	}
	return false
}

func redactPlain(s string) (string, int) {
	n := 0
	for _, r := range aiRedactRules {
		var out []byte
		end := 0
		for _, at := range r.re.FindAllStringSubmatchIndex(s, -1) {
			if onlyLooksSecret(s, at[0], at[1]) {
				continue
			}
			m := s[at[0]:at[1]]
			out = append(out, s[end:at[0]]...)
			was := len(out)
			out = r.re.ExpandString(out, r.repl, s, at)
			if string(out[was:]) != m {
				n++
			}
			end = at[1]
		}
		if end > 0 {
			s = string(append(out, s[end:]...))
		}
	}
	for _, more := range []func(string) (string, int){
		redactPairs,
		func(s string) (string, int) {
			return redactBelow(s, reTwoColumns, aiSecretRow, "${1}${2}${3}"+aiRedacted)
		},
		func(s string) (string, int) {
			return redactBelow(s, reTwoCSV, aiSecretCSV, "${1}${2}${3}"+aiRedacted+`"`)
		},
	} {
		out, k := more(s)
		s, n = out, n+k
	}
	return s, n
}

func redactText(s string) string {
	out, _ := redactSecrets(s)
	return out
}
