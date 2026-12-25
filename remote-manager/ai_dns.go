package main

// Names that a command looks up (v14.63.2). A lookup reaches the DNS server of the name's
// domain, whoever runs it. An instruction hidden in a log or a web page could make the AI look
// up "<what it read>.example.com" and so send it out, and dig, nslookup and ping run without a
// question. So WRM asks when the command names a DNS server outside the network, or a name that
// is unusually long or looks like encoded data. Ordinary lookups go on without a question.

import (
	"net/netip"
	"strings"
)

const (
	dnsNameMax  = 90 // reverse names of IPv6 have 72, names of load balancers in clouds up to about 80
	dnsLabelMax = 50
	dnsWordsMax = 180 // all names of one command
)

// dnsKnownResolvers are public resolvers that pass a question on as the server's own would.
var dnsKnownResolvers = map[string]bool{
	"1.1.1.1": true, "1.0.0.1": true, "8.8.8.8": true, "8.8.4.4": true, "9.9.9.9": true, "149.112.112.112": true, "208.67.222.222": true, "208.67.220.220": true,
	"2606:4700:4700::1111": true, "2606:4700:4700::1001": true, "2001:4860:4860::8888": true, "2001:4860:4860::8844": true, "2620:fe::fe": true, "2620:fe::9": true,
}

// aiLookupAsks says why looking up names at server ("" for the one of the system) needs a question.
func aiLookupAsks(server string, names ...string) string {
	if server != "" && !dnsServerInside(server) {
		return "it asks the DNS server " + truncateStr(server, 80) + " outside your network"
	}
	total := 0
	for _, n := range names {
		if _, err := netip.ParseAddr(n); err == nil {
			continue
		}
		total += len(n)
		if len(n) > dnsNameMax {
			return "it looks up an unusually long name, which can carry data out"
		}
		for _, label := range strings.Split(n, ".") {
			if len(label) > dnsLabelMax || dnsLooksEncoded(label) {
				return "it looks up a name that looks like encoded data: " + truncateStr(label, 60)
			}
		}
	}
	if total > dnsWordsMax {
		return "it looks up many long names, which can carry data out"
	}
	return ""
}

// dnsLooksEncoded: a long word of letters and digits, as hex, base32 and base64 are. Names of
// machines are short or have hyphens between words.
func dnsLooksEncoded(label string) bool {
	digits, letters, hex, hyphens := 0, 0, 0, 0
	for _, r := range strings.ToLower(label) {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r >= 'a' && r <= 'z':
			letters++
			if r <= 'f' {
				hex++
			}
		case r == '-':
			hyphens++
		}
	}
	return digits+letters >= 24 && digits >= 4 && (hyphens == 0 && letters >= 4 || hex == letters)
}

func dnsServerInside(server string) bool {
	server = strings.TrimSuffix(strings.ToLower(strings.Trim(server, "[]")), ".")
	if a, err := netip.ParseAddr(server); err == nil {
		a = a.Unmap().WithZone("")
		return a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || netip.MustParsePrefix("100.64.0.0/10").Contains(a) || dnsKnownResolvers[a.String()]
	}
	if strings.ContainsAny(server, ":/%#, ") || strings.Trim(server, "0123456789.") == "" || strings.HasPrefix(server, "0x") {
		return false // an address in an unusual form
	}
	if !strings.Contains(server, ".") { // a machine of the own domain
		return true
	}
	for _, own := range []string{".local", ".lan", ".internal", ".intranet", ".corp", ".home.arpa", ".localdomain"} {
		if strings.HasSuffix(server, own) {
			return true
		}
	}
	return false
}

// roLookup checks the operands of a command from the one with number first: names, and after
// them the DNS server when server is set.
func roLookup(first int, server bool, checks ...func(*roState, *roCall) string) func(*roState, *roCall) string {
	return func(st *roState, c *roCall) string {
		for _, check := range checks {
			if why := check(st, c); why != "" {
				return why
			}
		}
		at := ""
		var names []string
		for i := first; i < len(c.Pos); i++ {
			switch {
			case server && i == first+1:
				at = c.pos(i)
			default:
				names = append(names, c.pos(i))
			}
		}
		return aiLookupAsks(at, names...)
	}
}

// roDig: dig names its servers with @ and takes names also in -q and -x.
func roDig(_ *roState, c *roCall) string {
	names := append(c.vals("-q"), c.vals("-x")...)
	for i := range c.Pos {
		w := c.pos(i)
		if s, ok := strings.CutPrefix(w, "@"); ok {
			if why := aiLookupAsks(s); why != "" || s == "" {
				return firstNonEmpty(why, "a DNS server without a name")
			}
			continue
		}
		names = append(names, w)
	}
	return aiLookupAsks("", names...)
}

// roLsofHosts: lsof -i @host looks the host up.
func roLsofHosts(st *roState, c *roCall) string {
	if why := roLsof(st, c); why != "" {
		return why
	}
	names := []string{}
	add := func(v string) { // TCP@host:443
		_, host, _ := strings.Cut(v, "@")
		names = append(names, lookupHost(host))
	}
	for _, v := range c.vals("-i") {
		add(v)
	}
	for i := range c.Pos {
		add(c.pos(i))
	}
	return aiLookupAsks("", names...)
}

// lookupHost is the host of host:port and of [address]:port.
func lookupHost(v string) string {
	if i := strings.LastIndex(v, ":"); i >= 0 && (strings.Count(v, ":") == 1 || strings.HasPrefix(v, "[")) {
		if strings.HasSuffix(v, "]") {
			i = len(v)
		}
		v = v[:i]
	}
	return strings.Trim(v, "[]")
}

// roSocketHosts: ss dst <name> looks the name up. A whole filter can be one quoted word.
func roSocketHosts(_ *roState, c *roCall) string {
	var names []string
	for i := range c.Pos {
		for _, w := range strings.Fields(c.pos(i)) {
			names = append(names, lookupHost(w))
		}
	}
	return aiLookupAsks("", names...)
}

// roTLSNames: openssl s_client looks its server up and sends the other names to it.
func roTLSNames(c *roCall) string {
	names := c.vals("-host", "-servername", "-xmpphost", "-name", "-alpn")
	for _, v := range c.vals("-connect") {
		names = append(names, lookupHost(v))
	}
	for i := range c.Pos {
		names = append(names, lookupHost(c.pos(i)))
	}
	return aiLookupAsks("", names...)
}

// psLookupCmdlet is the same for Resolve-DnsName, Test-Connection and Test-NetConnection.
func psLookupCmdlet(c *psCall) string {
	for _, server := range strings.Split(strings.Join(c.vals["server"], ","), ",") {
		if why := aiLookupAsks(strings.TrimSpace(server)); why != "" {
			return why
		}
	}
	return aiLookupAsks("", append(append([]string{}, c.vals["name"]...), c.vals["computername"]...)...)
}

// psLookup is the same for ping, tracert, pathping and nslookup of Windows.
func psLookup(_, words []string, _ bool) string {
	if len(words) == 0 {
		return ""
	}
	return aiLookupAsks(strings.Join(words[1:], " "), words[0])
}
