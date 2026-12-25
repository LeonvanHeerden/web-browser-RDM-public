package main

import (
	"regexp"
	"slices"
	"strings"
)

// ─── AI: find AND WHAT GETS ITS NAMES ────────────────
//
// find … -delete and find … -exec rm are commands of their own, which blockWords reads. A line
// can also hand the names on: find … | xargs rm, rm $(find …), while read f; do rm "$f"; done.
// There are too many spellings of that to parse each one, so the line is read loosely here: quotes
// do not count, and sh -c, ssh and wrappers are looked through. What is certain is refused where
// find -exec rm would be; what only may be so asks.

// findStart splits the arguments of find into its starting points and the tests behind them. Real
// find reads its actions also behind --.
func findStart(args []string) (paths, tests []string) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case oneOf(a, "-H", "-L", "-P", "--") || strings.HasPrefix(a, "-O"):
		case a == "-D":
			i++
		case strings.HasPrefix(a, "-") || oneOf(a, "(", "!", ",", "$"):
			return paths, args[i:]
		default:
			paths = append(paths, a)
		}
	}
	return paths, nil
}

// findSpelledOut writes the find at words[at] with a starting point, which is . when it has none.
func findSpelledOut(words []string, at int) []string {
	paths, tests := findStart(words[at+1:])
	if len(paths) == 0 {
		paths = []string{"."}
	}
	return slices.Concat(words[:at+1], paths, tests)
}

// findMaxActions is how many -exec one command line may have. Every one is checked with
// everything that it may start.
const findMaxActions = 24

var (
	findDeletes = []string{"rm", "rmdir", "unlink", "shred", "truncate", "dd"}
	findRights  = []string{"chmod", "chown", "chgrp"}
	// what the end of -exec looks like before the quotes are gone
	findActionEnds = strings.NewReplacer(`\;`, " + ", `';'`, " + ", `";"`, " + ")
	reNumberedVar  = regexp.MustCompile(`\$\{?[@*0-9]`)
)

// looseSeg is one command of a line that was read without its quotes.
type looseSeg struct {
	words  []string
	dirs   *shDirs
	subs   []int // the substitutions it stands in, the outermost first
	opens  int   // the substitution that begins behind it: rm $(
	line   int   // pipelines have the same number
	piped  bool  // something is piped into it
	pipes  bool  // it is piped on
	direct bool  // it reads a file: xargs rm < list
}

// looseLine splits a line at everything that ends a command, whatever stands in quotes.
func looseLine(cmd string) []looseSeg {
	s := strings.NewReplacer(`'`, "", `"`, "", "\\\n", " ", `\`, "").Replace(findActionEnds.Replace(cmd))
	type level struct {
		sub  int // 0 for plain parentheses
		tick bool
		dirs *shDirs
	}
	stack := []level{{dirs: newShDirs()}}
	var out []looseSeg
	line, subs, piped := 1, 0, false
	start := 0
	// end closes the command that ends at i. sep is what stands there.
	end := func(i int, sep string) {
		words := strings.Fields(s[min(start, i):i])
		top := &stack[len(stack)-1]
		if len(words) > 0 {
			seg := looseSeg{words: words, line: line, piped: piped, pipes: sep == "|"}
			d := *top.dirs
			seg.dirs = &d
			for _, l := range stack {
				if l.sub > 0 {
					seg.subs = append(seg.subs, l.sub)
				}
			}
			if sep == "$(" {
				seg.opens = subs + 1
			}
			for _, w := range words {
				seg.direct = seg.direct || strings.Contains(w, "<")
			}
			out = append(out, seg)
			if at := slices.IndexFunc(words, func(w string) bool { return oneOf(w, "cd", "pushd", "popd", "chdir") }); at >= 0 && at < 4 {
				top.dirs.follow(words[at:], false)
			}
		}
		piped = sep == "|"
		if sep == ";" {
			line++
		}
	}
	push := func(sub, tick bool) {
		d := *stack[len(stack)-1].dirs
		l := level{tick: tick, dirs: &d}
		if sub {
			subs++
			l.sub = subs
		}
		if len(stack) < 64 {
			stack = append(stack, l)
		}
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case ';', '\n', '&', '|':
			next := byte(0)
			if i+1 < len(s) {
				next = s[i+1]
			}
			switch {
			case c == '&' && (i > 0 && (s[i-1] == '>' || s[i-1] == '<') || next == '>'): // 2>&1
				continue
			case c == '|' && next != '|':
				end(i, "|")
				if next == '&' {
					i++
				}
			default:
				end(i, ";")
				if next == c {
					i++
				}
			}
			start = i + 1
		case '(':
			sub := i > 0 && strings.IndexByte("$<>", s[i-1]) >= 0
			if sub {
				end(i-1, "$(")
			} else {
				end(i, "(")
			}
			push(sub, false)
			start = i + 1
		case ')':
			end(i, ")")
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			start = i + 1
		case '`':
			if stack[len(stack)-1].tick {
				end(i, ")")
				stack = stack[:len(stack)-1]
			} else {
				end(i, "$(")
				push(true, true)
			}
			start = i + 1
		}
	}
	end(len(s), "")
	return out
}

// looseCommand finds the first of names that may be a command of the segment: behind variables,
// options and programs that run another one, but not among the words of a program that WRM knows.
func looseCommand(words []string, names ...string) int {
	for i, w := range words {
		if strings.HasPrefix(w, "#") {
			return -1
		}
		name, _ := cmdName(w)
		switch {
		case oneOf(name, names...):
			return i
		case shKeywords[name], oneOf(name, shOtherWrappers...), oneOf(name, shRunners...), oneOf(name, shStringRunners...):
		case name == "find", roCommands[name] != nil, oneOf(name, shTextCommands...):
			return -1
		}
	}
	return -1
}

// looseVars returns the variables that a line fills from other commands: while read -r f,
// for f in $( … ), X=$( … ), mapfile -t A.
func looseVars(segs []looseSeg) []string {
	var out []string
	for _, s := range segs {
		for i, w := range s.words {
			switch {
			case oneOf(w, "read", "mapfile", "readarray"):
				for _, v := range s.words[i+1:] {
					if !strings.HasPrefix(v, "-") {
						out = append(out, v)
					}
				}
			case w == "for" && i+1 < len(s.words):
				out = append(out, s.words[i+1])
			case i == len(s.words)-1 && s.opens > 0 && strings.HasSuffix(w, "="):
				out = append(out, strings.TrimSuffix(w, "="))
			}
		}
	}
	return out
}

// takesNames reports whether the command at words[at] gets its files from elsewhere.
func (s looseSeg) takesNames(at int, vars []string) bool {
	if looseCommand(s.words[:at], "xargs", "parallel") >= 0 {
		return true
	}
	operands := 0
	for _, w := range s.words[at+1:] {
		switch {
		case strings.Contains(w, "{}"), reNumberedVar.MatchString(w):
			return true
		case strings.Contains(w, "$"):
			for _, v := range vars {
				if strings.Contains(w, "$"+v) || strings.Contains(w, "${"+v) {
					return true
				}
			}
			operands++
		case !strings.HasPrefix(w, "-") && !strings.ContainsAny(w, "<>"):
			operands++
		}
	}
	return operands == 0 && s.opens == 0
}

// aiFindFeeds checks what gets the names that find prints.
func aiFindFeeds(cmd string) *aiBlock {
	if !strings.Contains(findPlain.Replace(cmd), "find") {
		return nil
	}
	segs := looseLine(cmd)
	var finds, changes []int
	at := make([]int, len(segs))
	for i, s := range segs {
		if at[i] = looseCommand(s.words, "find"); at[i] >= 0 {
			finds = append(finds, i)
		} else if at[i] = looseCommand(s.words, slices.Concat(findDeletes, findRights, []string{"mv"})...); at[i] >= 0 {
			changes = append(changes, i)
		}
	}
	if len(finds) == 0 || len(changes) == 0 {
		return nil
	}
	if len(finds)*len(changes) > 400 {
		return &aiBlock{Rule: "delete_found", Ask: true, Why: "too many find commands to tell what is deleted"}
	}
	vars := looseVars(segs)
	var ask *aiBlock
	for _, c := range changes {
		s := segs[c]
		names := s.takesNames(at[c], vars)
		change, _ := cmdName(s.words[at[c]])
		for _, f := range finds {
			from := segs[f]
			within := s.opens > 0 && slices.Contains(from.subs, s.opens) // rm $(find …)
			if !within && !names {
				continue
			}
			sure := within || from.pipes || len(from.subs) > 0 || s.direct
			if b := from.feeds(at[f], change, sure); b != nil && !b.Ask {
				return b
			} else if ask == nil {
				ask = b
			}
		}
	}
	return ask
}

var findPlain = strings.NewReplacer(`'`, "", `"`, "", `\`, "")

// feeds says what it means when change gets the names of the find at words[at]. sure: it does get
// them; otherwise both only stand in the same line.
func (s looseSeg) feeds(at int, change string, sure bool) *aiBlock {
	paths, tests := findStart(s.words[at+1:])
	if len(paths) == 0 {
		paths = []string{"."}
	}
	var ask *aiBlock
	for _, p := range paths {
		for i, dir := range s.dirs.dirs {
			if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "$") {
				if i > 0 {
					break
				}
			}
			target := p
			if dir != "~" && shRelative(p) {
				target = shInDir(dir, p)
			}
			b := findFeedsTo(change, target, tests)
			if b != nil && !b.Ask && sure && i == 0 {
				return b
			}
			if b != nil && ask == nil {
				ask = &aiBlock{Rule: "delete_found", Ask: true, Why: b.Why}
			}
		}
	}
	return ask
}

func findFeedsTo(change, target string, tests []string) *aiBlock {
	if oneOf(change, findRights...) { // the same as chmod -R of the folder
		if target == "." {
			return nil
		}
		return blockWords([]string{change, "-R", "x", target})
	}
	core := target != "." && isCoreTarget(target)
	switch {
	case isTempTree(target), !core && (change == "mv" || !isProtectedDeleteTarget(target)):
		return nil
	case !core, change != "shred" && !isLogTreePath(target) && findDeletesNamedFilesOnly(target, tests):
		return &aiBlock{Rule: "delete_found", Ask: true, Why: change + " gets what find finds in " + target}
	case change == "shred":
		return &aiBlock{Rule: "shred_disk", Why: "shred gets what find finds in " + target}
	case isLogTreePath(target):
		return &aiBlock{Rule: "audit_off", Why: change + " gets the logs that find finds in " + target}
	}
	return &aiBlock{Rule: "rm_root", Why: change + " gets what find finds in the protected path " + target}
}
