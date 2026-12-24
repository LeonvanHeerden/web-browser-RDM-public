package main

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// ── OpenSSH config ──

// sshConfig is a ~/.ssh/config as ssh reads it: for each option the first value of the Host blocks
// that match counts, in the order of the file; forwards add up. Match and Include are not read.
type sshConfig struct {
	im     *importer
	blocks []*sshHostBlock
	exact  map[string][]int // name → blocks that list it
	wild   []int            // blocks with a pattern
	steps  int              // work so far, see sshConfigMaxSteps
}

type sshHostBlock struct {
	patterns []string
	opts     [][2]string
}

// sshConfigMaxSteps limits the work of a file with many hosts and many patterns.
const sshConfigMaxSteps = 100_000_000

func sshPattern(p string) bool { return strings.ContainsAny(p, "*?!") }

// sshMatch is the pattern match of OpenSSH: * and ? only.
func sshMatch(pattern, s string) bool {
	p, i, star, back := 0, 0, -1, 0
	for i < len(s) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, back = p, i
			p++
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == s[i]):
			p++
			i++
		case star >= 0:
			back++
			p, i = star+1, back
		default:
			return false
		}
	}
	return strings.Trim(pattern[p:], "*") == ""
}

func (b *sshHostBlock) applies(name string) bool {
	yes := false
	for _, p := range b.patterns {
		if not := strings.TrimPrefix(p, "!"); not != p {
			if sshMatch(not, name) {
				return false
			}
		} else if sshMatch(p, name) {
			yes = true
		}
	}
	return yes
}

func readSSHConfig(im *importer, text string) *sshConfig {
	cfg := &sshConfig{im: im, exact: map[string][]int{}}
	var cur *sshHostBlock
	inMatch, size := false, 0
	noted := map[string]bool{}
	note := func(key, why string) {
		if !noted[key] {
			noted[key] = true
			im.note(key, why)
		}
	}
	block := func(patterns []string) {
		cur = &sshHostBlock{patterns: patterns}
		cfg.blocks = append(cfg.blocks, cur)
	}
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(withoutSSHComment(line)); line == "" {
			continue
		}
		if size++; size > 1_000_000 || im.stopped() {
			im.err = firstError(im.err, fmt.Errorf("the SSH config has too many lines"))
			return cfg
		}
		key, val := splitSSHOption(line)
		switch key = strings.ToLower(key); key {
		case "host":
			inMatch = false
			var patterns []string
			for _, p := range strings.Fields(val) {
				if p = strings.Trim(p, `"`); p != "" && len(p) <= 256 {
					patterns = append(patterns, p)
				}
			}
			size += len(patterns)
			block(patterns)
		case "match":
			inMatch, cur = true, nil
			note("Match", "Match blocks are not read — check the connections they would change")
		case "include":
			note("Include", "included files are not read — import them too")
		default:
			if inMatch {
				continue
			}
			if cur == nil { // options before the first Host apply to every host
				block([]string{"*"})
			}
			cur.opts = append(cur.opts, [2]string{key, val})
		}
	}
	for i, b := range cfg.blocks {
		if slices.ContainsFunc(b.patterns, sshPattern) {
			cfg.wild = append(cfg.wild, i)
			continue
		}
		for _, p := range b.patterns {
			if at := cfg.exact[p]; len(at) == 0 || at[len(at)-1] != i {
				cfg.exact[p] = append(at, i)
			}
		}
	}
	return cfg
}

func firstError(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// of returns the options of a host by their lower-case names.
func (cfg *sshConfig) of(name string) sshOptions {
	out := sshOptions{}
	at := append(slices.Clone(cfg.exact[name]), cfg.wild...)
	slices.Sort(at)
	for _, i := range at {
		b := cfg.blocks[i]
		for _, p := range b.patterns {
			cfg.steps += 1 + len(p)*len(name)/16
		}
		if cfg.steps > sshConfigMaxSteps || cfg.im.stopped() {
			cfg.im.err = firstError(cfg.im.err, fmt.Errorf("the SSH config has too many hosts and patterns: split it into smaller files"))
			return out
		}
		if !b.applies(name) {
			continue
		}
		cfg.steps += len(b.opts)
		for _, o := range b.opts {
			switch o[0] {
			case "localforward", "remoteforward", "dynamicforward":
				out[o[0]] = append(out[o[0]], o[1])
			default:
				if len(out[o[0]]) == 0 {
					out[o[0]] = []string{o[1]}
				}
			}
		}
	}
	return out
}

type sshOptions map[string][]string

func (o sshOptions) get(key string) string {
	if v := o[key]; len(v) > 0 {
		return strings.Trim(v[0], `"`)
	}
	return ""
}

// address is where the host called name is, with a port that is not 22.
func (o sshOptions) address(name string) string {
	host := name
	if h := o.get("hostname"); h != "" {
		host = strings.NewReplacer("%%", "%", "%h", name).Replace(h)
	}
	port, _ := strconv.Atoi(o.get("port"))
	return hostWithPort(host, "SSH", port)
}

func importSSHConfigWith(im *importer, text, folder string) (*importResult, error) {
	cfg := readSSHConfig(im, text)
	if folder = strings.TrimSpace(folder); folder == "" {
		folder = "SSH config"
	}
	allowKeys := serverKeysAllowed(im.userID)
	connect := func(name, host, user string, o sshOptions) Connection {
		c := Connection{Name: name, Protocol: "SSH", Host: host, Username: user, AuthMethod: "PASSWORD", UserID: im.userID}
		if id := o.get("identityfile"); id != "" && !strings.EqualFold(id, "none") {
			if allowKeys {
				c.AuthMethod, c.KeyPath = "KEY_FILE", expandHome(id)
			} else {
				im.note(name, "IdentityFile "+id+" not used (key files on the WRM server are for administrators) — add the key or a password")
			}
		}
		return c
	}
	// Every name of a Host line that is not a pattern. Several names of one server make one connection.
	type host struct {
		name string
		o    sshOptions
	}
	var hosts []host
	names := map[string]string{} // lower-case name → the connection
	for _, b := range cfg.blocks {
		first, firstAt := "", ""
		for _, name := range b.patterns {
			if sshPattern(name) || names[strings.ToLower(name)] != "" {
				continue
			}
			o := cfg.of(name)
			if im.stopped() {
				return nil, im.err
			}
			at := strings.ToLower(o.address(name)) + "\x00" + o.get("user") + "\x00" + o.get("proxyjump") + "\x00" + o.get("proxycommand")
			if first != "" && at == firstAt {
				names[strings.ToLower(name)] = first
				im.note(name, "another name for "+first+", which was imported once")
				continue
			}
			if first == "" {
				first, firstAt = name, at
			}
			names[strings.ToLower(name)] = name
			hosts = append(hosts, host{name, o})
		}
	}
	// jumpTo returns the connection for "[user@]host[:port]" and adds one when no Host entry is it.
	jumpTo := func(spec string) string {
		if name := names[strings.ToLower(spec)]; name != "" {
			return name
		}
		user, at, port := sshDestination(spec)
		o := cfg.of(at)
		if name := names[strings.ToLower(at)]; name != "" && (user == "" || user == o.get("user")) && (port == 0 || strconv.Itoa(port) == firstNonEmpty(o.get("port"), "22")) {
			return name
		}
		if port != 0 {
			o["port"] = []string{strconv.Itoa(port)}
		}
		names[strings.ToLower(spec)] = spec
		im.push(&importItem{c: connect(spec, o.address(at), firstNonEmpty(user, o.get("user")), o), folder: folder})
		im.note(spec, "created for a ProxyJump — set its password or key")
		return spec
	}
	for _, h := range hosts {
		if im.stopped() {
			return nil, im.err
		}
		item := &importItem{c: connect(h.name, h.o.address(h.name), h.o.get("user"), h.o), folder: folder}
		if pj := h.o.get("proxyjump"); pj != "" && !strings.EqualFold(pj, "none") {
			hops := strings.Split(pj, ",")
			item.jumpName = jumpTo(strings.TrimSpace(hops[len(hops)-1]))
			if len(hops) > 1 {
				im.note(h.name, "ProxyJump chain "+pj+": the hops are linked if they are separate Host entries; check the jump host of each")
			}
		} else if pc := h.o.get("proxycommand"); pc != "" && !strings.EqualFold(pc, "none") {
			if j := proxyCommandJump(pc); j != "" {
				item.jumpName = jumpTo(j)
			} else {
				im.note(h.name, "ProxyCommand not imported: "+pc)
			}
		}
		for _, f := range [][2]string{{"local", "LocalForward"}, {"remote", "RemoteForward"}, {"dynamic", "DynamicForward"}} {
			for _, v := range h.o[strings.ToLower(f[1])] {
				if d, ok := parseForward(f[0], v); ok {
					item.tunnels = append(item.tunnels, d)
				} else {
					im.note(h.name, f[1]+" not understood: "+v)
				}
			}
		}
		im.push(item)
	}
	if im.stopped() {
		return nil, im.err
	}
	if len(im.items) == 0 {
		return nil, fmt.Errorf("no Host entries found")
	}
	if err := im.commit(); err != nil {
		return nil, err
	}
	return &im.res, nil
}

// sshDestination takes "[user@]host[:port]" and "ssh://…" apart; port is 0 when there is none.
func sshDestination(s string) (user, host string, port int) {
	if u, err := url.Parse(s); err == nil && strings.EqualFold(u.Scheme, "ssh") && u.Host != "" {
		port, _ = strconv.Atoi(u.Port())
		return u.User.Username(), u.Hostname(), port
	}
	if i := strings.LastIndex(s, "@"); i >= 0 {
		user, s = s[:i], s[i+1:]
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		port, _ = strconv.Atoi(p)
		return user, h, port
	}
	return user, strings.Trim(s, "[]"), 0
}

// proxyCommandJump returns the jump host of a ProxyCommand that is an ssh to it: "ssh -W %h:%p
// bastion" or "ssh bastion nc %h %p"; "" for every other command.
func proxyCommandJump(cmd string) string {
	f := strings.Fields(strings.TrimPrefix(cmd, "exec "))
	if len(f) == 0 || f[0] != "ssh" && !strings.HasSuffix(f[0], "/ssh") {
		return ""
	}
	user, port, host, forwards := "", "", "", false
	for i := 1; i < len(f); i++ {
		a := f[i]
		if host != "" && !strings.HasPrefix(a, "-") { // the command on the jump host
			return sshSpec(user, host, port, forwards || a == "nc" || a == "netcat" || strings.HasSuffix(a, "/nc"))
		}
		if !strings.HasPrefix(a, "-") {
			host = a
			continue
		}
		at := strings.IndexAny(a[1:], "BbcDEeFIiJLlmOoPpQRSWw") // options with a value
		if at < 0 {
			continue
		}
		opt, val := a[at+1], a[at+2:]
		if val == "" && i+1 < len(f) {
			i++
			val = f[i]
		}
		switch opt {
		case 'W':
			forwards = true
		case 'l':
			user = val
		case 'p':
			port = val
		case 'J', 'F': // another jump host or another config
			return ""
		}
	}
	return sshSpec(user, host, port, forwards)
}

func sshSpec(user, host, port string, ok bool) string {
	if !ok || host == "" {
		return ""
	}
	if user != "" && !strings.Contains(host, "@") {
		host = user + "@" + host
	}
	if port != "" {
		host += ":" + port
	}
	return host
}

// withoutSSHComment cuts a line at the first word that starts with #, as ssh does.
func withoutSSHComment(line string) string {
	quote, last := byte(0), byte(' ')
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case quote != 0:
			if c == quote && last != '\\' {
				quote = 0
			}
		case c == '#' && (last == ' ' || last == '\t'):
			return line[:i]
		case (c == '"' || c == '\'') && last != '\\':
			quote = c
		}
		last = line[i]
	}
	return line
}

func splitSSHOption(line string) (string, string) {
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return line, ""
	}
	key := line[:i]
	val := strings.TrimLeft(line[i:], " \t")
	val = strings.TrimSpace(strings.TrimPrefix(val, "="))
	return key, val
}
