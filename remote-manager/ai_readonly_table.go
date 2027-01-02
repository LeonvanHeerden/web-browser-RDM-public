package main

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// ─── AI: THE READ-ONLY COMMANDS ─────────────────────
//
// One line per command; the notation is explained in ai_readonly.go. When you add an option,
// read its manual page first: it must not write a file, run a program, load a library or a
// plugin, read a list of files or options from a file, talk to another machine, show the
// environment of processes, or run for ever. +reads is only for commands that cannot write to a
// file they name with any option or subcommand: their arguments are not compared with the
// protected files (/boot, /etc/passwd …) when the command asks.

// roSubs runs the spec of a subcommand (docker ps …): the outer spec stops at the first
// operand, so everything after it belongs to the subcommand.
func roSubs(subs map[string]*roSpec) func(*roState, *roCall) string {
	return func(st *roState, c *roCall) string {
		if len(c.Pos) == 0 {
			return "a subcommand is required"
		}
		s := subs[c.pos(0)]
		if s == nil {
			return "the subcommand " + c.pos(0) + " may change something"
		}
		return st.run(s, c.Pos[1:])
	}
}

// roFirstOf accepts a command whose first operand is one of the reading subcommands.
func roFirstOf(allowEmpty bool, list string) func(*roState, *roCall) string {
	subs := strings.Fields(list)
	return func(_ *roState, c *roCall) string {
		switch s := c.pos(0); {
		case s == "" && allowEmpty, oneOf(s, subs...):
			return ""
		case s == "":
			return "a subcommand is required"
		default:
			return "the subcommand " + s + " may change the system"
		}
	}
}

// roUnitEnv: systemctl show and show-environment print variables, which the rest of the line must
// not take apart: systemctl show-environment | cut -d= -f2.
func roUnitEnv(then func(*roState, *roCall) string) func(*roState, *roCall) string {
	return func(st *roState, c *roCall) string {
		props := strings.ToLower(strings.Join(c.vals("-p", "--property", "-P"), ","))
		shows := c.pos(0) == "show-environment" || c.pos(0) == "show" && (props == "" || strings.Contains(props, "env"))
		if shows && !st.namesStay() {
			return "variables may hold secrets, and WRM cannot recognise them without their names: name the properties with -p"
		}
		if shows && c.has("-P") {
			return "the value is shown without its name"
		}
		return then(st, c)
	}
}

// jqPath reports whether the output of docker inspect goes to a jq that leaves the text of the
// variables whole: a plain path alone (jq '.[0].Config'), or one that leads away from them, and
// then anything may follow (jq '.[0].State | {Status, ExitCode}' | head).
func (st *roState) jqPath() bool {
	if len(st.sinks) == 0 || len(st.sinks[0].Words) == 0 || st.sinks[0].Words[0] != "jq" {
		return false
	}
	prog := ""
	for _, w := range st.sinks[0].Words[1:] {
		if oneOf(w, "-r", "-c", "-C", "-M", "-S") {
			continue
		}
		if prog != "" {
			return false
		}
		prog = w
	}
	if len(st.sinks) == 1 && reJQPath.MatchString(prog) {
		return true
	}
	if strings.Contains(prog, "$") || strings.Contains(prog, "input") {
		return false
	}
	// .[0] | .State is .[0].State
	stages := strings.Split(strings.ReplaceAll(prog, " ", ""), "|")
	first := stages[0]
	if reJQItem.MatchString(first) && len(stages) > 1 {
		first += stages[1]
	}
	m := reJQAway.FindStringSubmatch(first)
	if m == nil {
		return false
	}
	// A list of what holds no variables: Spec, ContainerConfig, Settings and, with podman,
	// Config.CreateCommand hold them as Config.Env does.
	below := strings.FieldsFunc(m[2], func(r rune) bool { return r == '.' || r == '[' })
	switch m[1] {
	case "Config":
		return len(below) > 0 && oneOf(below[0], "Image", "User", "WorkingDir", "Cmd", "Entrypoint", "Labels", "ExposedPorts", "Healthcheck", "Hostname", "Volumes", "StopSignal", "Tty")
	case "Spec":
		return len(below) > 0 && oneOf(below[0], "Name", "Mode", "Labels", "EndpointSpec", "UpdateConfig", "RollbackConfig")
	}
	return oneOf(m[1], "State", "Mounts", "NetworkSettings", "HostConfig", "Name", "Id", "ID", "Image", "ImageName", "Created", "CreatedAt", "UpdatedAt", "RestartCount", "Platform", "Driver",
		"LogPath", "GraphDriver", "SizeRw", "SizeRootFs", "RepoTags", "RepoDigests", "Size", "Architecture", "Os", "RootFS", "Endpoint", "UpdateStatus", "Version")
}

// roNeeds asks for at least one of the options.
func roNeeds(why string, options ...string) func(*roState, *roCall) string {
	return func(_ *roState, c *roCall) string {
		if c.has(options...) {
			return ""
		}
		return why
	}
}

// roEnds refuses an interval without a count: vmstat 1 never ends.
func roEnds(_ *roState, c *roCall) string {
	if c.numbers() == 1 {
		return "an interval without a count never ends"
	}
	return ""
}

func roMax(n int, why string) func(*roState, *roCall) string {
	return func(_ *roState, c *roCall) string {
		if len(c.Pos) > n {
			return why
		}
		return ""
	}
}

// roOneInput is for commands that write the second file they are given (uniq in out). The shell
// puts every match of an unquoted wildcard on the line, so one word may be two files; and xxd
// takes an option after the file for the file to write.
func roOneInput(why string) func(*roState, *roCall) string {
	return func(_ *roState, c *roCall) string {
		if len(c.Pos) > 1 {
			return why
		}
		if len(c.Pos) == 1 && c.Args[len(c.Args)-1] != c.Pos[0] {
			return why + ": write the options before the file"
		}
		if len(c.Pos) == 1 && c.Pos[0].globbed() {
			return why + ", and the wildcard may match several: write the name in full"
		}
		return ""
	}
}

// roGlobalOptions checks what stands before the subcommand. Every tool reads these options in its
// own way: kubectl takes the word after an option it does not know there for its value (kubectl
// -A events delete … deletes events), and zypper -p wants an address. flags take no value,
// values take the next word. The first word after them must be the one WRM takes for the subcommand.
func roGlobalOptions(c *roCall, flags, values string) string {
	for i := 0; i < len(c.Args); i++ {
		name, _, attached := strings.Cut(c.Args[i].Text, "=")
		switch {
		case !strings.HasPrefix(name, "-"):
			if len(c.Pos) == 0 || c.Args[i] != c.Pos[0] {
				return "the subcommand is not clear: write the options after it"
			}
			return ""
		case oneOf(name, strings.Fields(flags)...):
		case len(name) > 2 && name[1] != '-' && oneOf(name[:2], strings.Fields(values)...): // -nprod
		case oneOf(name, strings.Fields(values)...):
			if !attached {
				i++
			}
		default:
			return "write " + name + " after the subcommand"
		}
	}
	return ""
}

var roCommands map[string]*roSpec

func init() {
	t := map[string]*roSpec{}
	add := func(names, options string, operands roOperands, check func(*roState, *roCall) string) {
		s := ro(options, operands, check)
		for _, n := range strings.Fields(names) {
			t[n] = s
		}
	}

	// ─── files: content ───
	add("cat", "+reads +inert -AbeEnstTuv --show-all --number --number-nonblank --show-ends --show-tabs --show-nonprinting --squeeze-blank", roFiles, nil)
	add("head", "+reads +inert -# -n: -c: -qvz --lines= --bytes= --quiet --silent --verbose --zero-terminated", roFiles, nil)
	add("tail", "+reads +inert -# -n: -c: -qvz --lines= --bytes= --quiet --silent --verbose --zero-terminated", roFiles, nil) // -f never ends
	add("tac", "+reads +inert -br -s: --before --regex --separator=", roFiles, nil)
	add("nl", "+reads +inert -b: -d: -f: -h: -i: -l: -n: -s: -v: -w: -p --body-numbering= --number-format= --number-width=", roFiles, nil)
	add("zcat bzcat xzcat zstdcat", "+inert -fqv --force --quiet", roFiles, nil)
	add("wc", "+reads +inert -clmwL --bytes --chars --lines --words --max-line-length", roFiles, nil)
	add("cut", "+reads +inert -b: -c: -d: -f: -nsz --bytes= --characters= --delimiter= --fields= --only-delimited --complement --output-delimiter= --zero-terminated", roFiles, nil)
	add("column", "+reads +inert -t -x -n -e -J -s: -o: -c: -N: -R: -H: -W: -T: -O: --table --separator= --output-separator= --table-columns= --table-right= --table-hide= --json --output-width=", roFiles, nil)
	add("fold fmt", "+reads +inert -# -bcstu -w: --width= --spaces --bytes --uniform-spacing", roFiles, nil)
	add("paste", "+reads +inert -sz -d: --serial --delimiters=", roFiles, nil)
	add("join", "+reads +inert -i -1: -2: -a: -e: -j: -o: -t: -v: --header --check-order --nocheck-order --ignore-case", roFiles, nil)
	add("rev", "+reads +inert", roFiles, nil)
	add("comm", "+reads +inert -123iz --check-order --nocheck-order --output-delimiter= --total", roFiles, nil)
	add("cmp", "+reads +inert -bls -i: -n: --print-bytes --verbose --quiet --silent --ignore-initial= --bytes=", roFiles, nil)
	add("diff", "+reads +inert -# -abBcdeEinNpqrstTuwyZ -C: -F: -I: -L: -U: -W: -x: --brief --unified=? --context=? --side-by-side --suppress-common-lines --recursive "+
		"--ignore-case --ignore-all-space --ignore-space-change --ignore-blank-lines --ignore-trailing-space --ignore-matching-lines= --new-file --text --width= --left-column "+
		"--exclude= --label= --color=? --strip-trailing-cr --report-identical-files --show-c-function --minimal --no-dereference", roFiles, roDiff)
	add("base64 base32", "+inert -di -w: --decode --ignore-garbage --wrap=", roFiles, nil)
	add("md5sum sha1sum sha224sum sha256sum sha384sum sha512sum b2sum cksum sum", "+reads +inert -bctwz -a: -l: --binary --check --text --tag --zero --quiet --status --strict --warn --ignore-missing --algorithm= --length=", roFiles, nil)
	add("hexdump hd", "+reads +inert -bcCdovx -e: -n: -s: --canonical --length= --skip= --no-squeezing --format=", roFiles, nil)
	add("od", "+reads +inert -abcdfiloswxv -A: -j: -N: -t: -S: --address-radix= --skip-bytes= --read-bytes= --format= --output-duplicates --width=?", roFiles, nil)
	add("strings", "+reads +inert -af -# -n: -t: -e: --all --print-file-name --bytes= --radix= --encoding=", roFiles, roNoOptionFile)
	add("nm", "+reads -aACDglnoprStu --demangle=? --dynamic --defined-only --undefined-only --extern-only --size-sort --numeric-sort --print-size", roFiles, roNoOptionFile)
	add("objdump", "+reads -aCdDfghprRsStTwxzl -j: -M: --all-headers --archive-headers --file-headers --section-headers --private-headers --disassemble=? --demangle=? --syms --dynamic-syms --dynamic-reloc --full-contents --section=", roFiles, roNoOptionFile)
	add("readelf", "+reads -adeghIlnrsStuVW -p: -x: --all --file-header --program-headers --section-headers --segments --sections --headers --syms --symbols --dyn-syms --notes --relocs --dynamic --version-info --arch-specific --wide --string-dump= --hex-dump=", roFiles, roNoOptionFile)
	add("uniq", "-cdDuiz -f: -s: -w: --count --repeated --unique --ignore-case --all-repeated=? --group=? --skip-fields= --skip-chars= --check-chars= --zero-terminated", roFiles, roOneInput("uniq with two files writes the second"))
	add("sort", "-bcCdfgimMnhrRsuVz -k: -t: -S: --key= --field-separator= --numeric-sort --general-numeric-sort --human-numeric-sort --version-sort --month-sort --random-sort "+
		"--reverse --unique --stable --ignore-case --ignore-leading-blanks --ignore-nonprinting --dictionary-order --zero-terminated --check=? --sort= --parallel= --buffer-size= --merge", roFiles, nil)
	// xxd does not bundle options: -ps is -p, -as is -a
	add("xxd", "@a @b @e @E @i @p @ps @u @c= @g= @l= @s= @o= @n=", roFiles, roOneInput("xxd with two files writes the second"))
	add("sed", "-nErsuz -e: --quiet --silent --regexp-extended --separate --unbuffered --null-data --expression= --line-length= --posix --sandbox", roChecked, roSed)
	// the awk of macOS and FreeBSD skips a long option it does not know and takes the next word for
	// the program, so --assign x=1 is not accepted: -v and -F exist everywhere
	add("awk gawk mawk nawk", "+first -F: -v: --version --posix --traditional --re-interval --sandbox", roChecked, roAwk)
	add("jq", "+reads +inert -acCejMnrRsS --compact-output --raw-output --raw-output0 --join-output --ascii-output --null-input --raw-input --slurp --sort-keys --exit-status --tab --color-output --monochrome-output --stream --seq --unbuffered --indent= --arg== --argjson== --args --jsonargs", roChecked, roJQ)
	add("yq", "-aceCMnNprRPSyY -o: -I: --prettyPrint --no-colors --colors --exit-status --no-doc --null-input --output-format= --input-format= --indent= --raw-output --unwrapScalar=? --yaml-output --compact-output", roChecked, roYQ)
	grep := ro("+reads +inert -# -abchHiIlLnoqsTuUvwxyzZEFGPrR -A: -B: -C: -m: -e: -f< -d: -D: --after-context= --before-context= --context=? --max-count= --regexp= --file=< --directories= --devices= "+
		"--ignore-case --no-ignore-case --invert-match --count --line-number --files-with-matches --files-without-match --with-filename --no-filename --only-matching --quiet --silent --no-messages "+
		"--word-regexp --line-regexp --text --binary-files= --extended-regexp --fixed-strings --basic-regexp --perl-regexp --recursive --dereference-recursive --include= --exclude= --exclude-dir= "+
		"--color=? --colour=? --null --null-data --byte-offset --line-buffered --label= --initial-tab", roChecked, roGrep)
	for _, n := range []string{"grep", "egrep", "fgrep", "zgrep", "xzgrep"} {
		t[n] = grep
	}
	// bzgrep is a script that collects its options in one variable and splits it at spaces
	add("bzgrep", "+reads -chilnosvwEF -e: -A: -B:", roChecked, func(st *roState, c *roCall) string {
		for _, v := range c.vals("-A", "-B") {
			if !isAllDigits(v) {
				return "unexpected value " + v
			}
		}
		if len(c.vals("-e")) > 1 {
			return "bzgrep takes one pattern"
		}
		return roGrep(st, c)
	})
	add("tar", "-tvjJzZaRP -f: -C: --list --verbose --file= --directory= --gzip --gunzip --ungzip --bzip2 --xz --lzma --zstd --auto-compress --exclude= --wildcards --no-wildcards "+
		"--full-time --numeric-owner --utc --absolute-names --block-number --force-local --ignore-zeros --occurrence=? --strip-components=", roWords, roTar)
	add("unzip", "-lvZtpqcCa1 -x", roNames, roUnzip)
	add("zipinfo", "+reads -12hlmsTtvzC -x", roNames, nil)

	// ─── files: names and metadata ───
	add("ls", "+reads +inert -1aAbBcCdDfFgGhHikLlmNnoOpqQrRsStuUvWxXyZ@% --all --almost-all --author --block-size= --color=? --colour=? --context --classify=? --dereference --dereference-command-line "+
		"--directory --escape --file-type --format= --full-time --group-directories-first --hide= --hide-control-chars --show-control-chars --human-readable --si --hyperlink=? --ignore= --ignore-backups "+
		"--indicator-style= --inode --kibibytes --literal --no-group --numeric-uid-gid --quote-name --quoting-style= --recursive --reverse --size --sort= --tabsize= --time= --time-style= --width= --zero -w: -T: -I:", roNames, nil)
	add("stat", "+reads +inert -c: -f -L -t -x -r -s -n -F -l --format= --printf= --file-system --terse --dereference --cached=", roNames, nil)
	add("file", "-bhikLNnprszZ0 -F: -e: --brief --mime --mime-type --mime-encoding --extension --dereference --no-dereference --keep-going --raw --separator= --special-files --uncompress --no-pad --print0 --exclude=", roNames, nil)
	add("du", "+reads +inert -0aAbcDghHklLmPsSx -B: -d: -t: -I: --all --apparent-size --block-size= --bytes --total --dereference --dereference-args --no-dereference --count-links --separate-dirs --summarize "+
		"--one-file-system --max-depth= --human-readable --si --inodes --threshold= --time=? --time-style= --exclude= --null", roNames, nil)
	add("df", "+reads +inert -ahHiIgklmnPTY -t: -x: -B: --all --block-size= --human-readable --si --inodes --local --no-sync --output=? --portability --print-type --type= --exclude-type= --total", roNames, nil)
	add("tree", "-aAdDfFghiJlnNpqQrsStuUvxXC -I: -L: -P: --dirsfirst --filesfirst --du --si --inodes --device --noreport --prune --filelimit= --charset= --matchdirs --ignore-case --sort=? --timefmt= --gitignore", roNames, nil)
	add("find", "@L @H @P @E @X @maxdepth= @mindepth= @xdev @mount @depth @d @daystart @follow @noleaf @warn @nowarn @ignore_readdir_race @regextype= "+
		"@name= @iname= @path= @ipath= @wholename= @iwholename= @lname= @ilname= @regex= @iregex= @type= @xtype= @size= @empty @perm= @user= @group= @uid= @gid= @nouser @nogroup @links= @inum= @samefile= "+
		"@fstype= @context= @readable @writable @executable @used= @mtime= @atime= @ctime= @mmin= @amin= @cmin= @newer= @anewer= @cnewer= @true @false "+
		"@print @print0 @printf= @ls @prune @quit @a @and @o @or @not"+roNewerXY(), roNames, nil)
	t["find"].tests = true
	t["find"].harm = strings.Fields("-delete -exec -execdir -ok -okdir -fprint -fprint0 -fprintf -fls -files0-from")
	add("readlink realpath", "+reads +inert -efmnqsvzLP --canonicalize --canonicalize-existing --canonicalize-missing --no-newline --quiet --silent --verbose --zero --strip --no-symlinks --logical --physical --relative-to= --relative-base=", roNames, nil)
	add("basename", "+reads +inert -az -s: --multiple --suffix= --zero", roNames, nil)
	add("dirname", "+reads +inert -z --zero", roNames, nil)
	add("namei", "+reads +inert -lmnovxZ --long --modes --owners --vertical --nosymlinks --mountpoints", roNames, nil)
	add("getfacl", "+reads +inert -acdeEsRLPtpn --access --default --omit-header --all-effective --no-effective --skip-base --recursive --logical --physical --tabular --absolute-names --numeric", roNames, nil)
	add("lsattr", "+reads +inert -adlpRvV", roNames, nil)
	add("getcap", "+reads +inert -nrv", roNames, nil)
	add("lsinitramfs", "+reads -l", roNames, nil)
	add("which type whereis", "+reads +inert -abmpPstTf --all", roNames, nil)
	add("command", "+first -vV", roNames, roNeeds("command runs a program", "-v", "-V"))
	add("locate mlocate plocate", "+reads -0bceiAPpqSw -l: -n: -r: --basename --count --existing --ignore-case --limit= --regexp= --regex --null --wholename", roNames, nil)
	add("cd", "+reads +inert -LPe", roNames, roMax(1, "cd takes one folder"))
	add("pwd", "+reads +inert -LP --logical --physical", roNone, nil)
	add("test [", "+reads +any", roNames, roTest)

	// ─── text and values ───
	add("echo true false :", "+reads +any", roNames, nil)
	add("printf", "+reads +any", roNames, func(_ *roState, c *roCall) string {
		if strings.HasPrefix(c.pos(0), "-v") {
			return "printf -v sets a variable"
		}
		return ""
	})
	add("expr", "+reads +any", roWords, nil)
	add("tr", "+reads +inert -cCdst --complement --delete --squeeze-repeats --truncate-set1", roWords, nil)
	add("seq", "+inert -# -w -f: -s: -t: --equal-width --format= --separator=", roWords, nil)
	add("numfmt", "+inert -d: -z --from= --to= --field= --delimiter= --format= --suffix= --padding= --round= --header=? --grouping --invalid= --from-unit= --to-unit=", roWords, nil)
	add("cal ncal", "-13bhjmMswy -A: -B: -d: -n: --three --year --monday --sunday", roWords, nil)
	add("sleep", "", roWords, func(_ *roState, c *roCall) string {
		n, err := strconv.ParseFloat(strings.TrimRight(c.pos(0), "s"), 64)
		if err != nil || len(c.Pos) != 1 || !(n >= 0 && n <= 30) {
			return "longer than 30 seconds"
		}
		return ""
	})
	add("date", "+inert -ujR -I? -d: -r: -v: --utc --universal --date= --reference= --iso-8601=? --rfc-3339= --rfc-email --rfc-2822", roWords, func(_ *roState, c *roCall) string {
		for _, p := range c.Pos {
			if !strings.HasPrefix(p.Text, "+") {
				return p.Text + " may set the clock"
			}
		}
		return ""
	})
	add("env", "", roNone, roPrintEnv)
	add("printenv", "+inert -0 --null", roWords, roPrintEnv)
	add("locale", "+inert -ackm --all-locales --charmaps --category-name --keyword-name", roWords, nil)
	add("getconf", "+inert -a", roWords, nil)

	// ─── users and logins ───
	add("id groups whoami logname tty users", "+reads +inert -aGgnruzZs --groups --group --name --real --user --zero --context --silent --quiet", roWords, nil)
	add("w", "+reads +inert -fhiosup --no-header --short --from --ip-addr --old-style --pids", roWords, nil)
	add("who", "+reads +inert -abdHlmpqrstTuw --all --boot --count --heading --users --mesg --message --runlevel --short --time --ips --lookup", roFiles, nil)
	add("last lastb", "+reads +inert -# -adFiRwxy -n: -f< -p: -s: -t: -N: --limit= --since= --until= --present= --fulltimes --ip --dns --hostlast --nohostname --system --fullnames --file=< --time-format=", roWords, nil)
	add("lastlog", "+inert -b: -t: -u: --before= --time= --user=", roNone, nil)
	add("lslogins", "+inert -acefGgLlmnrsuzZ -o: --output= --user-accs --system-accs --supp-groups --last --failed --raw --newline --noheadings --time-format= --colon-separate", roWords, nil)
	add("getent", "+reads +inert", roWords, func(st *roState, c *roCall) string {
		if !oneOf(c.pos(0), "passwd", "group", "hosts", "ahosts", "ahostsv4", "ahostsv6", "services", "protocols", "networks", "netgroup", "initgroups", "rpc", "ethers", "aliases") {
			return "getent " + c.pos(0) + " may return password hashes"
		}
		return roLookup(1, false)(st, c)
	})
	add("crontab", "-l -u:", roNone, roNeeds("only crontab -l is read-only", "-l"))
	add("atq", "-q: -V", roNone, nil)

	// ─── system ───
	add("uptime", "+reads +inert -psr --pretty --since --raw", roNone, nil)
	add("free", "+reads +inert -bghklmtvw --bytes --kibi --mebi --gibi --tebi --kilo --mega --giga --human --lohi --total --wide --si --committed", roNone, nil)
	add("uname", "+reads +inert -aimnoprsv --all --kernel-name --nodename --kernel-release --kernel-version --machine --operating-system --processor --hardware-platform", roNone, nil)
	add("arch", "+inert", roNone, nil)
	add("nproc", "+reads +inert --all --ignore=", roNone, nil)
	add("ps", "+reads +inert -# -aAcdefFHjlLmMNrSTvVwxXyZP -o: -O: -p: -q: -C: -G: -g: -k: -s: -t: -u: -U: --sort= --forest --no-headers --no-heading --headers --format= --pid= --ppid= --quick-pid= --user= --User= --group= --Group= --sid= --tty= "+
		"--cols= --columns= --width= --rows= --lines= --deselect --cumulative --context", roWords, roPs)
	add("pgrep", "+reads +inert -aflnoxciwvA -d: -g: -G: -P: -r: -s: -t: -u: -U: -O: --list-name --list-full --full --exact --newest --oldest --count --delimiter= --parent= --euid= --uid= --group= --pgroup= --session= --terminal= --inverse --ignore-case --older= --runstates= --lightweight", roWords, nil)
	add("pidof", "+inert -cmsxzq -o: -S: --single-shot --omit-pid= --check-root --with-workers --separator=", roWords, nil)
	add("top", "-bcCHiIsS1 -n: -d: -o: -p: -u: -U: -w: -E: -e: -l: --batch --iterations= --delay= --pid= --user= --width= --sort-override= --threads-show --cmdline-toggle --idle-toggle", roNone, func(_ *roState, c *roCall) string {
		if c.has("-b", "--batch") && c.has("-n", "--iterations") || c.has("-l") {
			return ""
		}
		return "top needs -b -n 1"
	})
	add("vmstat", "+inert -adDfimnstwy -p: -S: --active --stats --disk --slabs --wide --unit= --timestamp --one-header", roWords, roEnds)
	add("iostat", "+inert -cdhkmNstVxyzp -j: -g: -o: --human --compact --dec=? --pretty", roWords, roEnds)
	add("mpstat", "+inert -AnuTV -I: -N: -o: -P: --dec=?", roWords, roEnds)
	add("pidstat", "+inert -dHhIlRrstUuVvw -C: -G: -p: -T: -o: --human --dec=?", roWords, roEnds)
	add("sar", "-AbBdFhHpqrRStuUvwWyz -f? -i: -I: -j: -m: -n: -P: -s? -e? --human --pretty --dec=? --iface= --dev=", roWords, roEnds)
	add("nstat", "+inert -aszjp --zeros --ignore --noupdate --json --pretty", roWords, nil)
	add("lscpu", "+reads +inert -abcCJprsxey --all --online --offline --caches=? --extended=? --parse=? --json --output-all --hex --bytes --physical", roNone, nil)
	add("lsblk", "+reads +inert -AabdDfilJmnNOpPrstSTvzMy -e: -I: -o: -w: -x: --all --bytes --nodeps --discard --fs --topology --json --list --noheadings --output= --output-all --paths --pairs --perms --raw --scsi --nvme --virtio --inverse --tree=? --zoned --sort= --include= --exclude= --width= --merge --dedup= --ascii", roNames, nil)
	add("blkid", "-ikp -s: -L: -U: -t: -O: -S: -u: -n: -o: -c: --match-tag= --match-token= --output= --label= --uuid= --probe --info --usages= --match-types=", roNames, func(_ *roState, c *roCall) string {
		for _, v := range c.vals("-c") {
			if v != "/dev/null" {
				return "blkid -c writes a cache file"
			}
		}
		return ""
	})
	add("findmnt", "+reads +inert -aAbcCDefiJklmnPrRsuUvxy -d: -F< -M: -N: -O: -o: -S: -T: -t: --all --df --fstab --kernel --mtab --json --list --noheadings --options= --output= --output-all --pairs --raw --real --pseudo --source= --target= --mountpoint= --types= --submounts --uniq --verify --verbose --tree --evaluate --bytes --ascii --shadowed --first-only --canonicalize", roNames, nil)
	add("mount", "-lv -t: --show-labels --verbose --types=", roNone, nil)
	add("lspci", "+reads +inert -bDkmnPtv -d: -s:", roNone, nil)
	add("lsusb", "+reads +inert -tv -d: -s: --tree --verbose", roNone, nil)
	add("lsmod", "+reads", roNone, nil)
	add("lsipc", "+inert -abcegJlmnPpqrStu -i: -o: --global --creator --time --json --list --noheadings --output= --shmems --queues --semaphores --bytes", roNone, nil)
	add("lslocks", "+inert -bHiJnru -o: -p: --bytes --json --noinaccessible --noheadings --notruncate --output= --output-all --pid= --raw", roNone, nil)
	add("lsns", "+inert -JlnPruTW -o: -p: -t: --json --list --noheadings --output= --output-all --task= --raw --notruncate --nowrap --type= --tree=?", roWords, nil)
	add("lsof", "-abChlMnNoOPRtUvVwX -c: -d: -g? -i? -p: -s? -S? -T? -u: -k: -A? -F? -K? -L?", roNames, roLsofHosts)
	add("lshw", "@short @businfo @json @xml @html @sanitize @numeric @quiet @notime @class= @C= @c= @disable= @enable=", roNone, nil)
	add("hwinfo", "--short --arch --bios --block --bluetooth --cdrom --chipcard --cpu --disk --display --fingerprint --floppy --framebuffer --gfxcard --hub --ide --keyboard --listmd --memory --mmc-ctrl --monitor --mouse --netcard --network --partition --pci --pcmcia --pppoe --printer --reallyall --scsi --smp --sound --storage --storage-ctrl --sys --tape --usb --usb-ctrl --vbe --wlan --all", roNone, nil)
	add("dmidecode", "+inert -qu -s: -t: -H: --quiet --string= --type= --handle= --dump --no-sysfs --version", roWords, nil)
	add("sestatus", "+inert -bv", roNone, nil)
	add("getenforce", "", roNone, nil)
	add("aa-status apparmor_status", "+inert --enabled --profiled --enforced --complaining --json --pretty-json --verbose --help", roNone, nil)
	add("dmesg", "+inert -HJLPSTdehikprtux -s: -f: -l: --human --ctime --decode --facility= --level= --kernel --userspace --color=? --nopager --notime --reltime --raw --json --since= --until= --time-format= --show-delta --buffer-size= --force-prefix", roNone, nil)
	add("sysctl", "+inert -abdeNnxX -r: --all --values --names --binary --ignore --pattern= --deprecated", roWords, func(_ *roState, c *roCall) string {
		for _, p := range c.Pos {
			if strings.Contains(p.Text, "=") || p.globbed() { // a file here may be called key=value
				return "key=value changes a kernel setting"
			}
		}
		return ""
	})
	add("hostname dnsdomainname", "+inert -adfiIAsyvV --alias --domain --fqdn --long --ip-address --all-ip-addresses --all-fqdns --short --yp --nis --version", roNone, nil)
	add("hostnamectl", "+inert -j --static --transient --pretty --json= --no-ask-password", roWords, func(_ *roState, c *roCall) string {
		if len(c.Pos) == 0 || len(c.Pos) == 1 && c.pos(0) == "status" {
			return ""
		}
		return "only hostnamectl status is read-only"
	})
	noPager := "-alq -t: -p: -n: -o: --all --full --no-pager --no-legend --legend= --property= --value --json= --output= --lines= --quiet --type= "
	add("timedatectl", noPager, roWords, roFirstOf(true, "status show timesync-status show-timesync list-timezones"))
	add("localectl", noPager, roWords, roFirstOf(true, "status list-locales list-keymaps list-x11-keymap-models list-x11-keymap-layouts"))
	add("loginctl", noPager, roWords, roFirstOf(true, "list-sessions list-users list-seats show-session show-user show-seat session-status user-status seat-status"))
	add("networkctl", noPager+" -s --stats", roWords, roFirstOf(true, "list status lldp label"))
	add("resolvectl", noPager+" -46 -c: -i: --interface= --class= --cname= --search= --protocol= --cache=", roWords, roLookup(1, false, roFirstOf(true, "status query statistics show-cache show-server-state")))
	add("systemctl", noPager+" -r -P: --failed --user --system --global --plain --reverse --after --before --with-dependencies --recursive --show-types --show-transaction --state= --timestamp= --no-ask-password --no-warn", roWords,
		roUnitEnv(roFirstOf(true, "status show cat list-units list-unit-files list-timers list-sockets list-dependencies list-jobs list-machines list-automounts list-paths is-active is-enabled is-failed is-system-running get-default show-environment help")))
	add("systemd-analyze", "--no-pager --user --system --global --order --require --fuzz= --iterations= --base-time= --json= --man=? --threshold= --offline=? --quiet -q", roWords,
		roFirstOf(true, "time blame critical-chain security calendar timespan timestamp verify unit-paths"))
	add("journalctl", "-aelmqrxkN -n~ -b~ -c: -D: -F: -g: -o: -p: -S: -t: -T: -u: -U: --unit= --user-unit= --user --system --lines=? --boot=? --list-boots --since= --until= --priority= --facility= --identifier= --exclude-identifier= "+
		"--grep= --case-sensitive=? --output= --output-fields= --no-pager --no-hostname --no-full --full --all --quiet --reverse --catalog --dmesg --utc --merge --pager-end --no-tail --fields --field= --cursor= --after-cursor= --show-cursor "+
		"--disk-usage --header --verify --directory= --file= --invocation= --list-invocations --truncate-newline --synchronize-on-exit=?", roWords, nil)
	add("service", "--status-all", roWords, func(_ *roState, c *roCall) string {
		// a slash leaves /etc/init.d: service ../../tmp/x status runs /tmp/x
		if c.has("--status-all") && len(c.Pos) == 0 || len(c.Pos) == 2 && c.pos(1) == "status" && reUnit.MatchString(c.pos(0)) {
			return ""
		}
		return "only service <name> status is read-only"
	})
	add("rc-status", "-alsuC --all --list --servicelist --unused --nocolor", roWords, nil)

	// ─── network ───
	add("ip", "+first @4 @6 @0 @s @stats @statistics @d @details @o @oneline @br @brief @j @json @p @pretty @c @color=? @r @resolve @N @Numeric @h @human @human-readable @iec @t @timestamp @ts @a @all @n= @netns= @f= @family= @V", roWords, roIP)
	add("ss", "+inert -046aeHilmMnoOpqrsSTtuUwxZzb -A: -f: --all --listening --processes --numeric --resolve --extended --memory --info --options --summary --tcp --udp --raw --unix --packet --sctp --mptcp --vsock --dccp --ipv4 --ipv6 "+
		"--no-header --oneline --context --contexts --family= --query= --socket= --bpf --tipc --tcpinfo --no-queues", roWords, roSocketHosts)
	add("netstat", "+inert -46aAeFgilmnoprstuvwWxMNZL -f: -I: --all --listening --numeric --numeric-hosts --numeric-ports --programs --route --routes --interfaces --statistics --groups --extend --tcp --udp --udplite --raw --unix --wide --timers --inet --inet6 --symbolic --verbose", roWords, roEnds)
	add("ifconfig", "-as", roWords, roOneInput("ifconfig with an address changes the interface"))
	add("arp", "-aenv --numeric --verbose", roWords, roLookup(0, false, roOneInput("arp with an address may change the table")))
	add("route", "-46enCFv --numeric --extend", roNone, nil)
	add("ping ping6", "+inert -46ADnOqv -c: -i: -I: -M: -Q: -s: -t: -w: -W: --count= --interval=", roWords, roLookup(0, false, roNeeds("ping without -c never ends", "-c", "-w", "--count")))
	add("traceroute traceroute6", "+inert -46AdeFInTU -f: -i: -m: -N: -p: -q: -w: --max-hops= --wait= --queries= --port= --icmp --tcp --udp --mtu", roWords, roLookup(0, false))
	add("tracepath tracepath6", "+inert -46bn -l: -m: -p:", roWords, roLookup(0, false))
	add("dig", "-46mu -b: -c: -p: -q: -t: -x:", roWords, roDig)
	add("host", "-46aCdrsTUv -c: -N: -p: -R: -t: -W:", roWords, roLookup(0, true, roNeedsName))
	add("nslookup", "@type=? @query=? @querytype=? @q=? @class=? @timeout=? @retry=? @port=? @debug @nodebug", roWords, roLookup(0, true, roNeedsName))
	ipt := func(_ *roState, c *roCall) string {
		if c.has("-L", "-S", "--list", "--list-rules") {
			return ""
		}
		return "only -L and -S are read-only"
	}
	add("iptables ip6tables iptables-legacy iptables-nft ip6tables-legacy ip6tables-nft", "-LSnvx -t: -w? --list --list-rules --numeric --verbose --exact --line-numbers --table= --wait=?", roWords, ipt)
	add("iptables-save ip6tables-save", "-c -t: --counters --table=", roNone, nil)
	add("nft", "-aejnNpSsTty --handle --echo --json --numeric --stateless --terse --guid --service --numeric-protocol --numeric-priority --numeric-time", roWords, func(_ *roState, c *roCall) string {
		for _, p := range c.Pos {
			// nft joins its words: list ruleset ';' flush ruleset are two commands
			if !reNftWord.MatchString(p.Text) {
				return "unexpected " + p.Text
			}
		}
		return roFirstOf(false, "list")(nil, c)
	})
	add("ufw", "", roWords, func(_ *roState, c *roCall) string {
		if oneOf(c.pos(0), "status", "show", "version") || c.pos(0) == "app" && oneOf(c.pos(1), "list", "info") {
			return ""
		}
		return "only ufw status, show and app list are read-only"
	})
	add("firewall-cmd", "--state --permanent --zone= --policy= --direct --list-all --list-all-zones --list-all-policies --list-services --list-ports --list-protocols --list-source-ports --list-icmp-blocks --list-forward-ports --list-rich-rules "+
		"--list-interfaces --list-sources --list-lockdown-whitelist-commands --get-zones --get-active-zones --get-default-zone --get-services --get-icmptypes --get-policies --get-active-policies --get-ipsets --get-helpers --get-log-denied "+
		"--get-zone-of-interface= --get-zone-of-source= --get-target --get-description --get-short --get-all-rules --get-all-chains --get-all-passthroughs --info-zone= --info-service= --info-icmptype= --info-policy= --info-ipset= --info-helper= "+
		"--query-service= --query-port= --query-protocol= --query-source= --query-interface= --query-rich-rule= --query-masquerade --query-forward --query-forward-port= --query-icmp-block= --query-panic --query-lockdown", roNone, func(_ *roState, c *roCall) string {
		if len(c.Vals) == 0 {
			return "an option is required"
		}
		return ""
	})
	add("curl wget", "+any", roWords, func(*roState, *roCall) string {
		// Fetching a URL is network egress: the model can put file contents into the query
		// string after reading them. It needs an approval (or an automatic-mode pattern).
		return "network requests are a change, not a read"
	})
	add("openssl", "+first", roWords, roSubs(map[string]*roSpec{
		"version": ro("@a @b @d @e @f @m @o @p @r @v", roNone, nil),
		"ciphers": ro("@v @V @s @tls1_2 @tls1_3 @stdname @psk", roWords, nil),
		"list":    ro("@commands @digest-commands @cipher-commands @cipher-algorithms @digest-algorithms @public-key-algorithms @disabled @1", roNone, nil),
		"x509": ro("@in=< @inform= @noout @text @dates @startdate @enddate @subject @issuer @serial @fingerprint @md5 @sha1 @sha256 @sha384 @sha512 @checkend= @checkhost= @checkip= @checkemail= @ext= @purpose @modulus @pubkey "+
			"@email @ocsp_uri @hash @subject_hash @issuer_hash @alias @nameopt= @certopt=", roNone, nil),
		"req": ro("@in=< @inform= @noout @text @subject @modulus @pubkey @verify @nameopt= @reqopt=", roNone, roNeeds("only openssl req -noout is read-only", "-noout")),
		"crl": ro("@in=< @inform= @noout @text @issuer @lastupdate @nextupdate @hash @fingerprint @crlnumber @nameopt= @CAfile=<", roNone, nil),
		"verify": ro("@CAfile=< @CApath= @untrusted=< @trusted=< @CRLfile=< @purpose= @verbose @show_chain @partial_chain @verify_hostname= @verify_ip= @attime= @no_check_time @crl_check @crl_check_all @x509_strict",
			roFiles, nil),
		"s_client": ro("@connect= @host= @port= @servername= @noservername @showcerts @starttls= @xmpphost= @name= @tls1 @tls1_1 @tls1_2 @tls1_3 @no_tls1 @no_tls1_1 @no_tls1_2 @no_tls1_3 @no_ssl3 @brief @quiet @alpn= @status "+
			"@cipher= @ciphersuites= @curves= @groups= @sigalgs= @CAfile=< @CApath= @verify= @verify_return_error @verify_quiet @verify_hostname= @tlsextdebug @prexit @nocommands @4 @6", roWords, func(st *roState, c *roCall) string {
			if st.quietInput() {
				return roTLSNames(c)
			}
			return "s_client sends its input to the server: use </dev/null or echo |"
		}),
	}))

	// ─── packages ───
	add("dpkg", "-lLsSpCVIc --list --listfiles --status --search --print-avail --audit --verify --get-selections --print-architecture --print-foreign-architectures --compare-versions --info --contents --no-pager --version", roWords, func(_ *roState, c *roCall) string {
		if len(c.Vals) == 0 || len(c.Vals) == 1 && c.has("--no-pager") {
			return "dpkg needs an action"
		}
		return ""
	})
	add("dpkg-query", "-lLsSpWc -f: --list --listfiles --status --search --print-avail --show --showformat= --control-list --control-show --no-pager", roWords, nil)
	add("rpm", "-qaicdflpRsvVgL --query --verify --all --info --list --file --package --group --qf= --queryformat= --last --changelog --scripts --triggers --filetriggers --provides --requires --conflicts --obsoletes "+
		"--recommends --suggests --supplements --enhances --whatprovides= --whatrequires= --whatrecommends= --whatsuggests= --whatconflicts= --whatobsoletes= --configfiles --docfiles --licensefiles --artifactfiles --state --dump "+
		"--nosignature --nodigest --nofiles --nodeps --noscripts --filesbypkg --fileclass --filecolor --filerequire --fileprovide --querytags --verbose --version", roWords, roRPM)
	aptOpts := "-aqnv -t: --installed --upgradable --upgradeable --all-versions --names-only --full --manual-installed --target-release= --recurse --no-recommends --no-suggests --no-depends --important --quiet=? --verbose"
	add("apt", aptOpts, roWords, roFirstOf(false, "list show policy search depends rdepends showsrc changelog"))
	add("apt-cache", aptOpts+" -i", roWords, roFirstOf(false, "policy show showpkg showsrc search depends rdepends madison stats pkgnames unmet"))
	add("apt-mark", "", roWords, roFirstOf(false, "showmanual showauto showhold"))
	dnf := ro("-qvCl --quiet --verbose --cacheonly --all --enabled --disabled --installed --available --updates --upgrades --extras --obsoletes --recent --autoremove --userinstalled --showduplicates --duplicates --security --bugfix "+
		"--enablerepo= --disablerepo= --repo= --repoid= --enableplugin= --disableplugin= --noplugins --qf= --queryformat= --latest-limit= --list --info --requires --provides --recommends --suggests --conflicts --deplist --resolve --recursive --arch= --file= "+
		"--whatprovides= --whatrequires= --whatdepends= --whatrecommends= --changelogs --nevra --nvr --name --releasever= --color= --advisory= --cve= --with-cve --exclude= -x: --best --refresh --assumeno", roWords, func(_ *roState, c *roCall) string {
		for i := range c.Pos {
			if strings.Contains(c.pos(i), "://") { // dnf repoquery http://host/x.rpm
				return "it downloads " + c.pos(i)
			}
		}
		sub := map[string]string{"history": "list info summary package-list packages-list userinstalled", "module": "list info provides repoquery", "group": "list info summary", "groups": "list info summary"}
		if ok, known := sub[c.pos(0)]; known {
			if len(c.Pos) == 1 && c.pos(0) == "history" || oneOf(c.pos(1), strings.Fields(ok)...) {
				return ""
			}
			return c.pos(0) + " " + c.pos(1) + " may change packages"
		}
		return roFirstOf(false, "list info search repolist repoinfo provides whatprovides deplist repoquery check-update updateinfo grouplist groupinfo")(nil, c)
	})
	t["dnf"], t["yum"], t["dnf5"], t["microdnf"] = dnf, dnf, dnf, dnf
	add("apk", "-aevdILWPrRqwtSsouOl --installed --available --orphaned --upgradable --upgradeable --all --description --contents --depends --rdepends --size --webpage --license --who-owns --origin --quiet --verbose --exact --limit= --no-network", roWords,
		roFirstOf(false, "info list search policy version stats dot"))
	add("pacman", "-QSiklmnoqtudecsgp --query --info --list --search --owns --explicit --deps --unrequired --upgrades --foreign --native --check --changelog --groups --quiet --color=", roWords, func(_ *roState, c *roCall) string {
		if c.has("-S") {
			for o := range c.Vals {
				if !oneOf(o, "-S", "-s", "-i", "-l", "-g", "-q", "--color") {
					return "pacman -S with " + o + " may change packages"
				}
			}
			if c.has("-s", "-i", "-l", "-g") {
				return ""
			}
		} else if c.has("-Q", "--query") {
			return ""
		}
		return "only pacman -Q, -Ss, -Si, -Sl and -Sg are read-only"
	})
	add("zypper", "-qnxsiuUdEPpRN -t: -r: --quiet --non-interactive --no-refresh --xmlout --no-color --installed-only --uninstalled-only --not-installed-only --details --type= --repo= --match-exact --match-substrings --search-descriptions --provides --requires --all --uri --priority --refresh --verbose --cve= --bugzilla= --category= --severity=",
		roWords, func(st *roState, c *roCall) string {
			if why := roGlobalOptions(c, "-q -n -x --quiet --non-interactive --no-refresh --xmlout --no-color --verbose", ""); why != "" {
				return why
			}
			return roFirstOf(false, "search se info if lr repos list-updates lu patches pch packages pa products pd patterns pt list-patches lp")(st, c)
		})
	add("snap", "--all --abs-time --color= --unicode= --last= --verbose --narrow --global", roWords, roFirstOf(false, "list info services version changes connections find"))
	add("flatpak", "-dau --all --app --runtime --user --system --columns= --show-details --show-ref --show-commit --show-origin --show-size --show-metadata --show-runtime --cached --updates --arch=", roWords, func(st *roState, c *roCall) string {
		// for flatpak the first word without a dash is the command, also after --arch
		if why := roGlobalOptions(c, "", ""); why != "" {
			return why
		}
		return roFirstOf(false, "list info remotes history remote-ls search")(st, c)
	})

	// ─── disks ───
	lvm := "+inert -aAcCmvs -o: -O: -S: --all --options= --sort= --select= --units= --noheadings --nosuffix --separator= --segments --columns --colon --maps --readonly --reportformat= --unbuffered --unquoted --aligned --rows --nameprefixes --short --partial --foreign --verbose --history --logonly --headings="
	add("lvs vgs pvs lvdisplay vgdisplay pvdisplay", lvm, roNames, nil)
	add("mdadm", "-DEQsbvY --detail --examine --query --detail-platform --scan --brief --verbose --export --test", roNames, roNeeds("only mdadm --detail, --examine and --query are read-only", "-D", "-E", "-Q", "--detail", "--examine", "--query", "--detail-platform"))
	add("smartctl", "-aAciHjxV -d: -f: -g: -l: -n: -q: -T: --all --xall --info --health --capabilities --attributes --identify=? --get= --log= --device= --format= --nocheck= --json=? --scan --scan-open --quietmode= --tolerance=", roNames, func(_ *roState, c *roCall) string {
		for _, l := range c.vals("-l", "--log") {
			// scterc,70,70 and scttempint,5 set a value; sataphy,reset clears counters
			name, more, _ := strings.Cut(l, ",")
			if more != "" && !oneOf(name, "error", "selftest", "xerror", "xselftest", "directory", "gplog", "smartlog", "nvmelog", "ssd", "devstat", "farm") || strings.Contains(l, "reset") {
				return "-l " + l + " may change the drive"
			}
		}
		return ""
	})
	add("nvme", "-Havx -n: -o: -e: -s: --human-readable --output-format= --namespace-id= --verbose --vendor-specific --log-entries= --all", roNames, roFirstOf(false, "list smart-log id-ctrl id-ns error-log list-subsys list-ns fw-log"))
	add("zpool", "-DegHiLlnPpstvxyw -o: -T: --json", roWords, func(st *roState, c *roCall) string {
		if why := roEnds(st, c); why != "" {
			return why
		}
		return roFirstOf(false, "status list iostat get history")(st, c)
	})
	add("zfs", "-Hprj -o: -s: -S: -t: -d: --json", roWords, roFirstOf(false, "list get"))
	partition := func(_ *roState, c *roCall) string {
		if c.has("-l", "-x", "-d", "-J", "-F", "-s", "-V", "-p", "-i", "--list", "--list-details", "--list-free", "--dump", "--json", "--show-size", "--verify", "--print", "--info") {
			return ""
		}
		return "only listing partitions is read-only"
	}
	add("fdisk", "-lsxu -b: -o: -L? --list --list-details --output= --units=? --bytes --getsz --color=?", roNames, partition)
	add("sfdisk", "-dFJlVq -o: --dump --json --list --list-free --verify --output= --quiet --bytes", roNames, partition)
	add("gdisk", "-l --list", roNames, partition)
	add("sgdisk", "-pv -i: --print --verify --info=", roNames, partition)
	add("parted", "-lsm --list --script --machine", roWords, func(_ *roState, c *roCall) string {
		if c.has("-l", "--list") && len(c.Pos) == 0 || partedOnlyPrints(c.Pos) {
			return ""
		}
		return "only parted -l and parted <device> print are read-only"
	})

	// ─── containers and clusters ───
	docker := roDocker()
	t["docker"], t["podman"], t["nerdctl"] = docker, docker, docker
	add("kubectl", "-Ap -c: -l: -L: -n: -o: --all-namespaces --previous --container= --selector= --field-selector= --label-columns= --namespace= --output= --context= --cluster= --user= --show-labels --no-headers=? --show-kind --sort-by= "+
		"--tail= --since= --since-time= --timestamps=? --all-containers=? --prefix=? --limit-bytes= --max-log-requests= --chunk-size= --ignore-not-found=? --request-timeout= --containers --for= --types= --recursive=? --api-version= --api-group= --namespaced=? "+
		"--verbs= --cached=? --show-managed-fields=? --show-events=? --subresource= --server-print=? --template= --allow-missing-template-keys=? --client=? --short=? --list --minify", roWords, roKubectl)
	t["git"] = roGit()
	roCommands = t
}

var (
	reNftWord     = regexp.MustCompile(`^[A-Za-z0-9_.@-]+$`)
	reAwkIndirect = regexp.MustCompile(`@\s*([A-Za-z_][A-Za-z0-9_:]*\s*\(|include\b|load\b|namespace\b)`)
	// the whole object, its configuration or the variables: {{json .}}, {{.Config}}, .Config.Env
	reShowsEnv = regexp.MustCompile(`(?i)env|\.Config\b[^.]|[\s{(]\.[\s})]`)
	// jsonpath {..env[*].*} and {{range $k, $v := .}} print values without names
	reAllFields = regexp.MustCompile(`(?i)\benv\b|\.\*|:=|\[\*\]\[\*\]`)
	reJQItem    = regexp.MustCompile(`^\.\[-?\d*\]$`)
	reJQAway    = regexp.MustCompile(`^\.\[-?\d*\](?:\.|\["|\.\[")([A-Za-z]\w*)(?:"\])?((?:\[-?\d*\]|\.[A-Za-z]\w*(?:\[-?\d*\])*)*)$`)
	reJQPath    = regexp.MustCompile(`^(\.\[\d*\]|\.)?(\.?[A-Za-z]\w*(\[\d*\])?)?(\.[A-Za-z]\w*(\[\d*\])?)*$`)
	reCutsText  = regexp.MustCompile(`\b(slice|split|truncate|printf|js|html|urlquery)\b`)
	reJQModule  = regexp.MustCompile(`\b(import|include)\b`)
	// the variables, not a key called env: .spec.containers[].env
	reJQEnv  = regexp.MustCompile(`\$\s*ENV\b|(^|[^.\w"$])env\b`)
	reYQFile = regexp.MustCompile(`^(\.{0,2}/|~/)?[\w-][\w.-]*(/[\w.-]+)*\.(ya?ml|json|toml|xml|properties)$`)
	reYQEnv  = regexp.MustCompile(`\b(str)?env\s*\(|\benvsubst\b`)
	reYQEval = regexp.MustCompile(`\b(eval|system)\s*\(`)
)

func roNewerXY() string {
	var b strings.Builder
	for _, x := range "aBcm" {
		for _, y := range "aBcmt" {
			b.WriteString(" @newer" + string(x) + string(y) + "=")
		}
	}
	return b.String()
}

// roNoOptionFile refuses @file: binutils read more options from it.
func roNoOptionFile(_ *roState, c *roCall) string {
	for _, p := range c.Pos {
		if strings.HasPrefix(p.Text, "@") {
			return p.Text + " is a list of options"
		}
	}
	return ""
}

// roLsof: options with a plus are words of their own; +r repeats for ever.
// An option without the value it expects reads the rest of the word as more options (-Sr1 is
// -S -r1), so values must look like values.
func roLsof(_ *roState, c *roCall) string {
	for o, vals := range c.Vals {
		for _, v := range vals {
			if re := roLsofValues[o]; strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+") || re != nil && !re.MatchString(v) {
				return "unexpected value " + v + " of " + o
			}
		}
	}
	for _, p := range c.Pos {
		if strings.HasPrefix(p.Text, "+") && !oneOf(p.Text[:min(2, len(p.Text))], "+D", "+d", "+L", "+c", "+f", "+w", "+E") {
			return "the option " + p.Text + " is not on the list of reading options"
		}
	}
	return ""
}

var roLsofValues = map[string]*regexp.Regexp{
	"-S": regexp.MustCompile(`^[0-9]*$`), "-L": regexp.MustCompile(`^[0-9]*$`), "-g": regexp.MustCompile(`^[0-9,^]*$`), "-K": regexp.MustCompile(`^i?$`),
	"-T": regexp.MustCompile(`^[fqsw]*$`), "-A": regexp.MustCompile(`^$`), "-F": regexp.MustCompile(`^[A-Za-z0]*$`), "-s": regexp.MustCompile(`^([0-9]+|[A-Za-z]+:[A-Za-z0-9^,_-]+)?$`),
}

func roNeedsName(_ *roState, c *roCall) string {
	if c.pos(0) == "" || c.pos(0) == "-" {
		return "without a name it reads names from its input"
	}
	return ""
}

// roDiff: diff compares all files of two folders, and a file with the one of the same name in
// a folder (diff ~/.docker config.json). WRM cannot see what is a folder; one name that is
// surely a file is enough to know that no whole folder is read.
func roDiff(st *roState, c *roCall) string {
	whole := c.has("-r", "--recursive")
	if !whole {
		whole = true
		for _, p := range c.Pos {
			whole = whole && !roSurelyFile(p.Text)
		}
	}
	for i, p := range c.Pos {
		if whole {
			if why := st.deniedTree(p.Text, nil, nil, nil, "WRM cannot tell files from folders: write at least one name with its type, such as a.conf"); why != "" {
				return why
			}
		}
		for j, q := range c.Pos {
			f := strings.TrimSuffix(p.Text, "/") + "/" + path.Base(q.Text)
			if why := st.denied(f); i != j && why != "" {
				return f + ": " + why
			}
		}
	}
	return ""
}

func roSurelyFile(name string) bool {
	return name == "-" || roPlainName(name) || oneOf(path.Ext(name), ".yml", ".yaml", ".json", ".pem", ".crt", ".gz", ".zip", ".patch", ".diff") ||
		oneOf(path.Base(name), "Dockerfile", "Makefile", "README", "LICENSE", "Jenkinsfile", "Vagrantfile", "crontab")
}

func roGrep(st *roState, c *roCall) string {
	files := c.Pos
	if !c.has("-e", "-f", "--regexp", "--file") {
		if len(files) == 0 {
			return "a pattern is required"
		}
		if files[0].globbed() { // grep .* reads .env
			return severalWords(files[0])
		}
		files = files[1:]
	}
	recursive := c.has("-r", "-R", "--recursive", "--dereference-recursive")
	for _, d := range c.vals("-d", "--directories") {
		if !oneOf(d, "read", "skip", "recurse") {
			return "-d " + d + ": write read, skip or recurse in full" // grep also takes rec
		}
		recursive = recursive || d == "recurse"
	}
	st.showsLines(!c.has("-o", "--only-matching"))
	if recursive && len(files) == 0 {
		files = []roWord{{Text: "."}}
	}
	for _, f := range files {
		if why := st.denied(f.Text); why != "" {
			return f.Text + ": " + why
		}
		if recursive {
			if why := st.deniedTree(f.Text, c.vals("--include"), c.excluded(), c.vals("--exclude-dir"), "search a subfolder of /var/log or /etc, or add --include='*.log' (or another pattern)"); why != "" {
				return why
			}
		}
	}
	return ""
}

// excluded returns the --exclude patterns that count: of an --include and an --exclude that
// both match, grep follows the later one.
func (c *roCall) excluded() []string {
	var out []string
	seen := 0
	for i, a := range c.Args {
		name, val, attached := strings.Cut(a.Text, "=")
		switch {
		case name == "--include":
			out = nil
		case name == "--exclude":
			if !attached && i+1 < len(c.Args) {
				val = c.Args[i+1].Text
			}
			out = append(out, val)
			seen++
		}
	}
	if seen != len(c.vals("--exclude")) { // -e --exclude=x is a pattern
		return nil
	}
	return out
}

func roSed(st *roState, c *roCall) string {
	scripts, files := c.vals("-e", "--expression"), c.Pos
	if len(scripts) == 0 {
		if len(files) == 0 {
			return "a script is required"
		}
		if files[0].globbed() {
			return "the shell may put the name of a file in place of the script: quote it"
		}
		scripts, files = []string{files[0].Text}, files[1:]
	}
	for _, s := range scripts {
		if !sedScriptReadOnly(s) {
			return "the script writes files, runs commands or uses a command WRM does not know"
		}
	}
	return st.deniedAny(files)
}

func roAwk(st *roState, c *roCall) string {
	if len(c.Pos) == 0 {
		return "a program is required"
	}
	// || and >= are comparisons; a single | or > runs a command or writes a file. Only print and
	// printf write, so a > before the first of them compares ($5 > 80 {print}).
	// A backslash at the end of a line joins two lines: @\ and f() on the next one is @f().
	prog := strings.NewReplacer("\\\r\n", "", "\\\n", "").Replace(c.pos(0))
	if c.Pos[0].globbed() {
		return "the shell may put the name of a file in place of the program: quote it"
	}
	if strings.Contains(prog, "ENVIRON") {
		return "ENVIRON shows a variable without its name, and it may be a secret"
	}
	prog = strings.NewReplacer("||", " ", ">=", " ").Replace(prog)
	first := strings.Index(prog, "print")
	if first < 0 {
		first = len(prog)
	}
	prog = strings.ReplaceAll(prog[:first], ">", " ") + prog[first:]
	for _, bad := range []string{"system", "getline", "|", ">", "close", "fflush", "ARGV", "ARGC", "SYMTAB", "FUNCTAB", "PROCINFO"} {
		if strings.Contains(prog, bad) {
			return "the program may write files, read others or run commands"
		}
	}
	if reAwkIndirect.MatchString(prog) {
		return "the program loads or calls code by name"
	}
	for _, p := range c.Pos[1:] {
		// gawk opens a connection for /inet/tcp/0/host/80, and the name of the host goes to its DNS server
		if strings.HasPrefix(path.Clean("/"+p.Text), "/inet") {
			return p.Text + " is a network connection for gawk"
		}
	}
	return st.deniedAny(c.Pos[1:])
}

func roJQ(st *roState, c *roCall) string {
	if len(c.Pos) == 0 {
		return ""
	}
	if reJQModule.MatchString(c.pos(0)) {
		return "the program loads another file"
	}
	if c.Pos[0].globbed() {
		return severalWords(c.Pos[0])
	}
	if reJQEnv.MatchString(c.pos(0)) {
		return "env shows a variable without its name, and it may be a secret"
	}
	return st.deniedAny(c.Pos[1:])
}

func roYQ(st *roState, c *roCall) string {
	for i, p := range c.Pos {
		if p.globbed() && i == 0 {
			return severalWords(p)
		}
		if strings.Contains(p.Text, "load") || reJQModule.MatchString(p.Text) || reYQEval.MatchString(p.Text) {
			return "the expression may load another file"
		}
		if !(i > 0 && reYQFile.MatchString(p.Text)) && reJQEnv.MatchString(p.Text) || reYQEnv.MatchString(p.Text) {
			return "env shows a variable without its name, and it may be a secret"
		}
	}
	return st.deniedAny(c.Pos)
}

// deniedAny checks operands as files.
func (st *roState) deniedAny(files []roWord) string {
	for _, f := range files {
		if why := st.denied(f.Text); why != "" {
			return f.Text + ": " + why
		}
	}
	return ""
}

func roTar(_ *roState, c *roCall) string {
	files := c.vals("-f", "--file")
	list := c.has("-t", "--list")
	if len(c.Args) > 0 && !strings.HasPrefix(c.Args[0].Text, "-") {
		// The old style without a dash: tar tzf backup.tgz. The first word is always letters for
		// tar, also when -t follows: tar If "sh -c x" a.tar -t runs sh.
		mode := c.Args[0].Text
		if strings.Trim(mode, "tvzjJZapPRf") != "" || strings.Count(mode, "f") > 1 {
			return "only tar -t (list) is read-only"
		}
		list = strings.Contains(mode, "t")
		if strings.Contains(mode, "f") {
			if len(c.Args) < 2 || strings.HasPrefix(c.Args[1].Text, "-") {
				return "write the archive right after " + mode
			}
			if c.Args[1].globbed() { // a file here may be called host:x.tar
				return "the wildcard may match an archive on another machine: write the name in full"
			}
			files = append(files, c.Args[1].Text)
		}
	}
	if !list {
		return "only tar -t (list) is read-only"
	}
	for _, f := range files {
		// host:archive starts rsh
		if strings.Contains(f, ":") && !c.has("--force-local") {
			return "an archive on another machine"
		}
	}
	return ""
}

// roTest refuses operands a shell evaluates again: test -v 'a[$(id)]' runs id.
func roTest(_ *roState, c *roCall) string {
	for _, p := range c.Pos {
		if strings.ContainsAny(p.Text, "$`") {
			return "the shell may evaluate " + p.Text
		}
		if len(p.Text) > 1 && p.Text[0] == '-' && !isAllDigits(p.Text[1:]) && !oneOf(p.Text, strings.Fields("-a -o -b -c -d -e -f -g -G -h -k -L -N -n -O -p -r -s -S -t -u -w -x -z -eq -ne -lt -le -gt -ge -nt -ot -ef")...) {
			return p.Text + " is not on the list of tests"
		}
	}
	return ""
}

// roPs looks at the BSD-style letters: "ps auxe" shows the environment of every process.
func roPs(_ *roState, c *roCall) string {
	const env = "the letter e shows the environment of processes (may hold secrets)"
	for _, a := range c.Args {
		// ps reads -auxe as auxe when there is no user "xe"
		if w := a.Text; len(w) > 1 && w[0] == '-' && w[1] != '-' && strings.Contains(w, "x") && strings.Contains(w, "e") {
			return env
		}
	}
	if psReadsBSD(c) {
		return env
	}
	columns := c.vals("-o", "-O", "--format")
	for i := 0; i < len(c.Pos); i++ {
		w := c.pos(i)
		if strings.Trim(w, "0123456789,") == "" {
			continue // process numbers
		}
		for j := 0; j < len(w); j++ {
			switch {
			case strings.ContainsRune("oOkptUN", rune(w[j])):
				v := w[j+1:]
				if v == "" {
					i++
					v = c.pos(i)
				}
				columns = append(columns, v)
				j = len(w)
			case w[j] == 'e':
				return env
			case !strings.ContainsRune("aAcCfghHjlLmnrsSTuvwxXZ", rune(w[j])):
				return "unexpected " + w
			}
		}
	}
	for _, v := range columns {
		if strings.Contains(strings.ToLower(v), "env") {
			return "the column " + v + " may show the environment"
		}
	}
	return ""
}

// psReadsBSD reports whether ps may read the line in the BSD way and show the environment. It does
// that when the words make no sense in the other way: with a letter only BSD has (-x, -S, -v, -X, -k),
// a tree of processes together with threads (-eHm) or two formats (-ef -o args). "ps -ax -ue" is then "ps ax ue".
func psReadsBSD(c *roCall) bool {
	// the letters of a word before one that takes the rest of it as its value
	letters := func(w string) string {
		if i := strings.IndexAny(w, "oOkptqUN"); i >= 0 {
			return w[:i]
		}
		return w
	}
	x, e, h, m := c.has("-k"), false, c.has("--forest"), false
	for i, a := range c.Args {
		if i > 0 && strings.HasPrefix(c.Args[i-1].Text, "--") && oneOf(a.Text, c.vals(c.Args[i-1].Text)...) {
			continue // --sort -rss
		}
		if w := a.Text; len(w) > 1 && w[0] == '-' && w[1] != '-' {
			x = x || strings.ContainsAny(letters(w[1:]), "xXSvr")
			e = e || strings.Contains(letters(w[1:]), "e")
			h = h || strings.Contains(letters(w[1:]), "H")
			m = m || strings.ContainsAny(letters(w[1:]), "mTL")
		}
	}
	for _, v := range c.vals("-u", "-g", "-G", "-s", "-C") {
		e = e || strings.Trim(v, "aAcCfghHjlLmnrsSTuvwxXZe") == "" && strings.Contains(v, "e")
	}
	// own columns beside a ready-made format (ps -ef -o args) are no good words either
	columns := c.has("-o", "-O", "--format", "--context") && c.has("-f", "-F", "-c", "-l", "-j", "-y", "-M", "-Z", "-P")
	return e && (x || h && m || columns)
}

// roUnzip: unzip reads its options before the archive. After it come the files to unpack, and
// after -x those to leave out: unzip a.zip -x -l unpacks everything but "-l".
func roUnzip(_ *roState, c *roCall) string {
	for _, a := range c.Args {
		w := a.Text
		if !strings.HasPrefix(w, "-") || w == "--" || strings.Contains(w, "x") {
			break
		}
		if strings.ContainsAny(w, "lvZtpc") {
			return ""
		}
	}
	return "only unzip -l, -v, -Z, -t and -p are read-only, and the option stands before the archive"
}

// roCompose: docker compose also takes a file from a Git server or a registry.
func roCompose(subs map[string]*roSpec) func(*roState, *roCall) string {
	return func(st *roState, c *roCall) string {
		for _, f := range c.vals("-f", "--file") {
			if strings.ContainsAny(f, ":@#") || strings.Contains(f, ".git") || strings.HasPrefix(f, "github.com/") {
				return f + " may be on another machine"
			}
		}
		return roSubs(subs)(st, c)
	}
}

// roIP: ip accepts every verb abbreviated ("ip l s eth0 down" is set), so only the reading
// verbs are accepted, as they are usually written.
func roIP(_ *roState, c *roCall) string {
	// ip reads options only before the object: in "ip route del default -V" the -V is one more word
	if c.has("-V") && len(c.Pos) == 0 {
		return ""
	}
	obj, verb := c.pos(0), c.pos(1)
	if !oneOf(obj, "a", "addr", "address", "l", "link", "r", "ro", "route", "rule", "ru", "n", "neigh", "neighbor", "neighbour", "maddr", "maddress", "mroute", "tunnel", "netconf", "ntable", "tcp_metrics", "token", "macsec", "vrf", "netns") {
		return "ip " + obj + " is not a read-only object"
	}
	if c.has("-a", "-all") && obj == "netns" {
		return "ip -all netns runs programs"
	}
	switch {
	case verb == "", oneOf(verb, "show", "sh", "list", "lst", "ls"):
		return ""
	case oneOf(verb, "s", "l") && oneOf(obj, "a", "addr", "address", "r", "ro", "route", "rule", "n", "neigh"):
		return "" // for ip link, "s" is set
	case verb == "get" && oneOf(obj, "r", "ro", "route", "n", "neigh", "neighbor", "neighbour"):
		return ""
	case obj == "netns" && oneOf(verb, "list-id", "identify", "pids"):
		return ""
	}
	return "ip " + obj + " " + verb + " may change the network"
}

func roRPM(st *roState, c *roCall) string {
	first := ""
	if len(c.Args) > 0 {
		first = c.Args[0].Text
	}
	query := strings.HasPrefix(first, "-q") || first == "--query"
	verify := strings.HasPrefix(first, "-V") || first == "--verify"
	if !query && !verify && first != "--version" && first != "--querytags" {
		return "only rpm -q and -V are read-only"
	}
	verify = verify || c.has("-V", "--verify")
	for _, f := range c.vals("--qf", "--queryformat") {
		if strings.Contains(strings.ToLower(f), "expand") {
			return "the format expands macros, which can run programs"
		}
	}
	if c.has("-p", "--package") {
		if verify {
			return "verifying a package file runs its scripts"
		}
		// a file that is no package is read as a list of packages, and the errors show its words
		if why := st.deniedAny(c.Pos); why != "" {
			return why
		}
		for _, p := range c.Pos {
			if strings.Contains(p.Text, "://") {
				return "it downloads " + p.Text
			}
		}
	}
	return ""
}

// partedOnlyPrints: parted runs every command on its line, so "print rm 1" deletes.
func partedOnlyPrints(pos []roWord) bool {
	if len(pos) < 2 || !strings.HasPrefix(pos[0].Text, "/dev/") {
		return false
	}
	for i := 1; i < len(pos); i++ {
		switch w := pos[i].Text; {
		case w == "unit" && i+2 < len(pos):
			i++
		case w == "print":
			return len(pos) == i+1 || len(pos) == i+2 && (oneOf(pos[i+1].Text, "all", "free", "list", "devices") || isAllDigits(pos[i+1].Text))
		default:
			return false
		}
	}
	return false
}

func roDocker() *roSpec {
	ls := ro("-aqlsHp -n: -f: --all --quiet --last= --latest --size --filter= --format= --no-trunc --digests --tree --pod --sort= --noheading --ns --no-resolve --human=?", roWords, nil)
	// networks and volumes have no variables
	plainInspect := ro("+inert -v -f: --format= --verbose --pretty", roWords, nil)
	inspect := ro("+inert -s -v -f: --format= --size --type= --verbose --pretty", roWords, func(st *roState, c *roCall) string {
		formats := strings.Join(c.vals("-f", "--format"), " ")
		if (formats == "" || reShowsEnv.MatchString(formats)) && !st.namesStay() && !st.jqPath() {
			return "the variables of a container may hold secrets, and WRM cannot recognise them without their names: pick the part with -f '{{.State.Status}}' or jq '.[0].State'"
		}
		for _, f := range c.vals("-f", "--format") {
			if reCutsText.MatchString(f) || strings.Contains(strings.ToLower(f), "env") && strings.Contains(f, "index") {
				return "the format may show the value of a variable without its name, and it may be a secret"
			}
		}
		return ""
	})
	logs := ro("-n: -t --tail= --since= --until= --timestamps --details --names --no-color --no-log-prefix --index= --raw --no-resolve --no-trunc --no-task-ids", roWords, nil)
	info := ro("-f: --format= --short", roNone, nil)
	plain := ro("--protocol= --index=", roWords, nil)
	stats := ro("-a --all --no-stream --no-trunc --format=", roWords, roNeeds("stats needs --no-stream", "--no-stream"))
	top := ro("+first", roWords, func(st *roState, c *roCall) string {
		if len(c.Pos) < 2 {
			return ""
		}
		return st.run(roCommands["ps"], c.Pos[1:]) // docker top hands the rest to ps
	})
	group := func(inspect *roSpec) func(*roState, *roCall) string {
		return roSubs(map[string]*roSpec{"ls": ls, "list": ls, "ps": ls, "history": ls, "inspect": inspect, "logs": logs, "top": top, "port": plain, "diff": plain, "stats": stats, "services": ls})
	}
	subs := map[string]*roSpec{
		"ps": ls, "images": ls, "history": ls, "inspect": inspect, "logs": logs, "version": info, "info": info, "top": top, "port": plain, "diff": plain, "stats": stats,
		"search": ro("-f: --filter= --format= --limit= --no-trunc", roWords, func(_ *roState, c *roCall) string {
			for i := range c.Pos {
				// host/text sends the text to that host
				if host, _, more := strings.Cut(c.pos(i), "/"); more && host != "docker.io" && (strings.ContainsAny(host, ".:") || host == "localhost") {
					return "it asks the registry " + host
				}
			}
			return ""
		}),
		"system": ro("+first", roWords, roSubs(map[string]*roSpec{"df": ro("-v --verbose --format=", roNone, nil), "info": info})),
		"compose": ro("+first -f< -p: --file=< --project-name= --project-directory= --profile= --ansi= --compatibility", roWords, roCompose(map[string]*roSpec{
			"ps": ro("-aq --all --quiet --services --status= --format= --filter= --orphans=? --no-trunc", roWords, nil), "logs": logs, "images": ls, "ls": ls, "version": info, "port": plain,
			"top": plain, "stats": stats,
			// the whole configuration holds the values of .env
			"config": ro("-q --quiet --services --volumes --images --profiles --networks --hash=", roWords, roNeeds("it prints the values of .env: use --services, --images, --volumes or --quiet",
				"-q", "--quiet", "--services", "--volumes", "--images", "--profiles", "--networks", "--hash")),
		})),
	}
	for _, g := range []string{"image", "container", "service", "stack", "plugin", "config", "pod"} {
		subs[g] = ro("+first", roWords, group(inspect))
	}
	for _, g := range []string{"network", "volume", "context", "node"} {
		subs[g] = ro("+first", roWords, group(plainInspect))
	}
	return ro("+first -c: -l: -n: --context= --log-level= --namespace= --version", roWords, func(st *roState, c *roCall) string {
		if c.has("--version") { // docker --version rm -f web removes the container
			if len(c.Pos) > 0 {
				return "--version does not stop the command after it"
			}
			return ""
		}
		if c.pos(0) == "secret" {
			return "secrets are not read by the assistant"
		}
		return roSubs(subs)(st, c)
	})
}

func roKubectl(_ *roState, c *roCall) string {
	sub := c.pos(0)
	if why := roGlobalOptions(c, "", "-n --namespace --context --cluster --user --request-timeout"); why != "" {
		return why
	}
	for _, o := range c.vals("-o", "--output") {
		if strings.Contains(o, "-file") {
			return "-o " + o + " reads a file"
		}
	}
	for _, o := range c.vals("-o", "--output", "--template") {
		// jsonpath={..env[*].value} prints values alone; -o json and yaml print the names too
		if strings.ContainsAny(o, "={") && (reAllFields.MatchString(o) || strings.Contains(strings.ToLower(o), "value") || reCutsText.MatchString(o) || reSecretName.MatchString(o)) {
			return "the output may show a value without its name, and it may be a secret: use -o yaml"
		}
	}
	switch sub {
	case "get", "describe", "events", "top":
		for _, p := range c.Pos[1:] {
			// secret, secrets.v1., pods,secrets, secret/db
			for _, x := range strings.FieldsFunc(strings.ToLower(p.Text), func(r rune) bool { return r == ',' || r == '/' }) {
				if name, _, _ := strings.Cut(x, "."); name == "secret" || name == "secrets" {
					return "secrets are not read by the assistant"
				}
			}
		}
		return ""
	case "logs", "version", "api-resources", "api-versions", "explain":
		return ""
	case "cluster-info":
		if len(c.Pos) == 1 {
			return ""
		}
	case "rollout":
		if c.pos(1) == "history" {
			return ""
		}
	case "auth":
		if oneOf(c.pos(1), "can-i", "whoami") {
			return ""
		}
	case "config":
		if oneOf(c.pos(1), "get-contexts", "current-context", "get-clusters") {
			return ""
		}
	case "":
		return "a subcommand is required"
	}
	return "kubectl " + strings.TrimSpace(sub+" "+c.pos(1)) + " may change the cluster"
}
