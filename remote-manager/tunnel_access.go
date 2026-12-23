package main

import (
	"cmp"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
)

// ─── WHO MAY KEEP A TUNNEL, AND WHERE IT MAY LEAD (v14.58.0) ─
//
// A tunnel runs as long as
//   - the tunnel policies allow it for its owner and for who started it. They name roles and
//     teams, so liveRecheck asks again and not only a change of a setting (applyPolicy);
//   - who started it may use the connection it runs over, and the server it leads to: a tunnel
//     to a server that an access rule protects needs the same access as a connection to that
//     server. The target is known for local and remote forwarding. A SOCKS tunnel names it only
//     when something connects through it; SECURITY.md lists that as not detected.

// refusedByPolicy is why the tunnel policies do not allow the tunnel ("" = they do).
func (d tunnelDef) refusedByPolicy() string {
	if err := tunnelsAllowedFor(d.UserID); err != nil {
		return err.Error()
	}
	if err := validateTunnelDef(&d, d.UserID); err != nil {
		return err.Error()
	}
	return ""
}

func (t *tunnelRun) refusedByPolicy() string {
	if t.reason == "desktop" {
		return "" // the way to a remote desktop over its jump hosts: nobody's own tunnel
	}
	// Whoever connects through a proxy opens no tunnel of their own.
	if by := t.by(); by.UserID > 0 && t.reason != "proxy" {
		if err := tunnelsAllowedFor(by.UserID); err != nil {
			return err.Error()
		}
	}
	return t.def.refusedByPolicy()
}

// forwardTarget is the server a tunnel leads to, as a connection of its owner that is not saved.
// false: a SOCKS tunnel.
func (ix *jitIndex) forwardTarget(d tunnelDef) (jitConnMeta, bool) {
	if d.Kind == "dynamic" || d.TargetPort <= 0 {
		return jitConnMeta{}, false
	}
	host := d.TargetHost
	ip := net.ParseIP(host)
	if via, ok := ix.conns[d.ConnID]; ok && d.Kind == "local" && (isLoopbackHost(host) || ip != nil && ip.IsUnspecified()) {
		if h, _, err := net.SplitHostPort(ix.server(via)); err == nil {
			host = h // a port of the server the tunnel runs over
		}
	}
	addr := net.JoinHostPort(host, strconv.Itoa(d.TargetPort))
	return jitConnMeta{Name: addr, UserID: d.UserID, Protocol: "SSH", Host: addr}, true
}

// allowsForward checks the server a tunnel leads to, and returns the grant it is opened under.
// A connection of the person's own to the same server that they may open now answers too: that
// is the one they can ask access for.
func (jr *jitRound) allowsForward(userID int, d tunnelDef) (int, error) {
	if !settingBool("jit_enabled") {
		return 0, nil
	}
	ix, err := jr.index()
	if err != nil {
		return 0, err
	}
	target, ok := ix.forwardTarget(d)
	if !ok || len(ix.rules) == 0 {
		return 0, nil
	}
	_, grant, missing, err := ix.check(userID, target)
	if err != nil || !missing {
		return grant.ID, err
	}
	own := slices.DeleteFunc(ix.sameServer(target)[1:], func(c jitConnMeta) bool { return c.UserID != userID })
	for _, c := range own {
		if _, grant, missing, err := ix.check(userID, c); err == nil && !missing {
			return grant.ID, nil
		}
	}
	if len(own) == 0 {
		return 0, &jitError{code: http.StatusForbidden, msg: fmt.Sprintf("The tunnel leads to a protected server (%s): just-in-time access is required. Save the server as a connection, request access to it and wait for approval.", target.Name)}
	}
	return 0, &jitError{code: http.StatusForbidden, msg: fmt.Sprintf("Just-in-time access is required for %s, because the tunnel leads to it. Request access and wait for approval.", own[0].Name)}
}

// requireTunnel is jitRequire for a tunnel: for the connection it runs over and for the server
// it leads to. With break-glass for one of the two it returns no grant: the grant for the other
// alone would not keep the tunnel (liveAccess.withBreakGlass).
func requireTunnel(w http.ResponseWriter, r *http.Request, userID int, c Connection, d tunnelDef) (int, bool) {
	_, err := jitAllows(userID, c.ID, "tunnel")
	broken := err != nil // jitRequire lets it through only with break-glass
	grantID, ok := jitRequire(w, r, userID, c.ID, "tunnel")
	if !ok {
		return 0, false
	}
	target, err := (&jitRound{}).allowsForward(userID, d)
	if err == nil {
		if target > 0 {
			jitRecordUse(r, userID, target, c.ID, "tunnel")
		}
		if broken {
			return 0, true
		}
		return cmp.Or(grantID, target), true
	}
	if jitMayBreakGlass(userID, err) {
		over := jitConnMeta{ID: c.ID, Name: c.Name + " (" + d.describe() + ")"}
		if err = jitBreakGlass(r, userID, over, "tunnel"); err == nil {
			return 0, true
		}
	}
	jitWriteError(w, err)
	return 0, false
}
