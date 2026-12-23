package main

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ─── WHICH ADDRESSES WRM CONNECTS TO ─────────────────
//
// Shared address rules: what is not on the public internet (egress_policy=public_only, HTTP
// requests of addons), addresses for programs that open the connection themselves (ping,
// ipmitool), and the targets guacd is told to connect to.

// embeddedIPv4 returns the IPv4 address inside an IPv6 address that carries one: NAT64
// (64:ff9b::/96), 6to4 (2002::/16) and the old IPv4-compatible form (::a.b.c.d). Other
// addresses are returned as they are. Rules for IPv4 addresses apply to these forms too.
func embeddedIPv4(ip net.IP) net.IP {
	if len(ip) != net.IPv6len || ip.To4() != nil {
		return ip
	}
	zero := func(b []byte) bool {
		for _, c := range b {
			if c != 0 {
				return false
			}
		}
		return true
	}
	switch {
	case ip[0] == 0x00 && ip[1] == 0x64 && ip[2] == 0xff && ip[3] == 0x9b && zero(ip[4:12]):
		return net.IPv4(ip[12], ip[13], ip[14], ip[15])
	case ip[0] == 0x20 && ip[1] == 0x02:
		return net.IPv4(ip[2], ip[3], ip[4], ip[5])
	case zero(ip[:12]) && !ip.IsLoopback() && !ip.IsUnspecified():
		return net.IPv4(ip[12], ip[13], ip[14], ip[15])
	}
	return ip
}

// addressForms returns every address ip may lead to: itself or the IPv4 address it carries, and
// for the NAT64 prefix for local use (64:ff9b:1::/48) each place the network may keep the IPv4
// address at (RFC 6052: prefixes of 48, 56, 64 and 96 bits).
func addressForms(ip net.IP) []net.IP {
	out := []net.IP{embeddedIPv4(ip)}
	if b := ip.To16(); b != nil && nat64Local.Contains(b) {
		out = append(out, net.IPv4(b[6], b[7], b[9], b[10]), net.IPv4(b[7], b[9], b[10], b[11]), net.IPv4(b[9], b[10], b[11], b[12]), net.IPv4(b[12], b[13], b[14], b[15]))
	}
	return out
}

var nat64Local = &net.IPNet{IP: net.ParseIP("64:ff9b:1::"), Mask: net.CIDRMask(48, 128)}

// Ranges the net package does not call private, but that do not lead to the public internet.
var nonPublicNets = func() []*net.IPNet {
	var out []*net.IPNet
	for _, s := range []string{
		"0.0.0.0/8",        // "this network": Linux takes it for the machine itself
		"100.64.0.0/10",    // carrier-grade NAT, used by overlay networks
		"168.63.129.16/32", // the Azure platform's service address
		"192.0.0.0/24",     // protocol assignments (DS-Lite, NAT64 discovery)
		"198.18.0.0/15",    // network tests
		"240.0.0.0/4",      // reserved, and broadcast
		"64:ff9b:1::/48",   // NAT64 prefix for local use
		"fec0::/10",        // the old site-local addresses
	} {
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}()

// nonPublicIP reports an address in a private, local or reserved range.
func nonPublicIP(ip net.IP) bool {
	ip = embeddedIPv4(ip)
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, n := range nonPublicNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// isMetadataIP reports the address of a cloud metadata service. The link-local ones besides
// 169.254.169.254 are refused as such (guardEgressIP).
func isMetadataIP(ip net.IP) bool {
	for _, a := range addressForms(ip) {
		switch a.String() {
		case "169.254.169.254",
			"100.100.100.200",               // Alibaba Cloud
			"192.0.0.192",                   // Oracle Cloud, older images
			"168.63.129.16",                 // the platform service of Azure
			"fd00:ec2::254", "fd00:ec2::23", // AWS: instances, and logins of Kubernetes pods
			"fd20:ce::254": // Google Cloud
			return true
		}
	}
	return false
}

// lookupTarget resolves a host name or address; IPv4 addresses come first (guacd in a
// container and the ping of some systems have no IPv6).
func lookupTarget(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if ip := net.ParseIP(strings.SplitN(host, "%", 2)[0]); ip != nil {
		return []net.IP{ip}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("the WRM server cannot resolve %s: %s", host, shortNetError(err))
	}
	out := make([]net.IP, len(addrs))
	for i, a := range addrs {
		out[i] = a.IP
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].To4() != nil && out[j].To4() == nil })
	return out, nil
}

// checkedToolAddress returns the address a program on the WRM server (ping, traceroute,
// ipmitool) is given for host: one the egress policy allows. The program must not look the
// name up again, the answer could be another one by then.
func checkedToolAddress(ctx context.Context, host string) (string, error) {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if err := guardEgressHost(h); err != nil {
		return "", err
	}
	ips, err := lookupTarget(ctx, h)
	if err != nil {
		return "", err
	}
	err = fmt.Errorf("%s did not resolve to an address", host)
	for _, ip := range ips {
		if err = guardEgressIP(h, ip); err == nil {
			return ip.String(), nil
		}
	}
	return "", err
}

// ─── remote desktop targets ──────────────────────────

// dockerHostNames lead from a container to its Docker host. WRM on that host may not know
// them, and they can reach services that listen on the host's loopback only.
var dockerHostNames = map[string]bool{"host.docker.internal": true, "gateway.docker.internal": true, "host.containers.internal": true,
	"docker.for.mac.host.internal": true, "docker.for.mac.localhost": true, "docker.for.win.localhost": true}

// dockerDesktopNet is where containers see the host in Docker Desktop.
var dockerDesktopNet = net.IPNet{IP: net.IPv4(192, 168, 65, 0).To4(), Mask: net.CIDRMask(24, 32)}

// desktopTarget returns the host guacd is told to connect to. guacd opens the connection, so
// WRM's own checks of a dial do not see it: a TELNET, VNC or RDP connection could lead into
// another user's tunnel on this machine, to a cloud metadata service or to guacd itself.
// guacd gets the address that was checked, not the name, whose answer can change.
//
// Behind a route (routed) the target is WRM's own relay, whose connections are checked. With
// an RD Gateway only the gateway is contacted and resolves the target; it is checked here,
// but keeps its name: its certificate and web server need it.
func desktopTarget(ctx context.Context, c Connection, opts map[string]string, host string, port int, routed bool) (string, error) {
	if gw := opts["gateway_host"]; gw != "" && strings.EqualFold(c.Protocol, "RDP") {
		gwPort, err := strconv.Atoi(firstNonEmpty(opts["gateway_port"], "443"))
		if err != nil {
			return "", fmt.Errorf("invalid gateway port")
		}
		if _, err := desktopAddresses(ctx, c.UserID, gw, gwPort); err != nil {
			return "", fmt.Errorf("RD Gateway: %v", err)
		}
		return host, nil
	}
	if routed {
		return host, nil
	}
	list, err := desktopAddresses(ctx, c.UserID, host, port)
	if err != nil {
		return "", err
	}
	if len(list) > 1 {
		// guacd used to try every address of a name; now WRM finds the one that answers.
		for _, a := range list[:min(len(list), 4)] {
			if conn, err := net.DialTimeout("tcp", net.JoinHostPort(a, strconv.Itoa(port)), 2*time.Second); err == nil {
				conn.Close()
				return a, nil
			}
		}
	}
	return list[0], nil
}

// desktopAddresses resolves host and returns the addresses guacd may connect to for ownerID.
func desktopAddresses(ctx context.Context, ownerID int, host string, port int) ([]string, error) {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if dockerHostNames[h] {
		if err := guardDesktopLocalPort(ownerID, port); err != nil {
			return nil, err
		}
		return []string{h}, nil
	}
	ips, err := lookupTarget(ctx, h)
	if err != nil {
		return nil, fmt.Errorf("%v. Check the name, or enter the IP address", err)
	}
	var out []string
	err = fmt.Errorf("%s did not resolve to an address", host)
	for _, ip := range ips {
		if gerr := guardDesktopIP(ctx, ownerID, h, ip, port); gerr != nil {
			err = gerr
			continue
		}
		out = append(out, ip.String())
	}
	if len(out) == 0 {
		return nil, err
	}
	return out, nil
}

func guardDesktopIP(ctx context.Context, ownerID int, host string, ip net.IP, port int) error {
	if isMetadataIP(ip) {
		return fmt.Errorf("%s is a cloud metadata address", host)
	}
	if e := embeddedIPv4(ip); (e.IsLinkLocalUnicast() || e.IsMulticast()) && !egressPrivateAllowed(host) && !egressPrivateAllowed(ip.String()) {
		return fmt.Errorf("%s is a link-local address; an administrator can allow it in egress_allow_hosts", host)
	}
	inDockerDesktop := guacdGOOS == "windows" || guacdGOOS == "darwin"
	if isLocalIP(embeddedIPv4(ip)) || inDockerDesktop && dockerDesktopNet.Contains(ip) {
		return guardDesktopLocalPort(ownerID, port)
	}
	if gh, gp, err := net.SplitHostPort(getSetting("guacd_address")); err == nil && gp == strconv.Itoa(port) {
		if own, err := lookupTarget(ctx, gh); err == nil {
			for _, g := range own {
				if g.Equal(ip) {
					return errDesktopGuacd
				}
			}
		}
	}
	return nil
}

var errDesktopGuacd = fmt.Errorf("this is the address of guacd, WRM's own remote desktop service")

// guardDesktopLocalPort: port on the WRM machine (or on guacd's, which is usually the same)
// is neither guacd nor the tunnel of another user.
func guardDesktopLocalPort(ownerID, port int) error {
	_, gp, _ := net.SplitHostPort(getSetting("guacd_address"))
	if p := strconv.Itoa(port); p == guacdContainerPort || p == gp {
		return errDesktopGuacd
	}
	if owner := tunnelMgr.localListenerOwner(port); owner != 0 && owner != ownerID {
		return fmt.Errorf("port %d on this host belongs to another user's tunnel", port)
	}
	return nil
}
