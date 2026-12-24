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
	"setpriv", "gosu", "su-exec", "chpst", "softlimit", "setuidgid", "envuidgid", "envdir", "prlimit", "cpulimit", "tini", "dumb-init", "bwrap", "runcon", "sg", "ip",
	"dbus-run-session", "xvfb-run", "torsocks", "proxychains", "proxychains4", "eatmydata", "tmux", "screen", "at", "batch", "machinectl", "systemd-nspawn", "schroot",
	"lxc", "lxc-attach", "incus", "pct", "kubectl", "oc", "k3s", "crictl", "ctr", "ansible", "salt", "pssh", "pdsh", "clush", "parallel-ssh"}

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

// shTextCommands work with text, so a command among their arguments is only text.
var shTextCommands = []string{"echo", "printf", "grep", "egrep", "fgrep", "zgrep", "rg", "ag", "ack", "sed", "awk", "gawk", "mawk", "man", "info", "help", "tldr", "which",
	"whereis", "type", "whatis", "apropos", "history", "logger", "wall", "write", "mail", "mailx", "sendmail", "curl", "wget", "git", "hg", "svn", "gh", "glab", "jq", "yq",
	"cat", "less", "more", "head", "tail", "tee", "ls", "test", "[", "[[", "read", "export", "set", "local", "declare", "case", "for", "notify-send", "journalctl", "ausearch",
	"apt", "apt-get", "dnf", "yum", "zypper", "apk", "pacman", "dpkg", "rpm", "snap", "pip", "pip3", "npm", "yarn", "gem"}

// blockEmbedded looks for a delete of system directories in the arguments of a command WRM
// does not know: many programs start another one, and no list of them is complete.
func blockEmbedded(words []string) *aiBlock {
	name, _ := cmdName(words[0])
	if oneOf(name, shTextCommands...) {
		return nil
	}
	found := 0
	for i := 1; i < len(words) && found < 16; i++ {
		w, _ := cmdName(words[i])
		if !oneOf(w, "rm", "dd", "chmod", "chown", "shred", "mv", "find") {
			continue
		}
		found++
		// only system directories written out in full: tools have an rm of their own (mc rm -r x)
		tail := []string{w}
		for _, a := range words[i+1:] {
			if !strings.HasPrefix(a, "/") || isCoreTarget(cleanRemotePath(a)) || strings.HasPrefix(a, "/dev/") {
				if oneOf(w, "rm", "mv", "find") && oneOf(a, ".", "..", "*", "./") {
					continue
				}
				tail = append(tail, a)
			}
		}
		if b := blockSimple(tail, false); b != nil && !b.Ask && !b.Power && oneOf(b.Rule, "rm_root", "mv_root", "chmod_root", "dd_disk", "shred_disk") {
			return b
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
	dirs    []string
	unknown bool // a cd to somewhere that cannot be read from the text
}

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
		d.unknown = true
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
	if to == "-" || strings.HasPrefix(to, "~") && to != "~" && !strings.HasPrefix(to, "~/") || hasGlob(to) || strings.ContainsAny(to, "$`{") {
		d.unknown = true
		return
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
	if len(next) > 32 {
		d.unknown = true
		return
	}
	d.dirs = next
}

var reAssignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)

// of returns the directories one command runs in: env -C, sudo -D, systemd-run
// --working-directory and the like change it for that command alone.
func (d *shDirs) of(words []string) *shDirs {
	at := shPathCommandAt(words)
	out := d
	for i := 1; i < at; i++ {
		w, to := words[i], ""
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

// shRelative reports whether a word can be a path relative to the current directory.
func shRelative(w string) bool {
	return w != "" && !strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "/") && !strings.HasPrefix(w, "~") &&
		!strings.HasPrefix(w, "$") && !strings.HasPrefix(w, "`") && !strings.Contains(w, ":") && !isAllDigits(w)
}

// shPathCommandAt finds the file command of a line, also behind wrappers (-1 when there is none).
func shPathCommandAt(words []string) int {
	for i, w := range words {
		if name, _ := cmdName(w); shPathCommands[name] {
			return i
		}
	}
	return -1
}

// inDir returns the command as it reads from "/": relative operands of file commands and
// relative redirection targets are written with their directory. ok is false when nothing
// changes. roots are the operands that were rewritten.
func inDir(words []string, redirs []shRedir, dir string) (w []string, r []shRedir, roots []string, ok bool) {
	w = append([]string(nil), words...)
	if at := shPathCommandAt(words); at >= 0 {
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
	var ask *aiBlock
	d = d.of(words)
	for _, dir := range d.dirs {
		if dir == "~" {
			continue
		}
		w, r, roots, ok := inDir(words, redirs, dir)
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
		if !b.Ask {
			return b
		}
		ask = b
	}
	if ask == nil && d.unknown {
		if at := shPathCommandAt(words); at >= 0 {
			name, _ := cmdName(words[at])
			args := words[at+1:]
			if pos := positionals(args); len(pos) > 0 && shRelative(pos[0]) && (name == "rm" && hasRecursive(args) || name == "find" && anyArg(args, "-delete")) {
				return &aiBlock{Rule: "relative_delete", Ask: true, Why: "deletes " + pos[0] + " in a directory that WRM cannot tell from the command"}
			}
		}
	}
	return ask
}
