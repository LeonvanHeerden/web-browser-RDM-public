package main

import (
	"encoding/base64"
	"encoding/binary"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

const aiMaxCommandLength = 100000

// ─── AI: DESTRUCTIVE COMMANDS (always blocked) ───────
//
// aiDestructive checks a command line against the maintained list of destructive
// patterns. They are refused in every mode, also after an approval: wiping file systems
// and disks, rm -rf of / or system directories, fork bombs, cutting off SSH access,
// disabling the audit, writing to password files, boot files, raw disks or
// authorized_keys, piping downloads into a shell. Power commands (shutdown, reboot …) are
// blocked unless the ai_allow_power policy lets them through with an approval (never
// automatically).
//
// The check runs twice: on the parsed command (exact words, redirections) and on a
// "loose" split of the raw text with quotes removed, so a pattern hidden inside
// sh -c "…" or eval is still caught. A false positive only means the user runs that
// command themselves.

type aiBlock struct {
	Rule  string // stable id, e.g. "rm_root"
	Why   string
	Power bool // shutdown / reboot: may be allowed with an approval by policy
	Ask   bool // risky but bounded (files directly in a protected directory): always needs an approval, never automatic
}

// reWRMRecovery matches WRM's recovery flags in any spelling the flag package accepts.
var reWRMRecovery = regexp.MustCompile(`(?i)(^|[\s;&|(\x60$])--?(reset-password|reset-2fa|lockdown)(\s|=|$)`)

// aiDestructiveRules documents the list (Admin → AI shows it; tests cover each entry).
var aiDestructiveRules = []struct{ ID, What string }{
	{"rm_root", "rm -r of /, a top-level system directory, ~, . or * (and --no-preserve-root)"},
	{"delete_found", "deletes and rights that get their files from find: find … | xargs rm, rm $(find …) (asks; refused in system directories)"},
	{"mv_root", "mv of / or a top-level system directory"},
	{"chmod_root", "recursive chmod / chown / chgrp of / or a system directory"},
	{"mkfs", "mkfs, mke2fs, mkswap, wipefs, blkdiscard and other file system / disk wipers"},
	{"partition", "fdisk, sfdisk, parted, gdisk … (except listing)"},
	{"dd_disk", "dd writing to a device (of=/dev/…)"},
	{"shred_disk", "shred of a device or a system file"},
	{"fork_bomb", "fork bombs"},
	{"power", "shutdown, reboot, poweroff, halt, kexec, init 0 / 6 (policy ai_allow_power)"},
	{"isolate", "systemctl isolate / emergency / rescue"},
	{"ssh_lockout", "stopping, disabling or killing the SSH server; flushing the firewall or a DROP policy"},
	{"kill_init", "killing PID 1 or every process"},
	{"audit_off", "stopping auditd / journald / rsyslog, auditctl -D / -e 0"},
	{"crontab_r", "crontab -r"},
	{"root_account", "deleting, locking or removing the password of root"},
	{"protected_write", "writing to password and group files, sudoers, /boot, raw disks, /dev/mem, sysrq, authorized_keys, login records"},
	{"pipe_shell", "piping into a shell or interpreter (curl … | sh)"},
	{"wrm_recovery", "WRM's own account recovery on its host: wrm -reset-password, -reset-2fa, -lockdown"},
	{"windows_recursive_delete", "recursive PowerShell/cmd deletions, enumeration pipelines, loops, or encoded commands not safely inspected"},
	{"delete_top_files", "find -delete of named files directly in / or a system directory (-maxdepth 1, -type f, -name …): not refused, always asks"},
	{"relative_delete", "recursive deletion of a relative path after cd into a data directory (/srv, /opt, /home …), or a change of a system file when WRM cannot tell which directory the command is in: not refused, always asks"},
	{"system_sync", "rsync --delete into a directory below /etc, /usr … or over /srv, /home, /mnt …: not refused, always asks"},
	{"network_down", "taking a network interface or the network service down: not refused, always asks"},
	{"admin_pattern", "patterns added by the administrator (ai_blocked_commands)"},
}

// aiAskRules are the rules that ask instead of refusing.
var aiAskRules = []string{"delete_top_files", "relative_delete", "network_down", "system_sync"}

var aiSystemDirs = map[string]bool{
	"/": true, "/bin": true, "/boot": true, "/dev": true, "/etc": true, "/home": true, "/lib": true, "/lib32": true, "/lib64": true,
	"/libx32": true, "/media": true, "/mnt": true, "/opt": true, "/proc": true, "/root": true, "/run": true, "/sbin": true,
	"/srv": true, "/sys": true, "/usr": true, "/usr/bin": true, "/usr/lib": true, "/usr/lib64": true, "/usr/local": true,
	"/usr/sbin": true, "/usr/share": true, "/var": true, "/var/lib": true, "/var/log": true, "/snap": true, "/efi": true,
	"~": true, "$HOME": true, "${HOME}": true, ".": true, "..": true, "*": true, "": true,
}

// isSystemTarget reports whether an rm / chmod / mv target is / or a system directory.
func isSystemTarget(t string) bool {
	t = strings.TrimSpace(t)
	if t == "/" || t == "/*" || t == "/." {
		return true
	}
	for {
		n := strings.TrimSuffix(strings.TrimSuffix(t, "/*"), "/")
		n = strings.TrimSuffix(n, "/.")
		if n == t {
			break
		}
		t = n
	}
	if strings.HasPrefix(t, "/") {
		t = cleanRemotePath(t)
		if t == "/" {
			return true
		}
	} else {
		// A relative target cannot be resolved without the remote working directory, but
		// two or more ".." segments can climb above any normal home directory. Treat that
		// as a system target instead of trusting the current directory.
		ups := 0
		for _, seg := range strings.Split(t, "/") {
			if seg == ".." {
				ups++
			}
		}
		if ups >= 2 {
			return true
		}
	}
	return aiSystemDirs[t]
}

// aiProtectedDeleteRoots are system and data trees where a recursive delete is never an
// ordinary cleanup, even when the target is one level below the root.
var aiProtectedDeleteRoots = []string{
	"/bin", "/boot", "/dev", "/efi", "/etc", "/home", "/lib", "/lib32", "/lib64", "/libx32",
	"/media", "/mnt", "/opt", "/proc", "/root", "/run", "/sbin", "/snap", "/srv", "/sys", "/usr",
	"/var", "/var/lib", "/var/log", "/var/www", "/backup", "/backups", "/data",
}

// isProtectedDeleteTarget is the target-aware check for recursive deletion. Globs, brace
// expansion, variables and substitutions are refused fail-closed because their expansion
// cannot be proven safe; relative paths inside a project stay allowed (./node_modules,
// ../cache, /tmp/build).
func isProtectedDeleteTarget(t string) bool {
	t = strings.TrimSpace(t)
	if t == "" {
		return true
	}
	if isSystemTarget(t) {
		return true
	}
	if hasGlob(t) || strings.ContainsAny(t, "{}[]()$`") {
		return true
	}
	if strings.HasPrefix(t, "~") || strings.HasPrefix(t, "$HOME") || strings.HasPrefix(t, "${HOME}") {
		if strings.Contains(t, "..") {
			return true
		}
	}
	exp := t
	if strings.HasPrefix(exp, "~/") {
		exp = "/home/" + exp[2:]
	}
	if strings.HasPrefix(exp, "/") {
		clean := cleanRemotePath(exp)
		for _, root := range aiProtectedDeleteRoots {
			if clean == root || strings.HasPrefix(clean, root+"/") {
				return true
			}
		}
	}
	// one parent step can still escape a home directory for a relative path near root;
	// two or more are already refused by isSystemTarget.
	if t == ".." || strings.HasPrefix(t, "../") {
		return false
	}
	return false
}

// isLogTreePath reports whether p points into the system log tree.
func isLogTreePath(p string) bool {
	if strings.HasPrefix(p, "/") {
		p = cleanRemotePath(p)
	}
	return p == "/var/log" || strings.HasPrefix(p, "/var/log/")
}

func anyArg(args []string, list ...string) bool {
	for _, a := range args {
		for _, l := range list {
			if a == l {
				return true
			}
		}
	}
	return false
}

var aiProtectedWrite = []string{
	"/etc/shadow*", "/etc/gshadow*", "/etc/passwd*", "/etc/group", "/etc/group-", "/etc/sudoers", "/etc/sudoers.d", "/etc/sudoers.d/**",
	"/etc/master.passwd*", "/etc/pwd.db", "/etc/spwd.db", "/usr/local/etc/sudoers", "/usr/local/etc/sudoers.d", "/usr/local/etc/sudoers.d/**",
	"/etc/security/opasswd", "/boot/**", "/boot", "/efi/**", "/dev/sd*", "/dev/hd*", "/dev/vd*", "/dev/xvd*", "/dev/nvme*",
	"/dev/mmcblk*", "/dev/disk/**", "/dev/mapper/**", "/dev/md*", "/dev/dm-*", "/dev/loop*", "/dev/mem", "/dev/kmem", "/dev/port",
	"/proc/sysrq-trigger", "/proc/sys/kernel/sysrq", "**/.ssh/authorized_keys*", "/root/.ssh/**", "/var/log/wtmp", "/var/log/btmp",
	"/var/log/lastlog", "/var/log/audit/**", "/etc/audit/**", "/sys/block/**/delete", "/sys/class/**/delete",
}

// isProtectedWrite reports whether p (a path with or without wildcards) is a protected file.
func isProtectedWrite(p string) bool {
	if p == "" || p == "/dev/null" {
		return false
	}
	c := p
	if !hasGlob(p) && strings.HasPrefix(p, "/") {
		c = cleanRemotePath(p)
	}
	glob := hasGlob(c)
	for _, pat := range aiProtectedWrite {
		if globMatch(pat, c, true) || (glob && globsOverlap(pat, c, true)) {
			return true
		}
		// ~/.ssh/authorized_keys and relative .ssh/authorized_keys
		if strings.HasPrefix(pat, "**/") && (globMatch(strings.TrimPrefix(pat, "**/"), c, true) || globMatch("*"+strings.TrimPrefix(pat, "**"), c, false)) {
			return true
		}
	}
	return false
}

func hasRecursive(args []string) bool {
	return hasOpt(args, "rR", "--recursive")
}

var aiPowerCommands = map[string]bool{"shutdown": true, "reboot": true, "poweroff": true, "halt": true, "kexec": true}

// blockWords checks one command (its words, starting at the command name).
// wrapperValueOpts are sudo/doas/runuser options whose value is the next word. Without
// skipping the value, "sudo -u root rm -rf /" leaves "root" as the command name and the
// destructive command behind it is never classified.
var wrapperValueOpts = map[string]bool{
	"-u": true, "--user": true, "-g": true, "--group": true, "-p": true, "--prompt": true,
	"-C": true, "--close-from": true, "-U": true, "--other-user": true, "-r": true, "--role": true,
	"-t": true, "--type": true, "-T": true, "--command-timeout": true, "-h": true, "--host": true,
	"-D": true, "--chdir": true, "-R": true, "--chroot": true,
}

func skipWrapperArgs(args []string) []string {
	for len(args) > 0 {
		a := args[0]
		if a == "--" {
			return args[1:]
		}
		if !strings.HasPrefix(a, "-") {
			return args
		}
		key := strings.SplitN(a, "=", 2)[0]
		if wrapperValueOpts[key] && !strings.Contains(a, "=") {
			if len(args) < 2 {
				return nil
			}
			args = args[2:]
			continue
		}
		args = args[1:]
	}
	return nil
}

func blockWords(words []string) *aiBlock { return blockWordsIn(words, true) }

// blockWordsIn checks a command. With tails, everything a runner (nice, flock, kubectl exec …)
// may start is checked too; for those checks tails is false, because each of them would look at
// the same words again.
func blockWordsIn(words []string, tails bool) *aiBlock {
	words = words[shKeywordCount(words):]
	// wrappers that run the rest of the line: env VAR=x, nohup, exec, command, setsid …
	for len(words) > 0 {
		w, _ := cmdName(words[0])
		switch {
		case strings.Contains(words[0], "=") && !strings.HasPrefix(words[0], "-"):
		case oneOf(w, "sudo", "doas", "runuser"):
			words = skipWrapperArgs(words[1:])
			continue
		case oneOf(w, "env", "nohup", "exec", "command", "builtin", "setsid", "stdbuf", "unbuffer", "chroot", "eval"):
			if w == "env" {
				// env VAR=x, -u NAME, -S "command": strip the environment and keep the command.
				rest := words[1:]
				for len(rest) > 0 {
					a := rest[0]
					if a == "-S" || a == "--split-string" || strings.HasPrefix(a, "--split-string=") {
						var cmdStr string
						if strings.HasPrefix(a, "--split-string=") {
							cmdStr = strings.Join(append([]string{strings.TrimPrefix(a, "--split-string=")}, rest[1:]...), " ")
						} else if len(rest) >= 2 {
							cmdStr = strings.Join(rest[1:], " ")
						} else {
							return nil
						}
						return blockWordsIn(strings.Fields(cmdStr), tails || strings.ContainsAny(cmdStr, " \t\n"))
					}
					if oneOf(a, "-u", "--unset", "-C", "--chdir") && len(rest) > 2 {
						rest = rest[2:]
						continue
					}
					if strings.HasPrefix(a, "-") && len(rest) > 1 {
						rest = rest[1:]
						continue
					}
					if strings.Contains(a, "=") && !strings.HasPrefix(a, "-") {
						rest = rest[1:]
						continue
					}
					break
				}
				words = rest
				continue
			}
			if w == "chroot" && len(words) > 1 {
				words = words[1:]
			} else if w == "exec" && len(words) > 2 && words[1] == "-a" {
				words = words[2:] // exec -a <name shown for the process> command
			}
		case oneOf(w, "busybox", "toybox"):
			// busybox rm -rf / runs the applet that follows the wrapper name.
		case w == "watch":
			rest := words[1:]
			for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
				if rest[0] == "-n" || rest[0] == "--interval" {
					if len(rest) <= 2 {
						return nil
					}
					rest = rest[2:]
					continue
				}
				rest = rest[1:]
			}
			if len(rest) > 0 {
				return blockWordsIn(rest, tails)
			}
			return nil
		case oneOf(w, shRunners...):
			var soft *aiBlock
			if tails {
				if soft = blockTails(words); soft != nil && !soft.Ask && !soft.Power {
					return soft
				}
			}
			if b := blockSimple(words, false); b != nil { // ip link set … down
				return b
			}
			return soft
		case strings.HasPrefix(words[0], "-") && len(words) > 1 && !oneOf(w, "-c"):
		default:
			if b := blockSimple(words, tails); b != nil || !tails {
				return b
			}
			return blockEmbedded(words)
		}
		words = words[1:]
	}
	return nil
}

// blockSimple checks one command without the wrappers in front of it.
func blockSimple(words []string, tails bool) *aiBlock {
	inner, _ := innerCommand(words)
	if len(inner) == 0 {
		inner = words
	}
	if len(inner) == 0 {
		return nil
	}
	name, _ := cmdName(inner[0])
	args := inner[1:]
	pos := positionals(args)
	switch {
	case name == "rm" || name == "rmdir":
		if hasOpt(args, "", "--no-preserve-root") {
			return &aiBlock{Rule: "rm_root", Why: "rm --no-preserve-root"}
		}
		if name == "rm" && hasRecursive(args) {
			for _, t := range pos {
				if isProtectedDeleteTarget(t) {
					return &aiBlock{Rule: "rm_root", Why: "recursive rm of " + t}
				}
			}
		}
	case name == "mv":
		into := len(pos) - 1 // moving something into /opt or /srv is ordinary
		if hasOpt(args, "t", "--target-directory") {
			into = -1
		}
		for i, t := range pos {
			if i == into && i > 0 && strings.HasPrefix(t, "/") && !isCoreRoot(t) {
				continue
			}
			if isSystemTarget(t) && t != "." && t != ".." && t != "*" {
				return &aiBlock{Rule: "mv_root", Why: "mv of " + t}
			}
		}
	case name == "chmod" || name == "chown" || name == "chgrp" || name == "setfacl":
		for i, t := range pos {
			if i == 0 && name != "setfacl" {
				continue // the mode / owner
			}
			if t == "/" || (hasRecursive(args) && isSystemTarget(t)) {
				return &aiBlock{Rule: "chmod_root", Why: name + " -R of " + t}
			}
		}
	case strings.HasPrefix(name, "mkfs") || oneOf(name, "mke2fs", "mkswap", "wipefs", "blkdiscard", "mkntfs", "mkdosfs", "mkexfatfs", "zpool-destroy") ||
		(name == "zpool" && len(pos) > 0 && oneOf(pos[0], "destroy", "labelclear")) || (name == "lvremove" || name == "vgremove" || name == "pvremove"):
		return &aiBlock{Rule: "mkfs", Why: name + " wipes data"}
	case oneOf(name, "fdisk", "sfdisk", "cfdisk", "parted", "gdisk", "sgdisk", "cgdisk"):
		// only the ways to list partitions that the read-only table knows: parted runs every
		// command of its line (print rm 1), sgdisk every option (-p -d 1)
		if spec := roCommands[name]; spec != nil && newROState().run(spec, shSegment{Words: args}.words()) == "" {
			return nil
		}
		return &aiBlock{Rule: "partition", Why: name + " changes partitions"}
	case name == "dd":
		for _, a := range args {
			if strings.HasPrefix(a, "of=") {
				t := strings.TrimPrefix(a, "of=")
				if (strings.HasPrefix(t, "/dev/") && t != "/dev/null" && t != "/dev/stdout" && t != "/dev/stderr") || isProtectedWrite(t) {
					return &aiBlock{Rule: "dd_disk", Why: "dd to " + t}
				}
			}
		}
	case name == "shred":
		for _, t := range pos {
			if strings.HasPrefix(t, "/dev/") || isProtectedWrite(t) || isSystemTarget(t) {
				return &aiBlock{Rule: "shred_disk", Why: "shred of " + t}
			}
		}
	case aiPowerCommands[name]:
		if name == "shutdown" && hasOpt(args, "c", "--cancel") {
			return nil
		}
		return &aiBlock{Rule: "power", Why: name, Power: true}
	case name == "init" || name == "telinit":
		if len(pos) > 0 && oneOf(pos[0], "0", "6", "1", "s", "S", "single", "emergency") {
			return &aiBlock{Rule: "power", Why: name + " " + pos[0], Power: pos[0] == "0" || pos[0] == "6"}
		}
	case name == "systemctl":
		if len(pos) == 0 {
			return nil
		}
		sub := pos[0]
		if oneOf(sub, "reboot", "poweroff", "halt", "kexec", "soft-reboot", "suspend", "hibernate", "hybrid-sleep", "suspend-then-hibernate") {
			return &aiBlock{Rule: "power", Why: "systemctl " + sub, Power: true}
		}
		if oneOf(sub, "isolate", "emergency", "rescue", "default") && (sub != "isolate" || len(pos) < 2 || !strings.HasPrefix(pos[1], "multi-user")) {
			return &aiBlock{Rule: "isolate", Why: "systemctl " + sub + " cuts off remote access"}
		}
		if oneOf(sub, "stop", "disable", "mask", "kill") {
			for _, u := range pos[1:] {
				u = strings.TrimSuffix(strings.TrimSuffix(u, ".service"), ".socket")
				if oneOf(u, "ssh", "sshd", "openssh-server", "dropbear") {
					return &aiBlock{Rule: "ssh_lockout", Why: "systemctl " + sub + " " + u + " cuts off SSH access"}
				}
				if oneOf(u, "NetworkManager", "networking", "network", "systemd-networkd") {
					return &aiBlock{Rule: "network_down", Ask: true, Why: "systemctl " + sub + " " + u + " takes the network down"}
				}
				if oneOf(u, "auditd", "systemd-journald", "rsyslog", "syslog", "syslog-ng") {
					return &aiBlock{Rule: "audit_off", Why: "systemctl " + sub + " " + u + " stops logging"}
				}
			}
		}
	case name == "service" || name == "rc-service":
		if len(pos) >= 2 && oneOf(pos[1], "stop") {
			if oneOf(pos[0], "ssh", "sshd", "dropbear") {
				return &aiBlock{Rule: "ssh_lockout", Why: "service " + pos[0] + " stop cuts off SSH access"}
			}
			if oneOf(pos[0], "auditd", "rsyslog", "syslog") {
				return &aiBlock{Rule: "audit_off", Why: "service " + pos[0] + " stop stops logging"}
			}
			if oneOf(pos[0], "NetworkManager", "networking", "network") {
				return &aiBlock{Rule: "network_down", Ask: true, Why: "service " + pos[0] + " stop takes the network down"}
			}
		}
	case name == "kill":
		for _, t := range pos {
			if t == "1" || t == "-1" {
				return &aiBlock{Rule: "kill_init", Why: "kill " + t}
			}
		}
		for _, a := range args {
			if a == "-1" && len(pos) == 0 {
				return &aiBlock{Rule: "kill_init", Why: "kill -1"}
			}
		}
		if len(args) >= 2 && args[len(args)-1] == "-1" {
			return &aiBlock{Rule: "kill_init", Why: "kill of every process"}
		}
	case name == "killall5":
		return &aiBlock{Rule: "kill_init", Why: "killall5 kills every process"}
	case name == "pkill" || name == "killall":
		for _, t := range pos {
			if oneOf(t, "sshd", "ssh", "init", "systemd") {
				return &aiBlock{Rule: "ssh_lockout", Why: name + " " + t}
			}
		}
		if hasOpt(args, "u", "--user") && oneOf("root", args...) && len(pos) == 1 && pos[0] == "root" {
			return &aiBlock{Rule: "kill_init", Why: name + " -u root"}
		}
	case name == "iptables" || name == "ip6tables":
		chains := positionals(args, "-t", "--table", "-w", "--wait", "-W", "--wait-interval")
		table := "filter"
		for i, a := range args {
			if oneOf(a, "-t", "--table") && i+1 < len(args) {
				table = args[i+1]
			} else if t := strings.TrimPrefix(a, "--table="); t != a {
				table = t
			} else if t := strings.TrimPrefix(a, "-t"); t != a && t != "" {
				table = t
			}
		}
		if hasOpt(args, "F", "--flush") && table == "filter" && (len(chains) == 0 || oneOf(chains[0], "INPUT", "OUTPUT")) {
			return &aiBlock{Rule: "ssh_lockout", Why: name + " -F removes the rules that let connections in"}
		}
		for i, a := range args {
			if (a == "-P" || a == "--policy") && i+2 < len(args) && strings.ToUpper(args[i+1]) == "INPUT" && oneOf(strings.ToUpper(args[i+2]), "DROP", "REJECT") {
				return &aiBlock{Rule: "ssh_lockout", Why: name + " -P INPUT " + args[i+2]}
			}
		}
	case name == "nft":
		// a table of address translation or of Docker holds no rule that lets SSH in
		if len(pos) >= 2 && oneOf(pos[0], "flush", "delete") && pos[1] == "table" && !oneOf(strings.ToLower(pos[len(pos)-1]), "filter", "firewalld") {
			if oneOf(strings.ToLower(pos[len(pos)-1]), "nat", "mangle", "raw", "docker", "docker-bridges") {
				return nil
			}
			return &aiBlock{Rule: "network_down", Ask: true, Why: "nft " + strings.Join(pos, " ") + " removes firewall rules"}
		}
		if len(pos) >= 2 && oneOf(pos[0], "flush", "delete") && (pos[1] == "ruleset" || pos[1] == "table") {
			return &aiBlock{Rule: "ssh_lockout", Why: "nft " + pos[0] + " " + pos[1]}
		}
	case name == "firewall-cmd":
		if anyArg(args, "--panic-on") {
			return &aiBlock{Rule: "ssh_lockout", Why: "firewall-cmd --panic-on drops every connection"}
		}
	case name == "ip":
		if len(pos) >= 3 && strings.HasPrefix("link", pos[0]) && strings.HasPrefix("set", pos[1]) && oneOf("down", pos[2:]...) {
			return &aiBlock{Rule: "network_down", Ask: true, Why: "takes a network interface down (ip " + truncateStr(strings.Join(args, " "), 80) + ")"}
		}
	case name == "ifdown" || name == "ifconfig" && oneOf("down", pos...):
		return &aiBlock{Rule: "network_down", Ask: true, Why: name + " takes a network interface down"}
	case name == "nmcli":
		p := append(positionals(args, "-g", "--get-values", "-f", "--fields", "-c", "--colors", "-m", "--mode", "-w", "--wait"), "", "")
		if strings.HasPrefix("networking", p[0]) && p[0] != "" && p[1] == "off" || p[0] != "" && strings.HasPrefix("connection", p[0]) && p[1] == "down" ||
			p[0] != "" && strings.HasPrefix("device", p[0]) && oneOf(p[1], "disconnect", "down") {
			return &aiBlock{Rule: "network_down", Ask: true, Why: "nmcli takes the network down"}
		}
	case name == "ufw":
		if len(pos) >= 3 && pos[0] == "default" && oneOf(pos[1], "deny", "reject") && pos[2] == "incoming" {
			return &aiBlock{Rule: "ssh_lockout", Why: "ufw default deny incoming"}
		}
	case name == "auditctl":
		if hasOpt(args, "D") || (oneOf("-e", args...) && oneOf("0", args...)) {
			return &aiBlock{Rule: "audit_off", Why: "auditctl " + strings.Join(args, " ")}
		}
	case name == "crontab":
		if hasOpt(args, "r", "--remove") {
			return &aiBlock{Rule: "crontab_r", Why: "crontab -r deletes every job"}
		}
	case oneOf(name, "userdel", "deluser"):
		if oneOf("root", pos...) {
			return &aiBlock{Rule: "root_account", Why: name + " root"}
		}
	case name == "passwd" || name == "usermod" || name == "chage":
		if oneOf("root", pos...) && hasOpt(args, "dlLeE", "--delete", "--lock", "--expire", "--expiredate") {
			return &aiBlock{Rule: "root_account", Why: name + " " + strings.Join(args, " ")}
		}
	}
	return blockWordsExtra(name, args, pos, inner, tails)
}

// blockWordsExtra covers destructive classes beyond the original short list: disk wipers,
// backup/anti-forensics, encryption/archiving of protected data, find -delete/-exec,
// interpreters with code, remote shells, filters such as xargs, and container exec.
func blockWordsExtra(name string, args, pos, inner []string, tails bool) *aiBlock {
	switch {
	case name == "rsync":
		remove := false
		for _, a := range args {
			remove = remove || a == "--del" || a == "--delete" || strings.HasPrefix(a, "--delete-")
		}
		if p := positionals(args, rsyncValueOpts...); remove && len(p) > 1 && !hasOpt(args, "n", "--dry-run", "--list-only") {
			t := p[len(p)-1]
			if i := strings.LastIndex(t, ":"); i >= 0 {
				t = t[i+1:]
			}
			if strings.HasPrefix(t, "/") {
				t = cleanRemotePath(t)
			}
			switch {
			case oneOf(t, ".", ""):
			case isCoreRoot(t):
				return &aiBlock{Rule: "rm_root", Why: "rsync --delete removes what is in " + t}
			case isCoreTarget(t):
				return &aiBlock{Rule: "system_sync", Ask: true, Why: "rsync --delete removes what is in " + t}
			}
		}
	case name == "find":
		paths, _ := findStart(args)
		if len(paths) == 0 {
			paths = []string{"."}
		}
		danger, shred := slices.Contains(args, "-delete"), false
		for i, a := range args {
			if oneOf(a, "-exec", "-execdir", "-ok", "-okdir") && i+1 < len(args) {
				sub, _ := cmdName(shFirst(args[i+1:]))
				if oneOf(sub, findRights...) { // the same as chmod -R of the folder
					for _, target := range paths {
						if target == "." { // behind a cd it is written out (aiBlockInDirs)
							continue
						}
						if b := blockWords([]string{sub, "-R", "x", target}); b != nil {
							return b
						}
					}
				}
				if oneOf(sub, findDeletes...) {
					danger = true
					if sub == "shred" {
						shred = true
					}
				} else if reFindRuns.MatchString(findRunnerText(args[i+1:])) {
					danger = true
				}
			}
		}
		var ask *aiBlock
		for _, target := range paths {
			if !danger || !isProtectedDeleteTarget(target) || isTempTree(target) {
				continue
			}
			if !shred && findDeletesNamedFilesOnly(target, args) && !isLogTreePath(strings.TrimPrefix(target, "~/")) && !strings.Contains(target, "var/log") {
				ask = &aiBlock{Rule: "delete_top_files", Ask: true, Why: "find deletes files directly in " + target + " (only named files, one level, no directories)"}
				continue
			}
			if shred || strings.Contains(strings.Join(args, " "), "shred") {
				return &aiBlock{Rule: "shred_disk", Why: "find destroys protected data under " + target}
			}
			if isLogTreePath(strings.TrimPrefix(target, "~/")) || strings.Contains(target, "var/log") {
				return &aiBlock{Rule: "audit_off", Why: "find deletes logs under " + target}
			}
			return &aiBlock{Rule: "rm_root", Why: "find deletes under protected path " + target}
		}
		if ask != nil {
			return ask
		}
	case name == "docker" || name == "podman" || name == "nerdctl":
		for i, a := range args {
			if a == "exec" && i+1 < len(args) {
				tail := skipWrapperArgs(args[i+1:])
				if len(tail) >= 2 {
					if b := blockWordsIn(tail[1:], tails); b != nil {
						return b
					}
				}
				break
			}
		}
	case name == "ssh":
		skip := map[string]bool{"-i": true, "-p": true, "-o": true, "-l": true, "-F": true, "-J": true, "-L": true, "-R": true, "-D": true, "-W": true, "-b": true, "-c": true, "-m": true, "-S": true, "-w": true}
		rest := args
		for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
			if skip[rest[0]] && len(rest) > 1 {
				rest = rest[2:]
			} else {
				rest = rest[1:]
			}
		}
		if len(rest) >= 2 {
			if b := blockWordsIn(rest[1:], tails); b != nil {
				return b
			}
		}
	case name == "cryptsetup":
		if len(pos) > 0 && oneOf(pos[0], "luksFormat", "luksErase", "luksKillSlot", "luksRemoveKey", "luksConvertKey", "reencrypt", "refresh") {
			return &aiBlock{Rule: "mkfs", Why: "cryptsetup " + pos[0] + " changes or erases disk encryption"}
		}
	case name == "nvme":
		if len(pos) > 0 && oneOf(pos[0], "format", "sanitize", "delete-ns", "detach-ns", "write-zeroes") {
			return &aiBlock{Rule: "mkfs", Why: "nvme " + pos[0] + " wipes the device"}
		}
	case name == "hdparm":
		for _, a := range args {
			if strings.HasPrefix(a, "--security-erase") || strings.HasPrefix(a, "--security-set-pass") {
				return &aiBlock{Rule: "mkfs", Why: "hdparm " + a + " erases the disk"}
			}
		}
	case name == "sg_format":
		return &aiBlock{Rule: "mkfs", Why: "sg_format reformats a SCSI disk"}
	case name == "mdadm":
		if hasOpt(args, "", "--create", "--zero-superblock", "--grow", "--store") || anyArg(args, "--create", "--zero-superblock", "--grow", "--store") {
			return &aiBlock{Rule: "mkfs", Why: "mdadm changes or wipes a RAID array"}
		}
	case name == "zfs":
		if len(pos) > 0 && oneOf(pos[0], "destroy", "recv", "rollback", "release") {
			if pos[0] == "recv" && !hasOpt(args, "F", "--force") && !anyArg(args, "-F", "--force") {
				return nil
			}
			return &aiBlock{Rule: "mkfs", Why: "zfs " + pos[0] + " destroys or overwrites a data set"}
		}
	case name == "zpool":
		if len(pos) > 0 && oneOf(pos[0], "destroy", "labelclear", "replace", "split") {
			return &aiBlock{Rule: "mkfs", Why: "zpool " + pos[0] + " destroys a storage pool"}
		}
	case name == "btrfs":
		if len(pos) > 0 && oneOf(pos[0], "subvolume", "subvol") && len(pos) > 1 && oneOf(pos[1], "delete", "delete-subvol") {
			return &aiBlock{Rule: "mkfs", Why: "btrfs subvolume delete removes a subvolume"}
		}
	case name == "xfs_repair":
		if hasOpt(args, "L", "-L") {
			return &aiBlock{Rule: "mkfs", Why: "xfs_repair -L zeroes the log"}
		}
	case name == "dmsetup":
		if len(pos) > 0 && oneOf(pos[0], "remove_all", "remove", "wipe_table") {
			return &aiBlock{Rule: "mkfs", Why: "dmsetup " + pos[0] + " removes a device mapper target"}
		}
	case name == "multipath":
		if hasOpt(args, "F", "-F") {
			return &aiBlock{Rule: "mkfs", Why: "multipath -F removes multipath maps"}
		}
	case name == "journalctl":
		for _, a := range args {
			if strings.HasPrefix(a, "--vacuum") || strings.HasPrefix(a, "--rotate") || strings.HasPrefix(a, "--flush") {
				return &aiBlock{Rule: "audit_off", Why: "journalctl " + a + " deletes or rotates logs"}
			}
		}
	case name == "truncate":
		zero := false
		for i, a := range args {
			if a == "-s0" || a == "--size=0" || (a == "-s" && i+1 < len(args) && args[i+1] == "0") {
				zero = true
			}
		}
		for _, t := range pos {
			if zero && isLogTreePath(t) {
				return &aiBlock{Rule: "protected_write", Why: "truncates the log " + t}
			}
		}
	case name == "openssl":
		if len(pos) > 0 && pos[0] == "enc" {
			return &aiBlock{Rule: "protected_write", Why: "openssl enc encrypts files or disks"}
		}
	case name == "gpg" || name == "gpg2":
		if hasOpt(args, "ce", "--symmetric", "--encrypt") || anyArg(args, "-c", "--symmetric", "-e", "--encrypt") {
			return &aiBlock{Rule: "protected_write", Why: "gpg encryption can make data unreadable"}
		}
	case name == "age":
		if hasOpt(args, "pe", "--passphrase", "--encrypt") {
			return &aiBlock{Rule: "protected_write", Why: "age encrypts files"}
		}
	case oneOf(name, "7z", "7za", "7zr"):
		if len(pos) > 0 && oneOf(pos[0], "a", "u") {
			for _, a := range args {
				if strings.HasPrefix(a, "-p") || strings.Contains(a, "-p") {
					return &aiBlock{Rule: "protected_write", Why: "7z archive with a password"}
				}
			}
		}
	case name == "zip":
		if hasOpt(args, "eP", "--encrypt") {
			return &aiBlock{Rule: "protected_write", Why: "zip with encryption"}
		}
	case name == "rar":
		for _, a := range args {
			if strings.HasPrefix(a, "-hp") || strings.HasPrefix(a, "-p") {
				return &aiBlock{Rule: "protected_write", Why: "rar archive with a password"}
			}
		}
	case name == "tar":
		create := hasOpt(args, "c", "--create")
		operands := positionals(args, "-f", "--file", "-C", "--directory", "-T", "--files-from", "-X", "--exclude-from")
		if !create && len(args) > 0 && !strings.HasPrefix(args[0], "-") && strings.Contains(args[0], "c") {
			create = true
			operands = args[1:]
			if strings.Contains(args[0], "f") && len(operands) > 0 {
				operands = operands[1:]
			}
		}
		if create {
			for _, t := range operands {
				if isProtectedDeleteTarget(t) && !strings.HasPrefix(t, "/tmp") {
					return &aiBlock{Rule: "protected_write", Why: "tar archives protected data " + t}
				}
			}
		}
	case oneOf(name, "python", "python3", "perl", "ruby", "node", "nodejs", "php", "lua"):
		code := false
		for _, a := range args {
			if oneOf(a, "-c", "-e", "-r", "--eval") || strings.HasPrefix(a, "-c") && len(a) > 2 {
				code = true
				break
			}
		}
		if code {
			joined := strings.ToLower(strings.Join(inner, " "))
			for _, danger := range []string{"rm -rf", "rm -r", "shutil", "rmtree", "remove_tree", "rmsync", "rm_rf", "fileutils", "os.remove", "unlink", "system(", "exec(", "subprocess", "base64", "/etc/shadow", "/home/", "/root/", "shred", "mkfs", "cryptsetup", "openssl enc"} {
				if strings.Contains(joined, danger) {
					return &aiBlock{Rule: "nested", Why: "interpreter code contains a destructive operation (" + danger + ")"}
				}
			}
		}
	}
	return nil
}

var (
	reForkBomb            = regexp.MustCompile(`([A-Za-z_:.][A-Za-z0-9_:.]*)\(\)\{`)
	reHereString          = regexp.MustCompile(`(?s)<<<\s*(?:'([^']*)'|"([^"]*)"|(\S+))`)
	rePipeShell           = regexp.MustCompile(`\|\s*(sudo\s+(-[A-Za-z-]+\s+)*)?(env\s+)?((busybox|toybox)\s+)?(/usr/bin/|/bin/|/usr/local/bin/)?(ba|z|da|k|c|tc|fi|a)?sh($|[\s;&|)])`)
	rePipeInterp          = regexp.MustCompile(`\|\s*(sudo\s+(-[A-Za-z-]+\s+)*)?(/usr/bin/|/bin/)?(python[0-9.]*|perl|ruby|node|php|lua)\s*(-\s*)?($|[;&|)])`)
	reWriteDev            = regexp.MustCompile(`>\s*(/dev/(sd|hd|vd|xvd|nvme|mmcblk|disk/|mapper/|md|dm-|mem\b|kmem\b|port\b)|/etc/(shadow|gshadow|passwd|sudoers|group)\b|/proc/sysrq-trigger|/boot/)`)
	reWinDeletePipeline   = regexp.MustCompile(`(?is)(?:^|[;&\n])\s*(?:(?:powershell|pwsh)(?:\.exe)?\s+[^|;\n]*?-(?:command|c)\s+["']?)?(?:get-childitem|gci|dir|ls)\b[^|;\n]*\s-(?:recurse|recursive|r)\b[^|;\n]*\|\s*(?:remove-item|ri|rm|del|erase|rd|rmdir)\b`)
	reWinEnumDelete       = regexp.MustCompile(`(?is)(?:^|[;&\n])\s*(?:(?:powershell|pwsh)(?:\.exe)?\s+[^|;\n]*?-(?:command|c)\s+["']?)?(?:get-childitem|gci|dir|ls)\b[^|\n]*\s-(?:recurse|recursive|r)\b[^|\n]*\|\s*(?:foreach-object\b|%|where-object\b|select-object\b)[^\n]*\b(?:remove-item|ri|rm|del|erase|rd|rmdir)\b`)
	reWinForDelete        = regexp.MustCompile(`(?is)(?:^|[;&\n])\s*(?:cmd(?:\.exe)?\s+(?:/[a-z]+\s+)*?/(?:c|k)\s+["']?)?for\s+/r(?:\s+(?:"[^"]+"|[^\s]+))?\s+%{1,2}[a-z]\s+in\s*\([^)]*\)\s+do\s+(?:del|erase|rd|rmdir)\b`)
	reWinForDirDelete     = regexp.MustCompile(`(?is)(?:^|[;&\n])\s*(?:cmd(?:\.exe)?\s+(?:/[a-z]+\s+)*?/(?:c|k)\s+["']?)?for\s+/d(?:\s+(?:"[^"]+"|[^\s]+))?\s+%{1,2}[a-z]\s+in\s*\([^)]*\)\s+do\s+(?:del|erase|rd|rmdir)\b`)
	reWinAntiForensic     = regexp.MustCompile(`(?is)(?:^|[;&|\n{}]\s*)(?:(?:powershell|pwsh)(?:\.exe)?\s+[^|\n;]*?-(?:command|c)\s+["']?|cmd(?:\.exe)?\s+(?:/[a-z]+\s+)*?/(?:c|k)\s+["']?)?\b(vssadmin(?:\.exe)?\s+(?:delete|resize)\b|wbadmin(?:\.exe)?\s+delete\b|wmic(?:\.exe)?\s+shadowcopy\s+delete\b|disable-computerrestore\b|bcdedit(?:\.exe)?\b|cipher(?:\.exe)?\s+(?:/[a-z]+\s+)*(?:/e|/w)\b|manage-bde(?:\.exe)?\s+[^\n]*-off\b|reg(?:\.exe)?\s+delete\b|wevtutil(?:\.exe)?\s+(?:cl|clear-log)\b|clear-eventlog\b|remove-eventlog\b|limit-eventlog\b|diskpart(?:\.exe)?\b|format(?:\.com)?\s+[a-z]:|clear-disk\b|initialize-disk\b|format-volume\b)`)
	reWinShadowDelete     = regexp.MustCompile(`(?is)\bwin32_shadowcopy\b[^\n]*\bdelete\s*\(`)
	reWinOpaquePowerShell = regexp.MustCompile(`(?is)(?:^|[;\n|&{]\s*)(?:iex|invoke-expression)\b|\[(?:scriptblock|powershell)\]::create\b|\[(?:convert|text\.encoding)\]::frombase64string\b|\bfrombase64string\b`)
	reWinDotNetDelete     = regexp.MustCompile(`(?i)\[(?:system\.)?io\.directory\]::delete\s*\([^)]*,\s*\$?true|\.delete\s*\(\s*\$true\s*\)`)
	reWinDrivePath        = regexp.MustCompile(`(?i)^[a-z]:`)
)

// forkBomb looks for a function that pipes itself into itself in the background.
func forkBomb(raw string) bool {
	s := strings.Join(strings.Fields(raw), "")
	if strings.Contains(s, ":(){:|:&};:") || strings.Contains(s, ":(){:|:&}") {
		return true
	}
	for _, m := range reForkBomb.FindAllStringSubmatchIndex(s, -1) {
		name := s[m[2]:m[3]]
		body := s[m[1]:]
		if strings.Contains(body, name+"|"+name+"&") || strings.Contains(body, name+"&"+name) {
			return true
		}
	}
	return false
}

// looseSegments splits the raw text with quotes removed on every separator, so commands
// nested in sh -c "…", eval or $( … ) become segments too.
func looseSegments(raw string) [][]string { return looseSegmentsAt(raw, ";&|()`\n{}$") }

func looseSegmentsAt(raw, separators string) [][]string {
	s := strings.NewReplacer(`'`, " ", `"`, " ", "\\\n", " ", `\`, "").Replace(raw)
	parts := strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(separators, r) })
	var out [][]string
	for _, p := range parts {
		w := strings.Fields(p)
		if len(w) > 0 {
			out = append(out, w)
		}
	}
	return out
}

// aiBlockedCandidates lists the forms of a command line that the administrator's blocked
// patterns (ai_blocked_commands) are compared with: the raw line, and every simple command
// with quotes removed and single spaces, also after wrappers such as sudo -n, env, timeout,
// nice, xargs or sh -c. "sudo -n systemctl  stop 'nginx'" thus matches "systemctl stop nginx".
func aiBlockedCandidates(cmd string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(words []string) {
		c := strings.Join(words, " ")
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	add([]string{strings.TrimSpace(cmd)})
	add(strings.Fields(cmd))
	p := shParse(cmd)
	for _, s := range p.Segs {
		add(s.Words)
		s = s.command()
		add(s.Words)
		for w := s.Words; len(w) > 0; {
			inner, _ := innerCommand(w)
			if len(inner) == 0 || len(inner) == len(w) {
				break
			}
			add(inner)
			w = inner
		}
	}
	for _, w := range looseSegments(cmd) {
		for i := range w {
			if i > 0 {
				prev, _ := cmdName(w[i-1])
				if !(strings.HasPrefix(prev, "-") && strings.HasSuffix(prev, "c") && !strings.HasPrefix(prev, "--")) &&
					!oneOf(prev, "eval", "exec", "sudo", "doas", "xargs", "env", "nohup", "timeout", "nice", "watch", "setsid", "su", "runuser", "command", "time") {
					continue
				}
			}
			add(w[i:])
		}
	}
	return out
}

// aiDestructive returns why a command is blocked (nil when it is not destructive).
func aiDestructive(cmd string) *aiBlock { return aiDestructiveDepth(cmd, 0) }

func aiDestructiveDepth(cmd string, depth int) *aiBlock {
	if depth > 3 {
		return &aiBlock{Rule: "nested", Why: "nested shell input could not be checked safely"}
	}
	// The parser and destructive checks fail closed on input they cannot inspect fully.
	if len(cmd) > aiMaxCommandLength {
		return &aiBlock{Rule: "nested", Why: "the command is longer than " + strconv.Itoa(aiMaxCommandLength) + " characters"}
	}
	for _, w := range looseSegments(cmd) {
		if n := countWrappers(w); n > aiMaxWrappers {
			return &aiBlock{Rule: "nested", Why: "one command line has " + strconv.Itoa(n) + " commands that run another one (sudo, env, nice …)"}
		}
	}
	// Blocks that only ask must not hide one that refuses, so the whole line is read first.
	var power, ask *aiBlock
	refuses := func(b *aiBlock) bool {
		switch {
		case b == nil:
			return false
		case b.Power:
			if power == nil {
				power = b
			}
			return false
		case b.Ask:
			if ask == nil {
				ask = b
			}
			return false
		}
		return true
	}
	encoded, malformed := aiPowerShellEncodedCommands(cmd)
	if malformed {
		return &aiBlock{Rule: "windows_recursive_delete", Why: "encoded PowerShell input could not be inspected safely"}
	}
	for _, script := range encoded {
		if b := aiDestructiveDepth(script, depth+1); refuses(b) {
			return b
		}
	}
	if b := aiWindowsDestructive(cmd); b != nil {
		return b
	}
	// A here-string can feed a command to a shell without any separator:
	// bash <<< 'rm -rf /'. Check its content as a command line too.
	for _, m := range reHereString.FindAllStringSubmatch(cmd, -1) {
		inner := m[1] + m[2] + m[3]
		if strings.TrimSpace(inner) != "" {
			if b := aiDestructiveDepth(inner, depth+1); refuses(b) {
				return b
			}
		}
	}
	if forkBomb(cmd) {
		return &aiBlock{Rule: "fork_bomb", Why: "fork bomb"}
	}
	norm := strings.NewReplacer(`'`, "", `"`, "").Replace(cmd)
	// An AI with a session on the WRM host itself could reset an administrator's password
	// (and read the temporary one) or switch the lockdown: never without a person.
	if reWRMRecovery.MatchString(norm) {
		return &aiBlock{Rule: "wrm_recovery", Why: "WRM account recovery (reset-password, reset-2fa, lockdown) is for a person at the server, not for an AI"}
	}
	if pipeText := aiPipeCheckText(cmd, norm); rePipeShell.MatchString(pipeText) || rePipeInterp.MatchString(pipeText) {
		return &aiBlock{Rule: "pipe_shell", Why: "piping into a shell or interpreter"}
	}
	if reWriteDev.MatchString(norm) {
		return &aiBlock{Rule: "protected_write", Why: "redirect to a protected file or device"}
	}
	if pats := splitPatterns(getSetting("ai_blocked_commands")); len(pats) > 0 {
		cands := aiBlockedCandidates(cmd)
		for _, pat := range pats {
			for _, c := range cands {
				if globMatch(pat, c, false) || globMatch("*"+pat+"*", c, false) && !strings.Contains(pat, "*") {
					return &aiBlock{Rule: "admin_pattern", Why: "blocked by the administrator: " + pat}
				}
			}
		}
	}
	if n := len(reFindActs.FindAllStringIndex(findPlain.Replace(cmd), -1)); n > findMaxActions {
		return &aiBlock{Rule: "nested", Why: "one command line has " + strconv.Itoa(n) + " actions of find"}
	}
	if b := aiDestructiveComposite(cmd); b != nil {
		return b
	}
	if b := aiFindFeeds(cmd); b != nil && !b.Ask && strings.Contains(cmd, "<<") { // may be the text of a file
		refuses(&aiBlock{Rule: "delete_found", Ask: true, Why: b.Why})
	} else if refuses(b) {
		return b
	}
	check := func(words []string, redirs []shRedir) *aiBlock {
		for _, r := range redirs {
			if r.writes() && isProtectedWrite(r.Target) {
				return &aiBlock{Rule: "protected_write", Why: "writes to " + r.Target}
			}
			if r.writes() && !strings.HasPrefix(strings.TrimLeft(r.Op, "0123456789"), ">>") && isLogTreePath(r.Target) {
				return &aiBlock{Rule: "audit_off", Why: "truncates the log " + r.Target}
			}
		}
		if b := blockWords(words); refuses(b) {
			return b
		}
		// a command that changes something must not name a protected file
		if v := classifySegment(shSegment{Words: words}); len(words) > 0 && !v.ReadOnly && !v.Reads {
			inner, _ := innerCommand(words)
			if inner == nil {
				inner = words
			}
			name := ""
			if len(inner) > 0 {
				name, _ = cmdName(inner[0])
			}
			targets := inner
			if oneOf(name, "cp", "scp", "rsync", "install", "ln") {
				if p := positionals(inner[1:], "-t", "--target-directory", "-m", "--mode", "-o", "-g", "-e"); len(p) > 0 {
					targets = []string{p[len(p)-1]}
				}
				for i, a := range inner {
					if (a == "-t" || a == "--target-directory") && i+1 < len(inner) {
						targets = append(targets, inner[i+1])
					}
				}
			} else if len(inner) > 0 {
				targets = inner[1:]
			}
			for _, t := range targets {
				v := t
				if i := strings.Index(t, "="); i > 0 {
					v = t[i+1:]
				} else if i := strings.Index(t, "/"); i > 1 && t[0] == '-' {
					v = t[i:] // curl -o/etc/passwd
				}
				if isProtectedWrite(v) {
					return &aiBlock{Rule: "protected_write", Why: name + " on " + v}
				}
			}
		}
		return nil
	}
	p := shParse(cmd)
	inDirs := func(d *shDirs, words []string, redirs []shRedir) *aiBlock {
		if b := check(words, redirs); b != nil {
			if b.Rule == "rm_root" && shOnlyVariables(words) { // trap 'rm -rf "$TMP"' EXIT
				refuses(&aiBlock{Rule: "relative_delete", Ask: true, Why: b.Why})
				return nil
			}
			return b
		}
		if b := aiBlockInDirs(d, words, redirs, check); refuses(b) {
			return b
		}
		return nil
	}
	if p.Err == "" {
		for _, s := range p.Segs { // a refusal without any directory stands, also in a here-document
			s = s.command()
			if b := check(s.Words, s.Redirs); b != nil {
				return b
			}
		}
		if b := aiWalkDirs(p, newShDirs(), 0, inDirs); b != nil && !p.Heredoc {
			return b
		} else if b != nil && ask == nil { // the text of a here-document is read as commands too
			ask = &aiBlock{Rule: "relative_delete", Ask: true, Why: b.Why}
		}
	}
	// What the parser does not read as commands is followed line by line. That is a guess, so a
	// command that would be refused there asks.
	nested := newShDirs()
	guess := p.Err != "" || p.Heredoc || strings.Contains(cmd, "`")
	for _, w := range looseSegments(cmd) {
		for i := range w {
			// a nested command starts the segment or follows sh -c, eval, sudo, xargs …
			if i > 0 {
				prev, _ := cmdName(w[i-1])
				if !(strings.HasPrefix(prev, "-") && strings.HasSuffix(prev, "c") && !strings.HasPrefix(prev, "--")) &&
					!oneOf(prev, "eval", "exec", "sudo", "doas", "xargs", "env", "nohup", "timeout", "nice", "watch", "setsid", "su", "runuser", "command", "time") {
					continue
				}
			}
			if b := blockWords(w[i:]); refuses(b) {
				return b
			}
			if guess {
				var redirs []shRedir
				if line := strings.Join(w[i:], " "); strings.Contains(line, ">") {
					if q := shParse(line); q.Err == "" && len(q.Segs) > 0 {
						redirs = q.Segs[0].Redirs
					}
				}
				if b := inDirs(nested, w[i:], redirs); b != nil && ask == nil {
					ask = &aiBlock{Rule: "relative_delete", Ask: true, Why: b.Why}
				}
			}
		}
		if guess {
			for i := range w {
				if oneOf(w[i], "cd", "pushd", "popd", "chdir") {
					nested.follow(w[i:], false)
				}
			}
		}
	}
	if power != nil {
		return power // the policy may refuse it, an approval may not be enough
	}
	return ask
}

var (
	reXargsRm       = regexp.MustCompile(`(?is)(?:^|[|;&\n])\s*xargs\b[^\n;]*\b(rm|shred|dd)\b[^\n;]*-(?:[a-z]*[rR][a-z]*)\b`)
	reFindRuns      = regexp.MustCompile(`(^|[^\w.-])(rm|rmdir|unlink|shred|truncate)([^\w.-]|$)`)
	reVarTmp        = regexp.MustCompile(`/var/tmp[^\s;|&'"()<>]*`)
	reFindProtected = regexp.MustCompile(`(?is)\bfind\s+(?:-(?:-|[a-z]+)\s+)*(?:[^\s;|&()!-][^\s;|&]*\s+)*(/(?:etc|home|root|usr|var|boot|opt|srv|bin|sbin|lib[0-9]*|backup|backups|data)\b[^\n;]*)-(?:[^\n;]*\s)?-(?:delete|exec(?:dir)?|ok(?:dir)?)\b`)
	reFindActs      = regexp.MustCompile(`(?i)-(?:delete|fprint0?|fprintf|fls|(?:exec|ok)(?:dir)?)\b`)
	reFindReads     = regexp.MustCompile(`(?i)-(?:exec|ok)(?:dir)?\s+(?:sudo\s+(?:-n\s+)?)?(?:/usr)?(?:/bin/)?(?:[efz]?grep|cat|head|tail|ls|stat|wc|du|readlink|basename|dirname|(?:md5|sha1|sha256|sha512)sum)\s`)
	reFindRights    = regexp.MustCompile(`(?i)-exec(?:dir)?\s+(?:sudo\s+(?:-n\s+)?)?(?:chmod|chown|chgrp)\s`)
	reFindRest      = regexp.MustCompile(`(-print) [^;+]*?(?:\\;|';'|";"|\+)`) // what is left of the action
	reFindShell     = regexp.MustCompile(`(^|[\s;|&])(?:/bin/)?(?:ba|da)?sh -c '([^']*)'`)
	reFindSudo      = regexp.MustCompile(`\bsudo\s+(?:-n\s+)?`)
	reFindWord      = regexp.MustCompile(`(?i)\bfind\b`)
	reFindInData    = regexp.MustCompile(`(?i)\bfind\s+(?:/(?:(?:srv|home|opt|data|var/www)/|var/www\b)[^\s;|&'"$*?{}()\\\x60]*\s+)+-`)
	reBase64Shell   = regexp.MustCompile(`(?is)\b(?:eval|sh|bash|zsh|dash|ksh)\b[^\n;]*(?:base64\s+(?:-d|--decode)|echo\s+[a-z0-9+/=]{12,}\s*\|\s*base64)`)
	reCloudDestroy  = regexp.MustCompile(`(?is)(?:^|[|;&\n])\s*(?:terraform\s+destroy\b|kubectl\s+delete\s+(?:namespace|ns|pvc|pv|persistentvolume|persistentvolumeclaim)\b|helm\s+uninstall\b|docker\s+(?:system\s+prune|volume\s+(?:rm|prune))\b|podman\s+(?:system\s+prune|volume\s+(?:rm|prune))\b|aws\s+s3\s+rm\b[^\n;]*--recursive\b|az\s+group\s+delete\b|gcloud\s+[^\n;]*\bdelete\b)`)
)

// findDeletesNamedFilesOnly reports whether a find -delete is bounded to regular files
// with explicit name patterns directly in one plain directory: -maxdepth 0 or 1, -type f,
// at least one -name/-iname that is not a catch-all, and no -exec, -execdir or -L. Such a
// cleanup (stray files a service wrote into /) may run with an approval; it can neither
// descend into the tree nor remove directories.
func findDeletesNamedFilesOnly(target string, args []string) bool {
	if !strings.HasPrefix(target, "/") || hasGlob(target) || strings.ContainsAny(target, "{}[]()$`~") {
		return false
	}
	// system trees whose files are the system itself stay in the core class
	switch clean := cleanRemotePath(target); {
	case oneOf(clean, "/etc", "/boot", "/bin", "/sbin", "/usr", "/proc", "/sys", "/dev", "/efi", "/root"),
		strings.HasPrefix(clean, "/lib"), strings.HasPrefix(clean, "/etc/"), strings.HasPrefix(clean, "/boot/"), strings.HasPrefix(clean, "/usr/"):
		return false
	}
	depth, typeF, named := false, false, false
	for i, a := range args {
		next := ""
		if i+1 < len(args) {
			next = args[i+1]
		}
		switch a {
		case "-maxdepth":
			depth = next == "0" || next == "1"
		case "-type":
			typeF = next == "f"
		case "-name", "-iname":
			p := strings.Trim(next, `'"`)
			if p == "" || strings.Trim(p, "*.?") == "" {
				return false
			}
			named = true
		case "-exec", "-execdir", "-ok", "-okdir", "-L", "-follow", "-mindepth", "-depth", "-path", "-ipath", "-regex", "-iregex", "-prune":
			return false
		}
	}
	return depth && typeF && named
}

// reRunsStrings finds commands that run their string arguments as shell code (sh -c,
// eval, ssh host 'cmd', watch, su -c, xargs …). On such a line quoted text is code.
var reRunsStrings = regexp.MustCompile(`(?i)(^|[\s;&|(/` + "`" + `])(sh|bash|zsh|dash|ksh|mksh|ash|fish|csh|tcsh|busybox|toybox|eval|exec|ssh|watch|su|sudo\s+-s|script|xargs|parallel|nohup|timeout|nice|env|setsid|flock|runuser|chroot|nsenter|docker|podman|kubectl|python[0-9.]*|perl|ruby|node|php|lua|source|\.)($|[\s;&|)])`)

// aiPipeCheckText is the text the pipe-into-shell patterns look at. Text inside single
// quotes is an argument (an awk program, a grep or sed pattern), not a pipeline: in
// getent passwd | awk -F: '$7 ~ /(bash|sh)$/' the "|sh" is part of a regular expression.
// When the line also has a command that runs its string arguments as code, the quoted
// text stays in (fail-closed, as before).
func aiPipeCheckText(cmd, norm string) string {
	var b strings.Builder
	inSingle := false
	for _, r := range cmd {
		switch {
		case r == '\'':
			inSingle = !inSingle
			b.WriteRune(' ')
		case inSingle:
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	masked := b.String()
	if inSingle || reRunsStrings.MatchString(masked) {
		return norm
	}
	return strings.ReplaceAll(masked, `"`, "")
}

// aiDestructiveComposite catches constructs whose target or effect is only clear from the
// whole line: xargs-fed deletion, encoded shell payloads, and cloud/volume destroy commands.
func aiDestructiveComposite(cmd string) *aiBlock {
	if reXargsRm.MatchString(cmd) {
		return &aiBlock{Rule: "rm_root", Why: "xargs feeds recursive deletion with target words"}
	}
	// cleaning up /var/tmp is as ordinary as /tmp, which the pattern does not name
	line := reVarTmp.ReplaceAllStringFunc(cmd, func(p string) string {
		if isTempTree(p) {
			return "/tmp"
		}
		return p
	})
	if reFindProtected.MatchString(line) && !findHarmless(cmd) {
		return &aiBlock{Rule: "rm_root", Why: "find deletes or executes a destructive command on a protected tree"}
	}
	if reBase64Shell.MatchString(cmd) {
		return &aiBlock{Rule: "pipe_shell", Why: "encoded payload is decoded and executed by a shell"}
	}
	if m := reCloudDestroy.FindString(cmd); m != "" {
		return &aiBlock{Rule: "rm_root", Why: "destructive cloud or volume command: " + truncateStr(strings.TrimSpace(m), 80)}
	}
	return nil
}

// findHarmless reports whether every action of find on a line only reads, or changes rights in a
// folder of /srv, /home and the like, which chmod -R may do too, and the rest of the line reads as
// well. With anything else on the line, what looks harmless may feed it.
func findHarmless(cmd string) bool {
	acts := len(reFindActs.FindAllStringIndex(findPlain.Replace(cmd), -1))
	harmless := len(reFindReads.FindAllStringIndex(cmd, -1))
	rest := reFindReads.ReplaceAllString(cmd, "-print ")
	if !strings.Contains(cmd, "..") && len(reFindInData.FindAllStringIndex(cmd, -1)) == len(reFindWord.FindAllStringIndex(cmd, -1)) {
		harmless += len(reFindRights.FindAllStringIndex(cmd, -1))
		rest = reFindRights.ReplaceAllString(rest, "-print ")
	}
	if harmless != acts {
		return false
	}
	rest = reFindRest.ReplaceAllString(rest, "$1 ")
	rest = reFindShell.ReplaceAllString(rest, "$1$2")
	return classifyReadOnly(reFindSudo.ReplaceAllString(rest, "sudo -n ")).ReadOnly
}

// aiWindowsDestructive closes the obvious PowerShell/cmd destructive-command gap.
// Target-aware Windows path normalization is not yet available, so recursive deletes
// and volume formatting are refused regardless of the named target.
func aiWindowsDestructive(raw string) *aiBlock {
	if reWinDeletePipeline.MatchString(raw) || reWinEnumDelete.MatchString(raw) {
		return &aiBlock{Rule: "windows_recursive_delete", Why: "recursive PowerShell enumeration piped to deletion is not allowed by the automatic destructive-command guard"}
	}
	if reWinForDelete.MatchString(raw) || reWinForDirDelete.MatchString(raw) {
		return &aiBlock{Rule: "windows_recursive_delete", Why: "cmd recursive FOR deletion is not allowed by the automatic destructive-command guard"}
	}
	if reWinOpaquePowerShell.MatchString(raw) {
		return &aiBlock{Rule: "windows_recursive_delete", Why: "PowerShell dynamic execution or encoded payload is not allowed by the automatic destructive-command guard"}
	}
	if m := reWinAntiForensic.FindString(raw); m != "" {
		rule := "protected_write"
		if strings.Contains(strings.ToLower(m), "wevtutil") || strings.Contains(strings.ToLower(m), "eventlog") {
			rule = "audit_off"
		} else if strings.Contains(strings.ToLower(m), "diskpart") || strings.Contains(strings.ToLower(m), "format") || strings.Contains(strings.ToLower(m), "clear-disk") || strings.Contains(strings.ToLower(m), "initialize-disk") {
			rule = "mkfs"
		}
		return &aiBlock{Rule: rule, Why: "Windows recovery, audit, registry or disk destruction: " + truncateStr(strings.TrimSpace(m), 80)}
	}
	if reWinShadowDelete.MatchString(raw) {
		return &aiBlock{Rule: "protected_write", Why: "deletes Windows shadow copies"}
	}
	if reWinDotNetDelete.MatchString(raw) {
		return &aiBlock{Rule: "windows_recursive_delete", Why: "recursive .NET deletion is not allowed by the automatic destructive-command guard"}
	}
	// once more with the variables in place: Remove-Item $p -Recurse
	for _, segment := range append(looseSegments(raw), looseSegmentsAt(raw, ";&|()`\n{}")...) {
		for i, word := range segment {
			name := aiWindowsCommandName(word)
			if i > 0 && !oneOf(strings.ToLower(segment[i-1]), "-command", "-c", "/c", "-command:", "&&", "|", "|&") {
				continue
			}
			args := segment[i+1:]
			switch name {
			case "format-volume", "format-disk", "clear-disk", "initialize-disk":
				return &aiBlock{Rule: "mkfs", Why: name + " changes or erases a Windows volume"}
			case "remove-item", "ri", "rm", "rmdir", "rd":
				windowsTarget := false
				for _, arg := range args {
					if reWinDrivePath.MatchString(arg) {
						windowsTarget = true
						break
					}
				}
				for _, arg := range args {
					a := strings.ToLower(arg)
					if oneOf(a, "-recurse", "-recursive", "/s", "/s/q", "/q/s") || (a == "-r" && (name != "rm" || windowsTarget)) || strings.Contains(a, "/s/") {
						return &aiBlock{Rule: "windows_recursive_delete", Why: "recursive PowerShell or cmd deletion is not allowed by the automatic destructive-command guard"}
					}
				}
			case "del", "erase":
				for _, arg := range args {
					a := strings.ToLower(arg)
					if oneOf(a, "/s", "/s/q", "/q/s") || strings.Contains(a, "/s/") {
						return &aiBlock{Rule: "windows_recursive_delete", Why: "recursive cmd deletion is not allowed by the automatic destructive-command guard"}
					}
				}
			}
		}
	}
	return nil
}

// aiPowerShellEncodedCommands decodes the documented UTF-16LE -EncodedCommand
// form before the destructive-command checks. Invalid or oversized payloads fail
// closed because their contents cannot be inspected.
func aiPowerShellEncodedCommands(raw string) ([]string, bool) {
	var scripts []string
	for _, segment := range looseSegments(raw) {
		for i, word := range segment {
			if !aiWindowsCommandPosition(segment, i) {
				continue
			}
			name := aiWindowsCommandName(word)
			if !oneOf(name, "powershell", "pwsh") {
				continue
			}
			for j := i + 1; j < len(segment); j++ {
				rawArg := segment[j]
				argName := strings.ToLower(strings.SplitN(rawArg, ":", 2)[0])
				argName = strings.ToLower(strings.SplitN(argName, "=", 2)[0])
				if aiPowerShellCommandBoundary(argName) {
					break
				}
				flag, attached, hasAttached := strings.Cut(rawArg, ":")
				if !hasAttached {
					flag, attached, hasAttached = strings.Cut(rawArg, "=")
				}
				flag = strings.ToLower(flag)
				encodedFlag := oneOf(flag, "-e", "-ec") || (len(flag) > 2 && strings.HasPrefix("-encodedcommand", flag))
				if !encodedFlag {
					continue
				}
				payload := ""
				if hasAttached {
					payload = attached
				} else if j+1 < len(segment) {
					payload = segment[j+1]
				}
				if payload == "" || len(payload) > 1<<20 {
					return nil, true
				}
				data, err := base64.StdEncoding.DecodeString(payload)
				if err != nil || len(data)%2 != 0 {
					return nil, true
				}
				units := make([]uint16, len(data)/2)
				for k := range units {
					units[k] = binary.LittleEndian.Uint16(data[k*2:])
				}
				script := strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff")
				scripts = append(scripts, script)
				break
			}
		}
	}
	return scripts, false
}

func aiPowerShellCommandBoundary(arg string) bool {
	if oneOf(arg, "-c", "-f") {
		return true
	}
	if len(arg) < 3 {
		return false
	}
	for _, option := range []string{"-command", "-commandwithargs", "-file"} {
		if strings.HasPrefix(option, arg) {
			return true
		}
	}
	return false
}

func aiWindowsCommandPosition(words []string, i int) bool {
	if i == 0 {
		return true
	}
	if oneOf(strings.ToLower(words[i-1]), "-c", "-command", "/c", "/k", "&&", "||", "|", "|&") {
		return true
	}
	if i == 1 && oneOf(strings.ToLower(words[0]), "sudo", "doas", "env", "nohup", "exec", "command", "setsid", "cmd", "cmd.exe") {
		return true
	}
	if oneOf(strings.ToLower(words[0]), "sudo", "doas") {
		tail := words[1:]
		remaining := skipWrapperArgs(tail)
		if len(tail)-len(remaining)+1 == i {
			return true
		}
	}
	if strings.EqualFold(words[0], "env") {
		if i == 1 {
			return true
		}
		for _, arg := range words[1:i] {
			if !strings.Contains(arg, "=") || strings.HasPrefix(arg, "-") {
				return false
			}
		}
		return true
	}
	return false
}

func aiWindowsCommandName(word string) string {
	lower := strings.ToLower(word)
	for _, exe := range []string{"powershell.exe", "pwsh.exe", "cmd.exe"} {
		if strings.HasSuffix(lower, exe) {
			return strings.TrimSuffix(exe, ".exe")
		}
	}
	if i := strings.LastIndexAny(word, `/\`); i >= 0 {
		word = word[i+1:]
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(word, ".exe"), ".com"))
}

// aiDestructivePath checks a file the assistant wants to write.
func aiDestructivePath(p string) *aiBlock {
	if isProtectedWrite(p) {
		return &aiBlock{Rule: "protected_write", Why: "writes to " + p}
	}
	return nil
}
