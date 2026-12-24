package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// ─── LIVE ACCESS ─────────────────────────────────────
//
// A terminal, desktop, tunnel, AI session, room seat, file transfer or addon app socket is checked
// when it opens and then lives on without a request of its own. Each of them keeps a liveAccess:
// who opened it, in which sign-in session, through which share, connection and grant. So one
// question has one answer everywhere: is this access still given (refused)?
//
//   - liveAdmit asks right after the thing was registered. The login before that can take long, and
//     a withdrawal in the meantime found nothing to end yet.
//   - endHere ends at once what a withdrawal covers: an account, a sign-in session, a share, a grant.
//   - liveRecheck asks again every 30 seconds, for everything that ends without an event: an expired
//     share or sign-in, a new just-in-time rule, a feature the person's role or teams no longer
//     allow, a change made by another process (wrm -reset-password) on the same database.
//     rolesChanged lets it ask at once.

type liveAccess struct {
	UserID     int // acting account (0 = guest of a share link)
	SessionID  int // sign-in session it was opened in (0 = none: guests, AI connections, tunnels WRM starts by itself)
	ConnID     int // connection it uses (0 = none)
	GrantID    int // just-in-time grant it was opened under (0 = none)
	ShareID    int // share it goes through (0 = the account's own connection)
	ShareOwner int
	app        int    // addon app instance: opening it needs no right to the connection behind it
	background bool   // work WRM does by itself for the owner of the connection (background)
	perm       string // what the share must allow; for an app: the role in it
	breakGlass bool   // opened without a grant by a break-glass administrator, who gave the reason then
	loginOwner int    // proxy tunnel: the account whose connection it logs in with
	shareToken string // link of the share at that time; members do not depend on it
	shareCtx   accessCtx
	ownHome    bool       // with several nodes: it runs at the home of UserID, not of ShareOwner (AI sessions)
	policy     string     // who-policy that must still allow the account ("" = none)
	forward    *tunnelDef // tunnel: the server it leads to needs access too
}

// ownLive is the access of an account to its own connection, outside any sign-in session.
func ownLive(userID, connID int) liveAccess { return liveAccess{UserID: userID, ConnID: connID} }

// background marks c as loaded for work that no person started (monitoring, status and chain
// checks, Git checks): access rules do not hold for it. Every login without this mark is
// checked against the rules, see acting.
func (c Connection) background() Connection {
	c.by = &liveAccess{UserID: c.UserID, ConnID: c.ID, background: true}
	return c
}

// acting is the access a login on c is for. Code that opens connections for somebody else than
// their owner (a share member, an AI session, a tunnel) sets c.by.
func (c Connection) acting() liveAccess {
	if c.by != nil {
		return *c.by
	}
	return ownLive(c.UserID, c.ID)
}

// hop is a connection that c is reached through, opened for whoever opens c.
func (c Connection) hop(via Connection) Connection {
	by := c.acting()
	via.by = &by
	return via
}

// requestLive is the access of a request to the user's own connection.
func requestLive(r *http.Request, userID, connID, grantID int) *liveAccess {
	l := liveAccess{UserID: userID, SessionID: signInID(r), ConnID: connID, GrantID: grantID}.withBreakGlass()
	return &l
}

// live is the access authorizeConnection gave a request, for what it opens on connID.
func (a *connAccess) live(connID int, perm string) liveAccess {
	l := liveAccess{UserID: a.UserID, SessionID: a.SessionID, ConnID: connID, GrantID: a.GrantID, perm: perm}
	if a.Share != nil {
		l = l.through(a.Share)
	}
	return l.withBreakGlass()
}

// through makes l an access through a share.
func (l liveAccess) through(sa *ShareAccess) liveAccess {
	l.UserID, l.ShareID, l.ShareOwner, l.shareToken, l.shareCtx = sa.UserID, sa.Share.ID, sa.Share.OwnerID, sa.Share.Token, sa.Ctx
	if l.UserID == 0 {
		l.SessionID = 0
	}
	return l
}

// shareLive is the access of a share member who uses connID with the permission perm.
func shareLive(r *http.Request, sa *ShareAccess, connID int, perm string, grantID int) liveAccess {
	return liveAccess{SessionID: signInID(r), ConnID: connID, GrantID: grantID, perm: perm}.through(sa).withBreakGlass()
}

// name is who uses it, for audit entries and lists.
func (l liveAccess) name() string {
	if l.UserID == 0 && l.ShareID > 0 {
		return "guest"
	}
	return usernameOf(l.UserID)
}

func (l liveAccess) withBreakGlass() liveAccess {
	l.breakGlass = l.GrantID == 0 && userIsBreakGlass(l.UserID)
	return l
}

// signInID is the sign-in session of the request (0 = none).
func signInID(r *http.Request) int {
	if s, err := lookupSession(r); err == nil {
		return s.ID
	}
	return 0
}

// refused says why this access is no longer given; "" means that it still is. With an error WRM
// could not check: what runs is kept and checked again in the next round.
func (l liveAccess) refused() (string, error) { return l.refusedIn(&jitRound{}) }

func (l liveAccess) refusedIn(round *jitRound) (string, error) {
	return surely(func() string { return l.whyRefused(round) })
}

// surely asks why something is refused. The checks read "not allowed" when a query fails. That
// must not end anybody's work: only a second answer from a database that can be read counts.
func surely(why func() string) (string, error) {
	if why() == "" {
		return "", nil
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return "", err
	}
	return why(), nil
}

// refusedNow is refused for something that opens: when WRM cannot check, it does not open.
func (l liveAccess) refusedNow() string {
	why, err := l.refused()
	if err != nil {
		return "WRM could not check your access. Try again."
	}
	return why
}

func (l liveAccess) whyRefused(round *jitRound) string {
	if lockdownRefuses(l.UserID) && !l.background {
		return "WRM is in lockdown"
	}
	if l.UserID > 0 && accountStopped(l.UserID) {
		return "This account may no longer use WRM"
	}
	if l.loginOwner > 0 && accountStopped(l.loginOwner) {
		return "The account that owns this proxy may no longer use WRM"
	}
	if l.SessionID > 0 {
		var lockedAt string
		if db.QueryRow(`SELECT COALESCE(locked_at,'') FROM auth_sessions WHERE id=? AND user_id=?`, l.SessionID, l.UserID).Scan(&lockedAt) != nil {
			return signInEnded
		}
		// A locked screen keeps terminals and transfers running, but shows no app.
		if l.app > 0 && lockedAt != "" && screenLockMode() == "server" {
			return "WRM is locked"
		}
	}
	switch {
	case l.app > 0:
		if a, ok := addonAppAccessOf(l.UserID, l.app); !ok {
			return "Your access to this app has ended"
		} else if a.role != l.perm {
			return "Your role in this app was changed"
		}
	case l.ConnID > 0 && userRole(l.UserID) == userRoleAuditor:
		return "Security auditors cannot open connections"
	case l.ShareID > 0:
		if why := l.shareRefuses(); why != "" {
			return why
		}
	case l.ConnID > 0 && !userOwnsConnection(l.ConnID, l.UserID):
		return "The connection was deleted or belongs to someone else now"
	}
	if !l.background {
		if _, err := round.allows(l.UserID, l.ConnID); err != nil && !(l.breakGlass && userIsBreakGlass(l.UserID)) {
			return err.Error()
		}
		if l.forward != nil {
			if _, err := round.allowsForward(l.UserID, *l.forward); err != nil && !(l.breakGlass && userIsBreakGlass(l.UserID)) {
				return err.Error()
			}
		}
	}
	if l.policy != "" && !policyWhoAllows(l.UserID, l.policy) {
		return "The policy " + l.policy + " no longer allows this for your account"
	}
	return ""
}

func (l liveAccess) shareRefuses() string {
	share, err := getShareByID(l.ShareID)
	if err != nil {
		return "The share was removed"
	}
	sa, d := resolveShareAccessCtx(share, l.shareCtx)
	switch {
	case d != nil:
		return d.Message
	case !sa.Member && !sa.IsOwner && share.Token != l.shareToken:
		return "The share link was changed by its owner"
	case l.perm != "" && !sharePerms(share, sa.Role, sa.Guest)[l.perm]:
		return fmt.Sprintf("Your role in this share (%s) does not allow this any more", sa.Role)
	case l.ConnID > 0 && !shareHasConnection(share, l.ConnID):
		return "The connection is no longer part of this share"
	}
	return ""
}

// accountStopped: an administrator or SCIM disabled the account, or it can only sign in through a
// directory that no longer lets it in. Its own access ends, and so does what it gave to others
// (shares).
func accountStopped(userID int) bool {
	stopped, err := readAccountStopped(userID)
	return err != nil || stopped
}

// accountStoppedSQL says for a user u whether the account is disabled or has no way to sign in left.
const accountStoppedSQL = `(CASE WHEN u.disabled=1 OR (COALESCE(u.sso_only,0)=1
	AND NOT EXISTS (SELECT 1 FROM user_identities WHERE user_id=u.id AND revoked=0)
	AND NOT EXISTS (SELECT 1 FROM ldap_identities WHERE user_id=u.id AND revoked=0)) THEN 1 ELSE 0 END)`

func readAccountStopped(userID int) (bool, error) {
	var stopped int
	err := db.QueryRow(`SELECT `+accountStoppedSQL+` FROM users u WHERE u.id=?`, userID).Scan(&stopped)
	if errors.Is(err, sql.ErrNoRows) { // the account is gone
		return true, nil
	}
	return stopped == 1, err
}

// ── what is live now ──

// Kinds of live things; also the names of their counts in answers and audit entries.
const (
	liveTerminals = "terminals_ended"
	liveRooms     = "rooms_left"
	liveTunnels   = "tunnels_stopped"
	liveAI        = "ai_sessions_ended"
	liveTransfers = "transfers_ended"
	liveApps      = "apps_closed"
	liveEvents    = "" // event streams of the page: end, but are not counted
)

type liveThing struct {
	kind   string
	access liveAccess
	end    func(by int, reason string)
}

// liveReqs are the running requests that can last: file transfers, addon app sockets and streams,
// event streams. The other live things have a registry of their own.
var liveReqs = struct {
	sync.Mutex
	m map[*liveThing]bool
}{m: map[*liveThing]bool{}}

// trackLive registers a running request until done is called.
func trackLive(kind string, l liveAccess, end func(reason string)) (done func()) {
	t := &liveThing{kind: kind, access: l, end: func(_ int, reason string) { end(reason) }}
	liveReqs.Lock()
	liveReqs.m[t] = true
	liveReqs.Unlock()
	return func() {
		liveReqs.Lock()
		delete(liveReqs.m, t)
		liveReqs.Unlock()
	}
}

func liveThings() []liveThing {
	var out []liveThing
	terms.Lock()
	for _, t := range terms.m {
		out = append(out, liveThing{liveTerminals, t.access, func(_ int, reason string) { t.kill(reason) }})
	}
	terms.Unlock()
	out = append(out, liveSeats()...)
	out = append(out, tunnelMgr.live()...)
	for _, s := range aiActiveSessions(nil) {
		out = append(out, liveThing{liveAI, s.access, s.Kill})
	}
	liveReqs.Lock()
	for t := range liveReqs.m {
		out = append(out, *t)
	}
	liveReqs.Unlock()
	return out
}

// liveConns are the connections that something uses now.
func liveConns() map[int]bool {
	out := map[int]bool{}
	for _, t := range liveThings() {
		out[t.access.ConnID] = true
	}
	tunnelMgr.keys(func(t *tunnelRun) bool { out[t.conn.ID] = true; return false })
	return out
}

// ── ending ──

// endHere ends every live thing of this server for which why gives a reason and says how many of
// each kind. by is the administrator who did it (0 = WRM). With several nodes a withdrawal goes
// through everyNode.
func endHere(by int, why func(liveAccess) string) map[string]int {
	addonAppForgetAccess()
	n := map[string]int{liveTerminals: 0, liveRooms: 0, liveTunnels: 0, liveAI: 0, liveTransfers: 0, liveApps: 0}
	var ends []func()
	for _, t := range liveThings() {
		reason := why(t.access)
		if reason == "" {
			continue
		}
		if t.kind != liveEvents {
			n[t.kind]++
		}
		ends = append(ends, func() { t.end(by, reason) })
	}
	runEnds(ends)
	return n
}

// runEnds runs them in parallel: an end tells the browser why under a write deadline, so one
// stalled client must not hold up a lockdown or revocation of every other session.
func runEnds(ends []func()) {
	var wg sync.WaitGroup
	for _, end := range ends {
		wg.Go(func() {
			defer recoverGo("session kill")
			end()
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

// liveAdmit asks once more after a live thing was registered and ends it when its access was
// withdrawn in the meantime. It reports whether the thing may live on.
func liveAdmit(l liveAccess, end func(reason string)) bool {
	why := l.refusedNow()
	if why != "" {
		end(why)
	}
	return why == ""
}

const signInEnded = "The sign-in session it was opened in has ended"

// endSignIns deletes sign-in sessions (del is the statement, with RETURNING id) and ends
// everything that was opened in them. Sessions that expired are deleted where they are noticed;
// liveRecheck ends what they opened.
func endSignIns(reason, del string, args ...interface{}) (int64, error) {
	ids, err := deletedIDs(db, del, args...)
	return endSessions(ids, reason), err
}

// deletedIDs runs a DELETE … RETURNING id.
func deletedIDs(d dbHandle, del string, args ...interface{}) (map[int]bool, error) {
	ids := map[int]bool{}
	rows, err := d.QueryContext(context.Background(), del, args...)
	if err != nil {
		return ids, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			return ids, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

// endSessions ends what these sign-in sessions opened.
func endSessions(ids map[int]bool, reason string) int64 {
	if len(ids) > 0 {
		everyNode(nodeOrder{Do: orderSignIns, IDs: idList(ids), Reason: reason})
	}
	return int64(len(ids))
}

func endSessionsHere(ids map[int]bool, reason string) {
	endHere(0, func(l liveAccess) string {
		if ids[l.SessionID] {
			return reason
		}
		return ""
	})
}

// endConnections ends everything that uses connections which were just deleted.
func endConnections(ids map[int]bool, reason string) {
	everyNode(nodeOrder{Do: orderConnections, IDs: idList(ids), Reason: reason})
}

func endConnectionsHere(ids map[int]bool, reason string) {
	for id := range ids {
		tunnelMgr.stopConn(id, reason) // also tunnels that run over it as a jump host
	}
	endHere(0, func(l liveAccess) string {
		if ids[l.ConnID] {
			return reason
		}
		return ""
	})
}

// liveRecheck ends what lost its access without an event (see the top of this file), and starts
// the tunnels that waited for theirs.
func liveRecheck() {
	cleanupAuthSessions()
	for _, rm := range allRooms() {
		revalidateRoom(rm.shareID)
	}
	round := &jitRound{}
	endHere(0, func(l liveAccess) string {
		why, _ := l.refusedIn(round)
		return why
	})
	mdRecheckJobs()
	tunnelMgr.applyPolicy()
	tunnelMgr.startWaiting()
	tunnelMgr.followHomes(time.Now())
}

// recheckWanted wakes the loop of liveRecheck (jitLoop).
var recheckWanted = make(chan struct{}, 1)

// rolesChanged lets every node ask at once who may still do what: the role or the teams of
// somebody are different now. Many changes in a row (a directory) become one round.
func rolesChanged() { everyNode(nodeOrder{Do: orderRecheck}) }

func rolesChangedHere() {
	select {
	case recheckWanted <- struct{}{}:
	default:
	}
}

// ── running requests ──

// liveEnded is the error of a request whose access was withdrawn while it ran.
type liveEnded struct{ reason string }

func (e *liveEnded) Error() string { return e.reason }

// requestGuard is the access of a running file request, and its context.
type requestGuard struct {
	ctx    context.Context
	access liveAccess
}

// guardRequest ties a file request on c to its access. When the access is withdrawn, the
// request's context ends, a login that is still running is not used for it any more (withdrawn),
// and the connection to the browser is cut, so a long transfer stops. false: the access is gone
// already, and the answer is written.
func guardRequest(w http.ResponseWriter, r *http.Request, c *Connection, l liveAccess) bool {
	parent := r.Context()
	ctx, cancel := context.WithCancelCause(parent)
	done := trackLive(liveTransfers, l, func(reason string) {
		cancel(&liveEnded{reason})
		rc := http.NewResponseController(w)
		_ = rc.SetReadDeadline(time.Unix(1, 0))
		_ = rc.SetWriteDeadline(time.Unix(1, 0))
	})
	// The server ends the request's context when the handler has returned.
	context.AfterFunc(parent, func() { done(); cancel(nil) })
	*r = *r.WithContext(ctx)
	c.guard, c.grantID, c.by = &requestGuard{ctx, l}, l.GrantID, &l
	if why := l.refusedNow(); why != "" {
		jsonError(w, why, 403)
		return false
	}
	return true
}

// withdrawn is set once the access of the request that loaded c was withdrawn.
func (c Connection) withdrawn() error {
	if c.guard == nil || c.guard.ctx.Err() == nil {
		return nil
	}
	if e, ok := context.Cause(c.guard.ctx).(*liveEnded); ok {
		return e
	}
	// The browser left. Since then no withdrawal reached this request, so ask.
	if why := c.guard.access.refusedNow(); why != "" {
		return &liveEnded{why}
	}
	return nil
}

// signInStream gives an event stream of the page a context that ends with its sign-in session.
func signInStream(r *http.Request, userID int) (*http.Request, func()) {
	ctx, cancel := context.WithCancel(r.Context())
	done := trackLive(liveEvents, liveAccess{UserID: userID, SessionID: signInID(r)}, func(string) { cancel() })
	// A sign-out while the stream was opening did not find it yet.
	if _, err := currentUserID(r); err != nil {
		cancel()
	}
	return r.WithContext(ctx), func() { done(); cancel() }
}
