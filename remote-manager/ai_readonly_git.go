package main

import (
	"context"
	"strings"
	"time"
)

// ─── AI: READ-ONLY GIT ──────────────────────────────
//
// git reads its settings also from the repository it looks at (.git/config), and some of
// them name programs: core.fsmonitor and the filters of git status, the converters of git
// diff, a hook that runs when the index is refreshed. Whoever can write to a repository on a
// server could so run a program with the login of the person whose assistant looks at it.
// The options are checked like those of every other command; in addition WRM asks the
// server, before it runs a git command as read-only, whether the repository names a program,
// and if so the command goes to the normal approval.

const roGitLog = "-# -psuiEFPwbzmcaWRgtqr -n: -U: -S: -G: -L: -M? -C? --patch --no-patch --unified= --oneline --graph --decorate=? --no-decorate --all --branches=? --tags=? --remotes=? --glob= --exclude= " +
	"--stat=? --numstat --shortstat --name-only --name-status --summary --compact-summary --dirstat=? --max-count= --skip= --since= --after= --until= --before= --author= --committer= --grep= --regexp-ignore-case " +
	"--extended-regexp --fixed-strings --perl-regexp --all-match --invert-grep --merges --no-merges --min-parents= --max-parents= --first-parent --reverse --follow --pickaxe-regex --pickaxe-all --format= --pretty=? " +
	"--abbrev-commit --no-abbrev-commit --abbrev=? --no-abbrev --date= --relative-date --date-order --topo-order --author-date-order --ignore-all-space --ignore-space-change --ignore-space-at-eol --ignore-blank-lines --ignore-cr-at-eol " +
	"--color=? --no-color --word-diff=? --color-words=? --find-renames=? --find-copies=? --no-renames --diff-filter= --no-ext-diff --no-textconv --cached --staged --merge-base --raw --left-right --left-only --right-only --cherry-pick --cherry-mark --cherry " +
	"--cc --full-history --simplify-merges --simplify-by-decoration --ancestry-path=? --boundary --source --relative=? --no-relative --submodule=? --ignore-submodules=? --exit-code --quiet --check --full-index --binary --minimal --patience --histogram --diff-algorithm= " +
	"--function-context --inter-hunk-context= --text --no-prefix --src-prefix= --dst-prefix= --notes=? --no-notes --walk-reflogs --log-size --parents --children --no-walk=? --encoding= --root"

func roGit() *roSpec {
	log := ro(roGitLog, roWords, nil)
	// a name after git branch or git tag creates it, unless an option asks for a list
	listing := func(what string, options ...string) func(*roState, *roCall) string {
		options = append(options, "--list", "--contains", "--no-contains", "--merged", "--no-merged", "--points-at")
		return func(_ *roState, c *roCall) string {
			if len(c.Pos) > 0 && !c.has(options...) {
				return "a name without --list changes " + what
			}
			return ""
		}
	}
	refs := "--list --contains=? --no-contains=? --merged=? --no-merged=? --points-at= --sort= --format= --column=? --no-column --color=? --no-color -i --ignore-case --omit-empty"
	// a plain name of a configured remote: an address in its place would be a request to anywhere
	remote := func(from int) func(*roState, *roCall) string {
		return func(_ *roState, c *roCall) string {
			if n := c.pos(from); n != "" && (!reNftWord.MatchString(n) || strings.HasPrefix(n, ".")) {
				return "only the name of a configured remote, not an address"
			}
			return ""
		}
	}
	subs := map[string]*roSpec{
		"log": log, "diff": log, "show": log, "whatchanged": log,
		"status":        ro("-sbzv -u? --short --branch --porcelain=? --long --ignored=? --untracked-files=? --show-stash --ahead-behind --no-ahead-behind --column=? --no-column --ignore-submodules=? --renames --no-renames --find-renames=? --verbose --null", roWords, nil),
		"rev-parse":     ro("-q --short=? --abbrev-ref=? --verify --quiet --show-toplevel --git-dir --absolute-git-dir --git-common-dir --is-inside-work-tree --is-inside-git-dir --is-bare-repository --is-shallow-repository --show-prefix --show-cdup --symbolic-full-name --all --branches=? --tags=? --remotes=?", roWords, nil),
		"describe":      ro("--tags --all --always --long --dirty=? --broken=? --abbrev= --match= --exclude= --exact-match --candidates= --contains --first-parent", roWords, nil),
		"ls-files":      ro("-cdmosukztvi -x: --cached --deleted --modified --others --stage --unmerged --killed --exclude-standard --ignored --full-name --error-unmatch --eol --directory --no-empty-directory --exclude= --abbrev=? --deduplicate --recurse-submodules", roWords, nil),
		"ls-tree":       ro("-rdtlz --name-only --name-status --object-only --long --full-name --full-tree --abbrev=? --format=", roWords, nil),
		"blame":         ro("-wseltfncbp -L: -M? -C? --porcelain --line-porcelain --incremental --since= --date= --show-email --show-name --show-number --no-textconv --root --abbrev= --color-lines --color-by-age --first-parent --reverse", roWords, nil),
		"shortlog":      ro("-snec --summary --numbered --email --committer --since= --after= --until= --before= --all --no-merges --merges --group= --format= --author= --max-count= -#", roWords, nil),
		"cat-file":      ro("-tspe", roWords, nil),
		"rev-list":      ro("-# -n: --count --all --left-right --max-count= --skip= --since= --after= --until= --before= --no-merges --merges --first-parent --reverse --oneline --pretty=? --format= --abbrev-commit --author= --grep= --branches=? --tags=? --remotes=? --cherry-pick --timestamp --date-order --topo-order --no-walk=?", roWords, nil),
		"grep":          ro("-# -niIlLcwvEFPGhHpWqoa -e: -A: -B: -C: -m: --count --line-number --column --ignore-case --name-only --files-with-matches --files-without-match --cached --heading --break --color=? --no-color --word-regexp --fixed-strings --extended-regexp --basic-regexp --perl-regexp --and --or --not --all-match --max-depth= --max-count= --threads= --full-name --context= --after-context= --before-context= --show-function --function-context --text --quiet", roWords, nil),
		"branch":        ro("-arvl --all --remotes --verbose --show-current --abbrev=? --no-abbrev "+refs, roWords, listing("branches")),
		"tag":           ro("-l -n? "+refs, roWords, listing("tags", "-l")),
		"for-each-ref":  ro("--count= --sort= --format= --points-at= --merged=? --no-merged=? --contains=? --no-contains=? --ignore-case", roWords, nil),
		"merge-base":    ro("-a --all --is-ancestor --octopus --independent --fork-point", roWords, nil),
		"count-objects": ro("-vH --verbose --human-readable", roNone, nil),
		"version":       ro("--build-options", roNone, nil),
		"worktree":      ro("-vz --porcelain --verbose", roWords, roFirstOf(false, "list")),
		"ls-remote":     ro("-htqb --heads --tags --branches --refs --quiet --symref --exit-code --sort=", roWords, remote(0)),
		"remote": ro("-vn --verbose --all --push", roWords, func(st *roState, c *roCall) string {
			if len(c.Pos) == 0 {
				return ""
			}
			if why := roFirstOf(false, "show get-url")(st, c); why != "" {
				return why
			}
			return remote(1)(st, c)
		}),
		"reflog": ro(roGitLog, roWords, func(_ *roState, c *roCall) string {
			if oneOf(c.pos(0), "expire", "delete", "drop", "write", "exists") {
				return "git reflog " + c.pos(0) + " changes the reflog"
			}
			return ""
		}),
		"stash":  ro(roGitLog+" --include-untracked --only-untracked", roWords, roFirstOf(false, "list show")),
		"config": ro("-lz --list --get --get-all --get-regexp --get-urlmatch --show-origin --show-scope --name-only --global --local --system --worktree --null --type= --bool --int --path --includes --no-includes --default=", roWords, roNeeds("git config without --get changes settings", "-l", "--list", "--get", "--get-all", "--get-regexp", "--get-urlmatch")),
	}
	return ro("+first -P -C: --no-pager --no-optional-locks --literal-pathspecs --version", roWords, func(st *roState, c *roCall) string {
		if c.has("--version") {
			return ""
		}
		s := subs[c.pos(0)]
		if s == nil {
			return roSubs(subs)(st, c)
		}
		in := &roState{dirs: st.dirs, redirs: st.redirs}
		for _, d := range c.vals("-C") {
			if why := in.chdir(d, true); why != "" {
				return why
			}
		}
		call, why := s.parse(c.Pos[1:])
		if why != "" {
			return why
		}
		for _, f := range call.vals("--format", "--pretty") {
			if strings.Contains(f, "%G") {
				return "%G runs the program that checks signatures"
			}
		}
		if why := in.run(s, c.Pos[1:]); why != "" {
			return why
		}
		if a := call.Args; c.pos(0) == "diff" && len(call.Pos) == 2 && a[len(a)-2].Text != "--" {
			// with a name outside the repository git diff compares two files or folders, like diff -r
			// (not when -- separates a revision from a path)
			for _, p := range call.Pos {
				if w := p.Text; strings.HasPrefix(w, "/") || strings.HasPrefix(w, "~") || oneOf("..", strings.Split(w, "/")...) {
					return "outside the repository git diff compares whole folders: use diff"
				}
			}
		}
		words := append([]string{}, call.vals("-L")...)
		for _, p := range call.Pos {
			words = append(words, p.Text)
		}
		for _, w := range words {
			// HEAD:config/.env is the file too
			for _, f := range []string{w, w[strings.LastIndex(w, ":")+1:]} {
				if why := in.denied(f); why != "" {
					return w + ": " + why
				}
			}
		}
		return ""
	})
}

// roGitProgramKeys are the settings of a repository that name a program which a reading git
// command runs, or that make it fetch from a server (partial clones).
const roGitProgramKeys = `^(core\.(fsmonitor|sshcommand|askpass|gitproxy|alternaterefscommand)|credential\.(.*\.)?helper|protocol\.(.*\.)?allow|diff\.external|diff\..*\.(command|textconv)|filter\..*\.(clean|smudge|process)|gpg\.(.*\.)?program|hook\..*\.(command|event)|remote\..*\.(uploadpack|vcs|promisor)|extensions\.partialclone)$`

// roGitChecked is the last line of a probe that ran to its end. A login shell that does not
// understand the script (fish, csh) does not print it, and then git asks.
const roGitChecked = "wrm-git-checked"

// roGitNoRepo is what a probe reports when git diff would run outside a repository.
const roGitNoRepo = "wrm.no-repository"

// aiGitProbe returns the script that asks the server about the repositories a command line
// reads ("" when it does not use git). It repeats the leading cd commands and the -C options
// exactly as written, so it looks at the same repository.
func aiGitProbe(segs []shSegment) (string, string) {
	var git []shSegment
	st := newROState()
	for i, s := range segs {
		s.Redirs = nil // judged on their own (git log > file)
		// a git command that is not read-only goes to the approval anyway
		if st.at(segs, i); isGit(s) && st.segment(s).ReadOnly {
			git = append(git, s)
		}
	}
	if len(git) == 0 {
		return "", ""
	}
	prefix, leading := "", true
	for _, s := range segs {
		isCD := len(s.Words) > 0 && s.Words[0] == "cd"
		switch {
		case !isCD:
			leading = false
		case !leading || !oneOf(s.Op, "&&", ";", ""):
			return "", "git: WRM cannot tell in which folder it runs: put cd first, joined with &&, or use git -C <folder>"
		default:
			prefix += strings.Join(s.Raw, " ") + " " + nonEmpty(s.Op, ";") + " "
		}
	}
	body := ""
	for _, s := range git {
		words := s.words()
		for i, w := range words {
			if n, _ := cmdName(w.Text); n == "git" {
				words = words[i:]
				break
			}
		}
		c, why := roCommands["git"].parse(words[1:])
		if why != "" {
			return "", "git: " + why
		}
		if c.has("--version") {
			continue
		}
		body += "( "
		for i := 0; i < len(c.Args)-len(c.Pos); i++ {
			switch a := c.Args[i].Text; {
			case a == "-C":
				i++
				body += "CDPATH= cd -- " + c.Args[i].Raw + " && "
			case strings.HasPrefix(a, "-C"):
				return "", "git: write -C and the folder as two words"
			}
		}
		if c.pos(0) == "diff" {
			body += "wrm_repo; "
		}
		body += "wrm_git ); "
	}
	if body == "" {
		return "", ""
	}
	// Newer versions of git run core.fsmonitor also when they only read the index (seen with
	// 2.55): the probe itself never does.
	// --worktree also reads .git/config.worktree, where a repository can keep settings too
	return `wrm_run() { git -c core.fsmonitor= "$@"; }; wrm_one() { for f in --local --worktree; do wrm_run config $f --includes --get-regexp '` + roGitProgramKeys + `' 2>/dev/null; done; ` +
		`h=$(wrm_run rev-parse --git-path hooks/post-index-change 2>/dev/null) && [ -n "$h" ] && [ -x "$h" ] && echo "hooks.post-index-change $h"; }; ` +
		// submodules have a configuration of their own, and git status looks into them
		`wrm_git() { wrm_one; t=$(wrm_run rev-parse --show-toplevel 2>/dev/null) && [ -n "$t" ] && cd "$t" || return 0; ` +
		`wrm_run ls-files -s 2>/dev/null | grep '^160000 ' | cut -f2- | while IFS= read -r p; do [ -e "$p/.git" ] || continue; ` +
		`( cd "$p" 2>/dev/null || exit 0; wrm_one; wrm_run ls-files -s 2>/dev/null | grep -q '^160000 ' && echo "submodule.nested $p" ); done; return 0; }; ` +
		// without a repository git diff compares two folders
		`wrm_repo() { wrm_run rev-parse --git-dir >/dev/null 2>&1 || echo "` + roGitNoRepo + ` ."; }; ` +
		prefix + `{ ` + body + `}; echo ` + roGitChecked, ""
}

// isGit says whether a segment runs git, also behind assignments and wrappers (timeout 5 git).
func isGit(s shSegment) bool {
	words := s.words()
	for len(words) > 0 && strings.Contains(words[0].Text, "=") {
		words = words[1:]
	}
	inner, _, _, why := newROState().unwrap(words)
	if why != "" || len(inner) == 0 {
		return false
	}
	name, _ := cmdName(inner[0].Text)
	return name == "git"
}

// gitPrograms asks the server about the repositories a command line reads and says which
// programs they would make git run ("" when none, or when the line does not use git).
func (s *aiSession) gitPrograms(ctx context.Context, cmd string) string {
	p := shParse(cmd)
	if p.opaque() || p.Vars || p.Brace {
		return "" // not read-only, and no allow list covers it either
	}
	probe, why := aiGitProbe(p.Segs)
	if probe == "" {
		return why
	}
	out, _, err := s.exec(ctx, probe, "", 20*time.Second)
	if err != nil {
		return "WRM could not check the configuration of the repository"
	}
	return gitProbeAnswer(out)
}

func gitProbeAnswer(out string) string {
	out, checked := strings.CutSuffix(strings.TrimSpace(out), roGitChecked)
	if !checked {
		return "WRM could not check the configuration of the repository"
	}
	var keys []string
	for _, l := range strings.Split(out, "\n") {
		key, val, _ := strings.Cut(strings.TrimSpace(l), " ")
		switch {
		case key == "" || !strings.Contains(key, "."):
			continue
		case key == roGitNoRepo:
			return "outside a repository git diff compares whole folders: use diff"
		case key == "core.fsmonitor" && oneOf(strings.ToLower(val), "", "true", "false", "0", "1", "yes", "no", "on", "off"):
			continue // the built-in one
		case strings.HasSuffix(key, ".helper") && !strings.ContainsAny(val, "!/"):
			continue // git's own helpers: store, cache --timeout=900
		case !oneOf(key, keys...):
			keys = append(keys, truncateStr(key, 80))
		}
	}
	if len(keys) == 0 {
		return ""
	}
	return "the repository names programs that git would run (" + strings.Join(keys, ", ") + ")"
}
