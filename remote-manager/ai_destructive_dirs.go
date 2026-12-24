package main

import (
	"path"
	"regexp"
	"strings"
)

// ─── AI: WHERE A COMMAND REALLY RUNS ─────────────────
//
// The destructive patterns look at one simple command. Two things around it change what that
// command does: shell keywords in front of it (if …; then rm -rf /; fi) and the directory an
// earlier cd went to (cd / && rm -rf etc).

// shKeywords may stand in front of a command without being one.
var shKeywords = map[string]bool{
	"if": true, "then": true, "elif": true, "else": true, "fi": true, "while": true, "until": true, "do": true, "done": true,
	"esac": true, "!": true, "{": true, "}": true, "time": true, "coproc": true, "alias": true, "trap": true,
}

// shKeywordCount says how many words at the start are shell keywords.
func shKeywordCount(words []string) int {
	n := 0
	for n < len(words) && shKeywords[words[n]] {
		n++
		if words[n-1] == "time" && n < len(words) && words[n] == "-p" {
			n++
		}
	}
	return n
}

// command returns the segment without the shell keywords in front of its command.
func (s shSegment) command() shSegment {
	n := shKeywordCount(s.Words)
	if n == 0 {
		return s
	}
	s.Words = s.Words[n:]
	if len(s.Raw) >= n {
		s.Raw = s.Raw[n:]
	}
	if len(s.Wild) >= n {
		s.Wild = s.Wild[n:]
	}
	return s
}

// shRunners run the rest of their line after options of their own. Every tail is checked, so
// their options need no table.
var shRunners = []string{"flock", "taskset", "chrt", "unshare", "nsenter", "systemd-run", "setarch", "strace", "ltrace", "pkexec",
	"numactl", "cgexec", "proot", "fakeroot", "firejail", "systemd-inhibit", "ionice", "nice", "timeout", "parallel", "script", "su", "daemonize", "start-stop-daemon",
	"setpriv", "gosu", "su-exec", "chpst", "softlimit", "setuidgid", "envuidgid", "envdir", "prlimit", "cpulimit", "tini", "dumb-init", "bwrap", "runcon", "sg",
	"dbus-run-session", "xvfb-run", "torsocks", "proxychains", "proxychains4", "eatmydata"}

// shOtherWrappers run another command too; blockWordsIn knows their options.
var shOtherWrappers = []string{"sudo", "doas", "runuser", "env", "nohup", "exec", "command", "builtin", "setsid", "stdbuf", "unbuffer", "chroot", "eval", "busybox",
	"toybox", "watch", "xargs", "time"}

const (
	// aiMaxWrappers is how many of them one command line may have. Nobody writes that many, and
	// every one multiplies the work of the checks.
	aiMaxWrappers = 48
	// aiMaxTails is how far the command of a runner is looked for behind its options.
	aiMaxTails = 400
)

func countWrappers(words []string) int {
	n := 0
	for _, w := range words {
		if name, _ := cmdName(w); oneOf(name, shOtherWrappers...) || oneOf(name, shRunners...) {
			n++
		}
	}
	return n
}

// blockTails checks everything that the runner words[0] may start. A refusal wins over a
// question. Behind the options only the arguments of the command follow, so the search ends
// where plain words prevail.
func blockTails(words []string) *aiBlock {
	var soft *aiBlock
	options, plain := 0, 0
	for i := 1; i < len(words); i++ {
		if i > 96 && plain > options+4 {
			break
		}
		if i > aiMaxTails {
			return &aiBlock{Rule: "nested", Why: "the command behind the options of " + words[0] + " could not be found"}
		}
		if b := blockWordsIn(words[i:], false); b != nil && !b.Ask && !b.Power {
			return b
		} else if b != nil && soft == nil {
			soft = b
		}
		if strings.HasPrefix(words[i], "-") {
			options++
		} else {
			plain++
		}
	}
	return soft
}

// findRunnerText returns the command that find -exec hands to a shell or a wrapper (sh -c
// 'rm "$1"' _ {}, sudo rm {}), "" when it runs a program itself.
func findRunnerText(args []string) string {
	name, _ := cmdName(args[0])
	if !oneOf(name, shStringRunners...) && !oneOf(name, shRunners...) && !oneOf(name, shOtherWrappers...) {
		return ""
	}
	end := len(args)
	for i, a := range args {
		if a == ";" || a == "+" {
			end = i
			break
		}
	}
	return strings.Join(args[1:end], " ")
}

// shTextCommands work with text, so a command among their arguments is only text.
var shTextCommands = []string{"echo", "printf", "grep", "egrep", "fgrep", "zgrep", "rg", "ag", "ack", "sed", "awk", "gawk", "mawk", "man", "info", "help", "tldr", "which",
	"whereis", "type", "whatis", "apropos", "history", "logger", "wall", "write", "mail", "mailx", "sendmail", "curl", "wget", "git", "hg", "svn", "gh", "glab", "jq", "yq",
	"cat", "less", "more", "head", "tail", "tee", "ls", "test", "[", "[[", "read", "export", "set", "local", "declare", "case", "for", "notify-send", "journalctl", "ausearch",
	"apt", "apt-get", "dnf", "yum", "zypper", "apk", "pacman", "dpkg", "rpm", "snap", "pip", "pip3", "npm", "yarn", "gem"}

// blockEmbedded looks for a delete of system directories in the arguments of a command WRM
// does not know: many programs start another one (kubectl exec, ip netns exec, ansible), and no
// list of them is complete. Only system directories written out in full count, because tools
// have an rm of their own (git rm -r ., mc rm -r x), and a container has a / of its own to mend.
func blockEmbedded(words []string) *aiBlock {
	name, _ := cmdName(words[0])
	if oneOf(name, shTextCommands...) {
		return nil
	}
	found := 0
	for i := 1; i < len(words) && found < 16; i++ {
		w, _ := cmdName(words[i])
		disk := strings.HasPrefix(w, "mkfs") || w == "wipefs" || w == "blkdiscard"
		if !disk && !oneOf(w, "rm", "dd", "chmod", "chown", "shred", "mv", "find") {
			continue
		}
		found++
		tail := []string{w}
		for _, a := range words[i+1:] {
			if oneOf(a, ";", "+") { // the end of find -exec
				break
			}
			tail = append(tail, a)
		}
		b := blockSimple(tail, false)
		if b == nil || b.Ask || b.Power {
			continue
		}
		for _, a := range tail[1:] {
			a = strings.TrimPrefix(a, "of=")
			if w == "find" && strings.HasPrefix(a, "-") && !oneOf(a, "-H", "-L", "-P") {
				break
			}
			if strings.HasPrefix(a, "/dev/") || !disk && strings.HasPrefix(a, "/") && isCoreTarget(cleanRemotePath(a)) {
				return b
			}
		}
	}
	return nil
}

// rsyncValueOpts are rsync's options whose value is the next word.
var rsyncValueOpts = []string{"-e", "--rsh", "--rsync-path", "-f", "--filter", "--exclude", "--exclude-from", "--include", "--include-from", "--files-from", "-T", "--temp-dir",
	"-B", "--block-size", "-M", "--remote-option", "--backup-dir", "--suffix", "--chmod", "--chown", "--usermap", "--groupmap", "--copy-as", "--max-delete", "--max-size",
	"--min-size", "--max-alloc", "--partial-dir", "--skip-compress", "--sockopts", "--timeout", "--contimeout", "-@", "--modify-window", "--compare-dest", "--copy-dest",
	"--link-dest", "--compress-choice", "--zc", "--compress-level", "--zl", "--address", "--port", "--outbuf", "--out-format", "--log-file", "--log-file-format",
	"--log-format", "--password-file", "--early-input", "--bwlimit", "--stop-after", "--time-limit", "--stop-at", "--write-batch", "--only-write-batch", "--read-batch",
	"--protocol", "--iconv", "--checksum-choice", "--cc", "--checksum-seed", "--info", "--debug", "--stderr", "--config", "--dparam"}

// shDirs follows the directories a command line may be in. "~" is where it starts.
type shDirs struct {
	dirs    []string // the first is where the line is when every cd worked
	unknown bool     // a cd to somewhere that cannot be read from the text
	before  []string // where the last cd came from (cd -)
}

// maxDirLength is where following a directory ends: every cd down makes the next check longer.
const maxDirLength = 512

// maxDirs is how many directories a line may be in when some cd fails. With more, WRM asks.
const maxDirs = 8

func newShDirs() *shDirs { return &shDirs{dirs: []string{"~"}} }

// follow takes over a cd or pushd. sure says that the rest runs only when it worked; otherwise
// the directories from before stay possible.
func (d *shDirs) follow(words []string, sure bool) {
	for len(words) > 0 && (oneOf(words[0], "builtin", "command", "eval") || reAssignment.MatchString(words[0])) {
		words = words[1:]
	}
	// f() { cd /; …}: the parser hands the name of the function over in front of its first command
	if len(words) > 1 && words[0] == "function" {
		words = words[1:]
	}
	if len(words) > 1 && oneOf(words[1], "cd", "pushd", "chdir") && !oneOf(words[0], "cd", "pushd", "chdir") {
		words, sure = words[1:], false
	}
	if len(words) == 0 {
		return
	}
	switch words[0] {
	case "popd":
		d.lose(sure)
		return
	case "cd", "pushd", "chdir":
	default:
		return
	}
	to := "~"
	for i, w := range words[1:] {
		if w == "--" {
			if i+2 < len(words) {
				to = words[i+2]
			}
			break
		}
		if !strings.HasPrefix(w, "-") || w == "-" {
			to = w
			break
		}
	}
	if to == "-" && d.before != nil {
		d.dirs, d.before = d.before, d.dirs
		return
	}
	if to == "-" || strings.HasPrefix(to, "~") && to != "~" && !strings.HasPrefix(to, "~/") || hasGlob(to) || strings.ContainsAny(to, "$`{") {
		d.lose(sure)
		return
	}
	if sure && strings.HasPrefix(to, "/") {
		d.unknown = false
	}
	var next []string
	add := func(p string) {
		if !oneOf(p, next...) {
			next = append(next, p)
		}
	}
	for _, dir := range d.dirs {
		add(shInDir(dir, to))
	}
	if !sure {
		for _, dir := range d.dirs {
			add(dir)
		}
	}
	if len(next[0]) > maxDirLength {
		d.lose(sure)
		return
	}
	if len(next) > maxDirs {
		d.unknown, next = true, next[:maxDirs]
	}
	d.dirs, d.before = next, d.dirs
}

// lose notes a cd to a directory that the text does not tell. The old ones stay possible when
// it may have failed.
func (d *shDirs) lose(sure bool) {
	next := []string{"~"}
	if !sure {
		next = append(next, d.dirs...)
	}
	d.dirs, d.before, d.unknown = next[:min(len(next), maxDirs)], d.dirs, true
}

var reAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)

// of returns the directories one command runs in: env -C, sudo -D, systemd-run
// --working-directory and the like change it for that command alone.
// at is the place of the file command in words.
func (d *shDirs) of(words []string, at int) *shDirs {
	out := d
	for i := 1; i < at; i++ {
		w, to := words[i], ""
		if !strings.HasPrefix(w, "-") {
			continue
		}
		if oneOf(w, "-C", "-D", "--chdir", "--working-directory", "--wd", "--cwd", "--directory") && i+1 < at {
			to = words[i+1]
			i++
		} else if (strings.HasPrefix(w, "-C") || strings.HasPrefix(w, "-D")) && len(w) > 2 {
			to = w[2:]
		} else if name, v, ok := strings.Cut(w, "="); ok && oneOf(name, "--chdir", "--working-directory", "--wd", "--wdns", "--cwd", "--directory") {
			to = v
		}
		if to == "" {
			continue
		}
		n := &shDirs{dirs: append([]string(nil), out.dirs...), unknown: out.unknown}
		// a relative value may also be something else (sudo -C 3), so the old directories stay
		n.follow([]string{"cd", "--", to}, strings.HasPrefix(to, "/"))
		out = n
	}
	return out
}

// shDirStack keeps the directories of a command line and of the subshells in it: a cd in
// parentheses ends with them.
type shDirStack struct{ levels []*shDirs }

func newShDirStack() *shDirStack { return &shDirStack{levels: []*shDirs{newShDirs()}} }

func (k *shDirStack) now() *shDirs { return k.levels[len(k.levels)-1] }

func (k *shDirStack) open(depth int) *shDirs {
	for len(k.levels) <= min(depth, 64) {
		d := *k.now()
		k.levels = append(k.levels, &d)
	}
	return k.now()
}

// enter returns the directories that a segment starts in.
func (k *shDirStack) enter(s shSegment) *shDirs {
	if s.low+1 < len(k.levels) {
		k.levels = k.levels[:s.low+1]
	}
	return k.open(s.depth)
}

// leave takes over the cd of a segment. In X=$(cd /srv && pwd) it belongs to the parentheses
// that opened inside the segment.
func (k *shDirStack) leave(s shSegment, sure bool) {
	d, words := k.open(s.end), s.Words
	for i := 1; i < len(words) && s.end > s.depth; i++ {
		if strings.HasSuffix(words[i-1], "$") && oneOf(words[i], "cd", "pushd", "chdir") {
			words = words[i:]
		}
	}
	d.follow(words, sure)
}

// aiWalkDirs calls check for every command with the directories it may run in, also for the
// commands in a quoted argument (ssh web 'cd /; …', trap '…' EXIT, "$(cd /; …)").
func aiWalkDirs(p shParsed, start *shDirs, nesting int, check func(*shDirs, []string, []shRedir) *aiBlock) *aiBlock {
	st, stack := newROState(), &shDirStack{levels: []*shDirs{start}}
	for i, s := range p.Segs {
		scripts := shScripts(s)
		s = s.command()
		dirs := stack.enter(s)
		if b := check(dirs, s.Words, s.Redirs); b != nil {
			return b
		}
		if nesting < 3 && len(scripts) > 0 {
			from := dirs.of(s.Words, len(s.Words))
			for _, script := range scripts {
				if q := shParse(script); q.Err == "" {
					in := *from
					if b := aiWalkDirs(q, &in, nesting+1, check); b != nil {
						return b
					}
				}
			}
		}
		st.at(p.Segs, i)
		stack.leave(s, st.sure)
	}
	return nil
}

var reCdWord = regexp.MustCompile(`(^|[\s;&|({` + "`" + `])(cd|pushd|chdir)(\s|$)`)

// shStringRunners take commands as text.
var shStringRunners = []string{"sh", "bash", "zsh", "dash", "ksh", "mksh", "ash", "fish", "csh", "tcsh", "eval", "ssh", "su", "runuser", "watch", "trap", "alias", "tmux", "screen",
	"script", "parallel", "env"}

// shScripts returns the arguments of a command that run as code: the ones of a shell, ssh or
// trap, and any other that holds a cd.
func shScripts(s shSegment) []string {
	if len(s.Words) == 0 {
		return nil
	}
	name, _ := cmdName(s.Words[0])
	text, runs := oneOf(name, shTextCommands...), false
	for _, w := range s.Words {
		if n, _ := cmdName(w); oneOf(n, shStringRunners...) {
			runs = !text
			break
		}
	}
	var out []string
	for i, w := range s.Words {
		switch {
		case strings.Contains(w, "$(") || strings.Contains(w, "`"):
			if runs || reCdWord.MatchString(w) {
				out = append(out, strings.NewReplacer("$(", ";(", "`", ";").Replace(w))
			}
		case text:
		case strings.ContainsAny(w, " \t\n;"):
			if runs || reCdWord.MatchString(w) {
				out = append(out, w)
			}
		case i > 1 && oneOf(w, "cd", "pushd", "chdir") && !strings.HasSuffix(s.Words[i-1], "$"): // ssh web cd / \; rm -rf etc
			return append(out, strings.Join(s.Words[i:], " "))
		}
	}
	return out
}

// shInDir resolves p in dir. A path that climbs out of the home directory is taken from "/",
// which is where root's home leads to.
func shInDir(dir, p string) string {
	if strings.HasPrefix(p, "/") {
		return cleanRemotePath(p)
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		dir, p = "~", strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/")
	}
	if !strings.HasPrefix(dir, "~") {
		return cleanRemotePath(strings.TrimSuffix(dir, "/") + "/" + p)
	}
	home, rest, _ := strings.Cut(dir, "/")
	c := path.Clean("./" + rest + "/" + p)
	switch {
	case c == ".":
		return home
	case c == ".." || strings.HasPrefix(c, "../"):
		for c == ".." || strings.HasPrefix(c, "../") {
			c = strings.TrimPrefix(strings.TrimPrefix(c, ".."), "/")
		}
		return cleanRemotePath("/" + c)
	}
	return home + "/" + c
}

// shPathCommands take files as their operands, so a relative operand means a file in the
// directory the line is in.
var shPathCommands = map[string]bool{
	"rm": true, "rmdir": true, "unlink": true, "mv": true, "cp": true, "install": true, "ln": true, "scp": true, "rsync": true, "tee": true,
	"chmod": true, "chown": true, "chgrp": true, "setfacl": true, "shred": true, "dd": true, "truncate": true, "find": true, "sed": true, "touch": true, "mkdir": true,
}

// shOnlyVariables reports whether every path of an rm is in a variable, so nothing that is
// written in the command is dangerous.
func shOnlyVariables(words []string) bool {
	at := shPathCommandAt(words)
	if at < 0 || words[at] != "rm" {
		return false
	}
	pos := positionals(words[at+1:])
	for _, p := range pos {
		if !strings.HasPrefix(p, "$") || strings.HasPrefix(p, "$(") || strings.Contains(p, "..") {
			return false
		}
	}
	return len(pos) > 0
}

// shRelative reports whether a word can be a path relative to the current directory.
func shRelative(w string) bool {
	return w != "" && !strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "/") && !strings.HasPrefix(w, "~") &&
		!strings.HasPrefix(w, "$") && !strings.HasPrefix(w, "`") && !strings.Contains(w, ":") && !isAllDigits(w)
}

// shPathCommandAt finds the file command of a line, also behind wrappers (-1 when there is none).
func shPathCommandAt(words []string) int {
	if at, _ := shPathCommandsAt(words); len(at) > 0 {
		return at[0]
	}
	return -1
}

// shPathCommandsAt returns every place where a file command may stand. The first one can be the
// value of an option (sudo -u find rm …), so whoever looks for danger looks at all of them.
// more is true when there are too many to look at.
func shPathCommandsAt(words []string) (at []int, more bool) {
	for i, w := range words {
		if name, _ := cmdName(w); shPathCommands[name] {
			if len(at) == 16 {
				return at, true
			}
			at = append(at, i)
		}
	}
	return at, false
}

// inDir returns the command as it reads from "/": relative operands of file commands and
// relative redirection targets are written with their directory. ok is false when nothing
// changes. roots are the operands that were rewritten. at is the place of the file command (-1
// when there is none).
func inDir(words []string, redirs []shRedir, dir string, at int) (w []string, r []shRedir, roots []string, ok bool) {
	w = append([]string(nil), words...)
	if at >= 0 {
		name, _ := cmdName(words[at])
		for i := at + 1; i < len(w); i++ {
			a := w[i]
			if name == "find" && i > at+1 && (strings.HasPrefix(a, "-") || a == "(" || a == "!") && !oneOf(a, "-H", "-L", "-P") {
				break // what follows are tests, not paths
			}
			switch {
			case name == "dd":
				if t := strings.TrimPrefix(a, "of="); t != a && shRelative(t) {
					w[i] = "of=" + shInDir(dir, t)
					roots = append(roots, shInDir(dir, t))
				}
			case shRelative(a):
				w[i] = shInDir(dir, a)
				roots = append(roots, w[i])
			}
		}
	}
	r = append([]shRedir(nil), redirs...)
	for i := range r {
		if r[i].writes() && shRelative(r[i].Target) {
			r[i].Target = shInDir(dir, r[i].Target)
			ok = true
		}
	}
	return w, r, roots, ok || len(roots) > 0
}

// aiCoreTrees hold the operating system itself.
var aiCoreTrees = []string{"/bin", "/boot", "/dev", "/efi", "/etc", "/lib", "/lib32", "/lib64", "/libx32", "/proc", "/root", "/sbin", "/sys", "/usr", "/var/lib", "/var/log"}

// isCoreRoot reports whether p is / or one of the system's own directories as a whole. The
// others in aiSystemDirs hold data and programs that an administrator puts there.
func isCoreRoot(p string) bool {
	p = strings.TrimSuffix(cleanRemotePath(p), "/*")
	return p == "/" || p == "" || oneOf(p, aiCoreTrees...) ||
		aiSystemDirs[p] && !oneOf(p, "/home", "/media", "/mnt", "/opt", "/srv", "/usr/local")
}

// isTempTree reports whether p is /var/tmp or lies in it: cleaning it up is as ordinary as /tmp.
func isTempTree(p string) bool {
	p = cleanRemotePath(p)
	return p == "/var/tmp" || strings.HasPrefix(p, "/var/tmp/") && !hasGlob(p)
}

// isCoreTarget reports whether p is a system directory or lies in a tree of the system.
func isCoreTarget(p string) bool {
	if isSystemTarget(p) {
		return true
	}
	for _, t := range aiCoreTrees {
		if strings.HasPrefix(p, t+"/") {
			return true
		}
	}
	return false
}

// aiBlockInDirs checks a command in every directory it may run in. A whole system directory
// is refused as if it had been written out. Data below /srv, /opt, /home and the like is a
// normal place to work in, so there the command needs an approval but is not refused.
func aiBlockInDirs(d *shDirs, words []string, redirs []shRedir, check func([]string, []shRedir) *aiBlock) *aiBlock {
	places, more := shPathCommandsAt(words)
	if len(places) == 0 {
		return aiBlockInDirsAt(d, words, redirs, -1, check)
	}
	var ask *aiBlock
	for _, at := range places {
		if b := aiBlockInDirsAt(d, words, redirs, at, check); b != nil && !b.Ask {
			return b
		} else if ask == nil {
			ask = b
		}
	}
	if ask == nil && more && (d.unknown || len(d.dirs) > 1 || d.dirs[0] != "~") {
		return &aiBlock{Rule: "relative_delete", Ask: true, Why: "too many file commands in one command to follow after a cd"}
	}
	return ask
}

func aiBlockInDirsAt(d *shDirs, words []string, redirs []shRedir, at int, check func([]string, []shRedir) *aiBlock) *aiBlock {
	var ask *aiBlock
	d = d.of(words, at)
	if at >= 0 {
		if name, _ := cmdName(words[at]); name == "find" { // find -delete means find . -delete
			words = findSpelledOut(words, at)
		}
	}
	for i, dir := range d.dirs {
		if dir == "~" {
			continue
		}
		w, r, roots, ok := inDir(words, redirs, dir, at)
		if !ok {
			continue
		}
		b := check(w, r)
		if b == nil {
			continue
		}
		if oneOf(b.Rule, "rm_root", "chmod_root", "mv_root") {
			core := false
			for _, t := range roots {
				core = core || isCoreTarget(t)
			}
			if !core {
				b = &aiBlock{Rule: "relative_delete", Ask: true, Why: b.Why + " (after cd " + dir + ")"}
			}
		}
		if !b.Ask && i == 0 {
			return b
		}
		if !b.Ask { // only when a cd before it failed
			b = &aiBlock{Rule: "relative_delete", Ask: true, Why: b.Why + ", if the command is in " + dir}
		}
		if ask == nil {
			ask = b
		}
	}
	if ask == nil && d.unknown && at >= 0 {
		name, _ := cmdName(words[at])
		args := words[at+1:]
		if pos := positionals(args); len(pos) > 0 && shRelative(pos[0]) && (name == "rm" && hasRecursive(args) || name == "find" && anyArg(args, "-delete")) {
			return &aiBlock{Rule: "relative_delete", Ask: true, Why: "deletes " + pos[0] + " in a directory that WRM cannot tell from the command"}
		}
	}
	return ask
}
