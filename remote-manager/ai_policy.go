package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ─── AI: PERMISSION MODES AND POLICIES ───────────────
//
// Every AI session has one mode:
//   read_only – a fixed set of read tools and commands the read-only classifier accepts;
//   ask       – reads run, every change waits for an approval of that exact item;
//   auto      – after an explicit opt-in: changes that match the session's allow list (and
//               not its deny list) run without asking until the time or action limit is
//               reached; everything else still asks.
// Destructive patterns are refused in every mode (ai_destructive.go).
//
// Which modes are allowed is decided on the server: the global ai_modes policy, then
// every ai_mode_rules entry that matches the connection (tag, folder, connection, host).
// The most restrictive answer wins — the allowed set is the intersection.
//
// The evaluation (aiEvaluate) is independent of how the session is driven (the built-in
// panel or MCP clients): the transport only shows approvals and passes
// the user's decision back.

const (
	aiModeReadOnly = "read_only"
	aiModeAsk      = "ask"
	aiModeAuto     = "auto"

	aiAllProviderKinds = "anthropic,openai,azure,bedrock,vertex,openai_compatible,opencode,opencode_go"
	// aiProviderKindsOldDefault is the value before OpenCode Go. An installation
	// that saved it meant "every kind", so loadAppSettings upgrades it once.
	aiProviderKindsOldDefault = "anthropic,openai,azure,bedrock,vertex,openai_compatible,opencode"
)

var aiModeOrder = []string{aiModeReadOnly, aiModeAsk, aiModeAuto}

func aiModeRank(m string) int {
	for i, x := range aiModeOrder {
		if x == m {
			return i
		}
	}
	return -1
}

func normalizeModeList(v string) ([]string, error) {
	seen := map[string]bool{}
	for _, x := range splitPatterns(strings.ToLower(v)) {
		x = strings.ReplaceAll(strings.ReplaceAll(x, "-", "_"), " ", "_")
		if x == "readonly" {
			x = aiModeReadOnly
		}
		if aiModeRank(x) < 0 {
			return nil, fmt.Errorf("unknown mode %q (use read_only, ask, auto)", x)
		}
		seen[x] = true
	}
	var out []string
	for _, m := range aiModeOrder {
		if seen[m] {
			out = append(out, m)
		}
	}
	return out, nil
}

func normalizeAIModes(v string) (string, error) {
	l, err := normalizeModeList(v)
	if err != nil {
		return "", err
	}
	return strings.Join(l, ","), nil
}

func normalizeAIKinds(v string) (string, error) {
	seen := map[string]bool{}
	for _, x := range splitPatterns(strings.ToLower(v)) {
		if !oneOf(x, strings.Split(aiAllProviderKinds, ",")...) {
			return "", fmt.Errorf("unknown provider kind %q (use %s)", x, aiAllProviderKinds)
		}
		seen[x] = true
	}
	var out []string
	for _, k := range strings.Split(aiAllProviderKinds, ",") {
		if seen[k] {
			out = append(out, k)
		}
	}
	return strings.Join(out, ","), nil
}

// aiModeRule limits the modes of matching connections.
type aiModeRule struct {
	Match string   `json:"match"` // tag | folder | connection | host
	Value string   `json:"value"`
	Modes []string `json:"modes"`
}

func parseAIModeRules(v string) ([]aiModeRule, error) {
	var rules []aiModeRule
	if strings.TrimSpace(v) == "" {
		return nil, nil
	}
	if err := json.Unmarshal([]byte(v), &rules); err != nil {
		return nil, fmt.Errorf("invalid JSON: %v", err)
	}
	if len(rules) > 200 {
		return nil, fmt.Errorf("at most 200 rules")
	}
	for i := range rules {
		r := &rules[i]
		r.Match = strings.ToLower(strings.TrimSpace(r.Match))
		r.Value = strings.TrimSpace(r.Value)
		if !oneOf(r.Match, "tag", "folder", "connection", "host") {
			return nil, fmt.Errorf("rule %d: match must be tag, folder, connection or host", i+1)
		}
		if r.Value == "" || len(r.Value) > 200 {
			return nil, fmt.Errorf("rule %d: value is required", i+1)
		}
		if r.Match == "connection" {
			if n, err := strconv.Atoi(r.Value); err != nil || n <= 0 {
				return nil, fmt.Errorf("rule %d: connection must be a connection id", i+1)
			}
		}
		if r.Match == "tag" {
			r.Value = normalizeTag(r.Value)
		}
		modes, err := normalizeModeList(strings.Join(r.Modes, ","))
		if err != nil {
			return nil, fmt.Errorf("rule %d: %v", i+1, err)
		}
		r.Modes = modes
		if r.Modes == nil {
			r.Modes = []string{}
		}
	}
	return rules, nil
}

func validateAIModeRules(v string) (string, error) {
	rules, err := parseAIModeRules(v)
	if err != nil {
		return "", err
	}
	if rules == nil {
		rules = []aiModeRule{}
	}
	b, _ := json.Marshal(rules)
	return string(b), nil
}

// aiConnFacts are the connection properties the mode rules look at.
type aiConnFacts struct {
	ID     int
	Host   string
	Tags   []string
	Folder string
}

func aiFactsOf(connID int) (aiConnFacts, error) {
	f := aiConnFacts{ID: connID}
	var tags, folder string
	err := db.QueryRow(`SELECT c.host, c.tags, COALESCE(f.name,'') FROM connections c LEFT JOIN folders f ON f.id=c.folder_id WHERE c.id=?`, connID).
		Scan(&f.Host, &tags, &folder)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return f, errDatabaseDown{err} // without its tags and folder no rule would match
	}
	f.Host = hostOnly(f.Host)
	f.Tags = parseTags(tags)
	f.Folder = folder
	return f, nil
}

func (r aiModeRule) matches(f aiConnFacts) bool {
	switch r.Match {
	case "tag":
		for _, t := range f.Tags {
			if t == r.Value || globMatch(r.Value, t, false) {
				return true
			}
		}
	case "folder":
		return f.Folder != "" && (strings.EqualFold(f.Folder, r.Value) || globMatch(strings.ToLower(r.Value), strings.ToLower(f.Folder), false))
	case "connection":
		return strconv.Itoa(f.ID) == r.Value
	case "host":
		return globMatch(strings.ToLower(r.Value), strings.ToLower(f.Host), false)
	}
	return false
}

// aiAllowedModes returns the modes allowed for a connection (most restrictive wins) and
// the rules that limited them.
func aiAllowedModes(f aiConnFacts) ([]string, []string) {
	return aiAllowedModesFrom(getSetting("ai_modes"), f)
}

// aiModesFor returns the modes allowed for a connection to a transport: the panel uses
// ai_modes, MCP clients ai_mcp_modes; the mode rules narrow both. While they cannot be read no
// mode is allowed.
func aiModesFor(transport string, userID, connID int) []string {
	out, err := readAIModes(transport, userID, connID)
	if err != nil {
		logLine("ai: the modes for connection #%d could not be read: %v", connID, err)
	}
	return out
}

func readAIModes(transport string, userID, connID int) ([]string, error) {
	p, own := aiProfileFor(userID)
	if p.ID == aiProfileUnknown {
		return nil, errDatabaseDown{errors.New("the AI profile of the account could not be read")}
	}
	facts, err := aiFactsOf(connID)
	if err != nil {
		return nil, err
	}
	out, _ := aiAllowedModesFrom(aiProfileModes(transport, p, own), facts)
	return out, nil
}

func aiAllowedModesFrom(base string, f aiConnFacts) ([]string, []string) {
	allowed, _ := normalizeModeList(base)
	set := map[string]bool{}
	for _, m := range allowed {
		set[m] = true
	}
	var why []string
	rules, _ := parseAIModeRules(getSetting("ai_mode_rules"))
	for _, r := range rules {
		if !r.matches(f) {
			continue
		}
		in := map[string]bool{}
		for _, m := range r.Modes {
			in[m] = true
		}
		for m := range set {
			if !in[m] {
				delete(set, m)
			}
		}
		why = append(why, r.Match+" "+r.Value+": "+strings.Join(r.Modes, ","))
	}
	var out []string
	for _, m := range aiModeOrder {
		if set[m] {
			out = append(out, m)
		}
	}
	return out, why
}

// aiDefaultMode picks the policy default when it is allowed, else the most restrictive.
func aiDefaultMode(allowed []string) string {
	if d := getSetting("ai_default_mode"); oneOf(d, allowed...) {
		return d
	}
	if len(allowed) > 0 {
		return allowed[0]
	}
	return ""
}

// aiUserAllowed reports whether the user may use the assistant at all.
func aiUserAllowed(userID int) (bool, string) {
	why, err := aiUserRefused(userID)
	if err != nil {
		logLine("ai: the access of user #%d could not be read: %v", userID, err)
		return false, databaseDownMessage
	}
	return why == "", why
}

// aiUserRefused says why the user may not use the assistant, "" when they may. An error means
// that WRM could not find out.
func aiUserRefused(userID int) (string, error) {
	if userID <= 0 {
		return "sign in to use the AI assistant", nil
	}
	if settingBool("ai_kill_switch") {
		return "the AI assistant is stopped by the administrator (kill switch)", nil
	}
	if lockdownActive() {
		return "WRM is in lockdown: AI is stopped", nil
	}
	v := getSetting("ai_assistant")
	if v == "off" {
		return "the AI assistant is turned off", nil
	}
	role, err := readUserRole(userID)
	if err != nil {
		return "", err
	}
	blocked, err := aiUserBlocked(userID)
	switch {
	case err != nil:
		return "", err
	case role == userRoleAuditor:
		return "security auditors cannot use the AI assistant", nil
	case !policyAllows(userID, v):
		return "the AI assistant is limited to " + policyLimitText(v), nil
	case blocked:
		return aiBlockedText, nil
	}
	return "", nil
}

// aiUserBlocked: an administrator turned AI off for the account.
func aiUserBlocked(userID int) (bool, error) {
	var blocked int
	err := db.QueryRow(`SELECT COALESCE(ai_blocked,0) FROM users WHERE id=?`, userID).Scan(&blocked)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return blocked == 1, err
}

func aiPersonalKeysAllowed(userID int) bool {
	return policyWhoAllows(userID, "ai_personal_keys")
}

func aiKindAllowed(kind string) bool {
	return oneOf(kind, splitPatterns(getSetting("ai_provider_kinds"))...)
}

// aiModelAllowed checks a model against the ai_models policy (glob patterns; empty = any).
func aiModelAllowed(model string) bool {
	pats := splitPatterns(getSetting("ai_models"))
	if len(pats) == 0 {
		return true
	}
	for _, p := range pats {
		if globMatch(p, model, false) {
			return true
		}
	}
	return false
}

// ─── automatic mode limits ───────────────────────────

type aiAutoLimits struct {
	Allow      []string  `json:"allow"`       // command patterns that may run without asking
	Deny       []string  `json:"deny"`        // command patterns that are refused
	PathAllow  []string  `json:"path_allow"`  // files that may be written without asking
	PathDeny   []string  `json:"path_deny"`   // files that are never written
	Minutes    int       `json:"minutes"`     // time limit
	MaxActions int       `json:"max_actions"` // 0 = up to the policy limit
	Until      time.Time `json:"until"`
	Used       int       `json:"used"`
	// UntilGrant (AI connections only): no time or action limit; automatic mode lasts as
	// long as the AI connection itself (Until is the connection's expiry).
	UntilGrant bool `json:"until_grant,omitempty"`
}

// fullAccess reports whether the session has full access: nothing is refused outright any
// more, but everything WRM would refuse needs the user's approval, every time, also in
// automatic mode. The administrator's switch ai_full_access turns it on; ai_full_access_mode
// says for whom: every AI session (all, the default), AI connections with the full_access
// scope (connection), or users who turned it on for themselves (user).
func (s *aiSession) fullAccess() bool {
	if p, ok := aiProfileFor(s.UserID); ok {
		// a profile decides: only profiles with full access, and only where the user chose it
		return p.Full && (aiProfileFullAccess(s) || s.Transport != "mcp" && aiUserFullAccess(s.UserID))
	}
	if !settingBool("ai_full_access") {
		return false
	}
	switch getSetting("ai_full_access_mode") {
	case "connection":
		return s.Transport == "mcp" && oneOf("full_access", s.Scopes...)
	case "user":
		return aiUserFullAccess(s.UserID)
	}
	return true
}

// aiBlockedStaysDenied: the administrator's blocked commands stay a hard block under full access.
func aiBlockedStaysDenied() bool { return getSetting("ai_full_access_blocked") == "deny" }

// aiUserFullAccess: the user's own full-access switch (Settings → AI connections).
func aiUserFullAccess(userID int) bool {
	var on int
	db.QueryRow(`SELECT ai_full_access FROM users WHERE id=?`, userID).Scan(&on)
	return on == 1
}

// aiFullAccessDecision turns a refusal into an approval under full access. A read-only
// session stays read-only (the user chose that mode) and the connection's scopes still apply.
// The administrator's own blocked commands (ai_blocked_commands, rule admin_pattern) stay
// refused when ai_full_access_blocked = deny.
func aiFullAccessDecision(dec aiDecision, mode string) aiDecision {
	if dec.Action != aiDeny || mode == aiModeReadOnly || oneOf(dec.Rule, "mode", "scope") || dec.Rule == "admin_pattern" && aiBlockedStaysDenied() || aiCoreDestructive(dec.Rule) {
		return dec
	}
	base := dec.BaseRule
	if base == "" {
		base = dec.Rule
	}
	return aiDecision{Action: aiApprove, Rule: "full_access", BaseRule: base, Reason: "⚠ FULL ACCESS: WRM normally refuses this (" + dec.Reason + "); it runs only if the user approves it"}
}

// aiCoreDestructive is the non-overridable core class: full access never turns these into
// approvals. Power is included when the administrator has not allowed power commands; the
// administrator's own blocked list stays controlled by ai_full_access_blocked.
func aiCoreDestructive(rule string) bool {
	switch rule {
	case "rm_root", "mv_root", "chmod_root", "mkfs", "partition", "dd_disk", "shred_disk", "fork_bomb",
		"isolate", "ssh_lockout", "kill_init", "audit_off", "crontab_r", "root_account", "protected_write",
		"pipe_shell", "wrm_recovery", "windows_recursive_delete", "nested":
		return true
	case "power":
		return getSetting("ai_allow_power") != "ask"
	}
	return false
}

// aiRuleIsDestructive reports whether a decision rule is one of the always-sensitive
// destructive classes (the administrator's own pattern list is handled separately by
// ai_full_access_blocked). These actions may only be approved in WRM's own UI, never by an
// MCP client answering its own elicitation question.
func aiRuleIsDestructive(rule string) bool {
	for _, r := range aiDestructiveRules {
		if r.ID == rule && rule != "admin_pattern" && !oneOf(rule, aiAskRules...) {
			return true
		}
	}
	return false
}

// aiPlanNeedsHuman reports whether an approval must be decided in WRM rather than in an MCP
// app: destructive rules, full-access approvals of them, and addon/host changes. Ordinary
// commands, file diffs and sensitive reads keep the app approval path.
func aiPlanNeedsHuman(pl *aiPlanned) bool {
	if pl == nil {
		return false
	}
	if pl.Host != nil {
		return true
	}
	rule := pl.BaseRule
	if rule == "" {
		rule = pl.Rule
	}
	if rule == "full_access" && pl.BaseRule == "" {
		return true
	}
	return aiRuleIsDestructive(rule)
}

// aiSensitiveReadsAsk reports whether reading a file that may hold secrets can be approved
// by the user (ai_sensitive_reads = ask) instead of being refused.
func aiSensitiveReadsAsk() bool { return getSetting("ai_sensitive_reads") != "deny" }

// allowsAll reports whether a pattern list allows every command or path ("*" or "**").
func allowsAll(pats []string) bool {
	for _, p := range pats {
		if p == "*" || p == "**" || p == "/**" {
			return true
		}
	}
	return false
}

func cleanPatternList(in []string, max int) ([]string, error) {
	var out []string
	for _, x := range in {
		x = strings.TrimSpace(x)
		if x == "" {
			continue
		}
		if len(x) > 300 {
			return nil, fmt.Errorf("pattern too long: %s…", x[:40])
		}
		out = append(out, x)
	}
	if len(out) > max {
		return nil, fmt.Errorf("at most %d patterns", max)
	}
	sort.Strings(out)
	return out, nil
}

// normalizeAutoLimits validates a user's opt-in against the policy limits.
func normalizeAutoLimits(a *aiAutoLimits) error {
	if a.Used < 0 {
		a.Used = 0
	}
	var err error
	if a.Allow, err = cleanPatternList(a.Allow, 100); err != nil {
		return err
	}
	if a.Deny, err = cleanPatternList(a.Deny, 100); err != nil {
		return err
	}
	if a.PathAllow, err = cleanPatternList(a.PathAllow, 100); err != nil {
		return err
	}
	if a.PathDeny, err = cleanPatternList(a.PathDeny, 100); err != nil {
		return err
	}
	if len(a.Allow) == 0 && len(a.PathAllow) == 0 {
		return fmt.Errorf("automatic mode needs at least one allowed command or path pattern")
	}
	for _, p := range a.PathAllow {
		if !strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "~/") {
			return fmt.Errorf("path patterns must be absolute: %s", p)
		}
	}
	// Continue a window that is still open instead of restarting it. A saved AI connection
	// stores Used/Until in mcp_tokens.auto_limits; a fresh opt-in has no Until yet.
	continuing := !a.Until.IsZero() && a.Until.After(time.Now()) && (a.UntilGrant || a.MaxActions > 0)
	if !continuing {
		a.Used = 0
	}
	if a.UntilGrant {
		if !settingBool("ai_auto_until_grant") {
			return fmt.Errorf("the policy does not allow automatic mode without a time limit")
		}
		// the caller sets Until to the AI connection's expiry
		a.Minutes, a.MaxActions = 0, 0
		if !continuing {
			a.Until = time.Time{}
		}
		return nil
	}
	maxMin := settingInt("ai_auto_max_minutes")
	if a.Minutes <= 0 || a.Minutes > maxMin {
		return fmt.Errorf("the time limit must be between 1 and %d minutes", maxMin)
	}
	maxAct := settingInt("ai_auto_max_actions")
	if a.MaxActions <= 0 || a.MaxActions > maxAct {
		a.MaxActions = maxAct
	}
	if !continuing {
		a.Until = time.Now().Add(time.Duration(a.Minutes) * time.Minute)
	}
	return nil
}

// active reports whether the limits still allow automatic actions (and why not).
func (a *aiAutoLimits) active(now time.Time) (bool, string) {
	if a == nil {
		return false, "automatic mode is off"
	}
	if a.UntilGrant {
		if !a.Until.IsZero() && now.After(a.Until) {
			return false, "the AI connection has expired"
		}
		return true, ""
	}
	if now.After(a.Until) {
		return false, "the automatic mode time limit is over"
	}
	if a.Used >= a.MaxActions {
		return false, "the automatic mode action limit is reached"
	}
	return true, ""
}

func matchAny(pats []string, s string, pathMode bool) string {
	for _, p := range pats {
		if globMatch(p, s, pathMode) {
			return p
		}
	}
	return ""
}

// ─── the decision ────────────────────────────────────

const (
	aiAllow   = "allow"
	aiApprove = "approve"
	aiDeny    = "deny"
)

// aiAction is one thing the assistant wants to do, as the engine sees it.
type aiAction struct {
	Tool    string // tool name
	Kind    string // read | command | write
	Command string // command (Kind command)
	Path    string // file (Kind read / write)
	// Git says why the git commands of the line are not read-only although they are written
	// like it: WRM found on the server that the repository names programs for git to run.
	Git string
	// NoShell says why WRM cannot judge the command: the server has no /bin/sh.
	NoShell string
	// Contacts says which addresses WRM itself would contact for a read (a chain test): that
	// needs the user, and a read-only session refuses it.
	Contacts string
}

type aiDecision struct {
	Action   string // allow | approve | deny
	Reason   string
	Rule     string // destructive rule id, or "readonly", "auto", "mode"
	BaseRule string // when full access turned a refusal into an approval: the rule that refused …
	ReadOnly bool
	Auto     bool // allowed by the automatic mode limits (counts as an action)
}

// aiEvaluate decides what happens to an action in a mode. home expands ~/ in paths.
func aiEvaluate(mode string, auto *aiAutoLimits, act aiAction, home string, now time.Time) aiDecision {
	switch act.Kind {
	case "read":
		if why := aiReadDenied(act.Path); why != "" {
			if aiSensitiveReadsAsk() {
				// the user may approve reading it once; secret-looking values are redacted
				return aiDecision{Action: aiApprove, Rule: "sensitive_read", Reason: act.Path + " may hold secrets (" + why + "): reading it needs the user's approval, and secret-looking values are redacted"}
			}
			return aiDecision{Action: aiDeny, Rule: "sensitive_path", Reason: act.Path + " is not readable by the assistant (" + why + ")"}
		}
		if act.Contacts != "" {
			if mode == aiModeReadOnly {
				return aiDecision{Action: aiDeny, Rule: "mode", Reason: "the session is read-only, and " + act.Contacts}
			}
			return aiDecision{Action: aiApprove, Rule: "ask", Reason: act.Contacts}
		}
		return aiDecision{Action: aiAllow, Rule: "readonly", ReadOnly: true}
	case "write":
		p := aiExpandHome(act.Path, home)
		if b := aiDestructivePath(p); b != nil {
			return aiDecision{Action: aiDeny, Rule: b.Rule, Reason: "blocked: " + b.Why}
		}
		switch mode {
		case aiModeReadOnly:
			return aiDecision{Action: aiDeny, Rule: "mode", Reason: "the session is read-only"}
		case aiModeAuto:
			if auto == nil {
				return aiDecision{Action: aiApprove, Rule: "ask"}
			}
			if m := matchAny(expandAll(auto.PathDeny, home), p, true); m != "" {
				return aiDecision{Action: aiDeny, Rule: "auto_deny", Reason: "the path matches the session's deny list (" + m + ")"}
			}
			if ok, why := auto.active(now); !ok {
				return aiDecision{Action: aiApprove, Rule: "auto_limit", Reason: why}
			}
			if m := matchAny(expandAll(auto.PathAllow, home), p, true); m != "" {
				return aiDecision{Action: aiAllow, Rule: "auto", Auto: true, Reason: "allowed by " + m}
			}
			return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "the path is not in the session's allow list"}
		}
		return aiDecision{Action: aiApprove, Rule: "ask"}
	}
	if shHidden(act.Command) {
		return aiDecision{Action: aiDeny, Rule: "hidden_characters", Reason: "blocked: the command has control characters, which hide what runs"}
	}
	if act.Kind == "powershell" {
		return aiEvaluatePS(mode, auto, act.Command, now)
	}
	// a command
	cmd := act.Command
	if b := aiDestructive(cmd); b != nil {
		if (b.Ask || b.Power) && mode == aiModeAuto {
			// an approval must not get around the deny lists of the session
			if d := aiEvaluateAuto(auto, cmd, home, now, classifyReadOnly(cmd)); d.Action == aiDeny {
				return d
			}
		}
		if b.Ask && mode != aiModeReadOnly {
			return aiDecision{Action: aiApprove, Rule: b.Rule, Reason: "⚠ " + b.Why + ": always needs the user's approval, never runs automatically"}
		}
		if b.Power && getSetting("ai_allow_power") == "ask" && mode != aiModeReadOnly {
			return aiDecision{Action: aiApprove, Rule: "power", Reason: "power command (" + b.Why + "): always needs an approval"}
		}
		return aiDecision{Action: aiDeny, Rule: b.Rule, Reason: "blocked: " + b.Why}
	}
	v := classifyReadOnly(cmd)
	if v.Git = act.Git; v.ReadOnly && v.Git != "" {
		v.ReadOnly, v.Reason = false, v.Git
	}
	if act.NoShell != "" {
		// the allow list and the read-only check read the line as sh does; only "*" still counts
		v.ReadOnly, v.Reason = false, act.NoShell
	}
	if v.ReadOnly {
		return aiDecision{Action: aiAllow, Rule: "readonly", ReadOnly: true}
	}
	switch mode {
	case aiModeReadOnly:
		return aiDecision{Action: aiDeny, Rule: "mode", Reason: "the session is read-only and the command is " + v.String()}
	case aiModeAuto:
		d := aiEvaluateAuto(auto, cmd, home, now, v)
		if act.NoShell != "" && d.Action == aiAllow && !allowsAll(auto.Allow) {
			d = aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: act.NoShell}
		}
		return d
	}
	return aiDecision{Action: aiApprove, Rule: "ask", Reason: v.Reason}
}

func aiEvaluateAuto(auto *aiAutoLimits, cmd, home string, now time.Time, v roVerdict) aiDecision {
	if auto == nil {
		return aiDecision{Action: aiApprove, Rule: "ask", Reason: v.Reason}
	}
	trimmed := strings.Join(strings.Fields(cmd), " ")
	if m := matchAny(auto.Deny, trimmed, false); m != "" {
		return aiDecision{Action: aiDeny, Rule: "auto_deny", Reason: "the command matches the session's deny list (" + m + ")"}
	}
	p := shParse(cmd)
	for _, s := range p.Segs {
		if m := matchAny(auto.Deny, s.text(), false); m != "" {
			return aiDecision{Action: aiDeny, Rule: "auto_deny", Reason: "the command matches the session's deny list (" + m + ")"}
		}
	}
	// also behind sudo, sh -c, timeout, "if …; then" and the like
	for _, c := range aiBlockedCandidates(cmd) {
		if m := matchAny(auto.Deny, c, false); m != "" {
			return aiDecision{Action: aiDeny, Rule: "auto_deny", Reason: "the command matches the session's deny list (" + m + ")"}
		}
	}
	if ok, why := auto.active(now); !ok {
		return aiDecision{Action: aiApprove, Rule: "auto_limit", Reason: why}
	}
	// "*" in the allow list means the user allowed every command: variables, chains, groups and
	// substitutions run too. The blocked commands, the deny lists and sensitive files still apply;
	// only a command WRM cannot parse at all still asks.
	all := allowsAll(auto.Allow)
	// brace expansion asks even with "*": cat /etc/shado{w,} names no sensitive file as written
	if p.Err != "" || p.Brace || (!all && (p.opaque() || p.Vars || p.Odd != "")) {
		return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "the command cannot be checked against the allow list (" + v.Reason + ")"}
	}
	st, stack := newROState(), newShDirStack()
	var dirs *shDirs
	pathDeny := expandAll(auto.PathDeny, home)
	// writes reports a target on the deny list, in every directory the line may be in.
	writes := func(in *shDirs, target string, whole bool) *aiDecision {
		// a pattern without a directory (*.env) means the name as it is written
		if m := matchAny(pathDeny, aiExpandHome(target, home), true); m != "" {
			return &aiDecision{Action: aiDeny, Rule: "auto_deny", Reason: "changes a path on the session's deny list (" + m + ")"}
		}
		for i, dir := range in.dirs {
			p := aiExpandHome(shInDir(dir, target), home)
			m := matchAny(pathDeny, p, true)
			for _, pat := range pathDeny { // rm -r and mv of a directory take what is below it along
				if m == "" && strings.HasPrefix(pat, strings.TrimSuffix(p, "/")+"/") && whole {
					m = pat
				}
			}
			if m != "" && i > 0 { // only when a cd before it failed
				return &aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "may change a path on the session's deny list (" + m + ")"}
			} else if m != "" {
				return &aiDecision{Action: aiDeny, Rule: "auto_deny", Reason: "changes a path on the session's deny list (" + m + ")"}
			}
		}
		if in.unknown && len(pathDeny) > 0 && shRelative(target) {
			return &aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "writes to " + target + " in a directory that WRM cannot tell from the command"}
		}
		return nil
	}
	segs := append([]shSegment(nil), p.Segs...)
	for i := range segs {
		segs[i] = segs[i].command()
	}
	moved := false
	for i, s := range segs {
		if i > 0 && len(segs[i-1].Words) > 0 && oneOf(segs[i-1].Words[0], "cd", "pushd", "popd") {
			moved = true
		}
		dirs = stack.enter(s)
		for _, r := range s.Redirs {
			if r.writes() && r.Target != "/dev/null" {
				t := aiExpandHome(r.Target, home)
				if d := writes(dirs, r.Target, false); d != nil {
					return *d
				}
				if !all && matchAny(expandAll(auto.PathAllow, home), t, true) == "" {
					return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "writes to " + r.Target + ", which is not in the allow list"}
				}
			}
		}
		// the command that writes may stand behind wrappers: sudo -n env -C /srv nice touch x
		if len(s.Words) > 0 && len(pathDeny) > 0 {
			places, more := shPathCommandsAt(s.Words)
			if first, _ := cmdName(s.Words[0]); oneOf(first, shTextCommands...) { // the rest is text
				if len(places) > 0 && places[0] == 0 {
					places = places[:1]
				} else {
					places = nil
				}
				more = false
			}
			for _, at := range places {
				name, _ := cmdName(s.Words[at])
				args := s.Words[at+1:]
				whole := name == "mv" || oneOf(name, "rm", "chmod", "chown", "chgrp") && hasRecursive(args)
				targets := aiWritePathOperands(name, args)
				for i, target := range targets {
					// the directory that mv moves something into stays as it is
					if d := writes(dirs.of(s.Words, at), target, whole && (name != "mv" || i < len(targets)-1)); d != nil {
						return *d
					}
				}
			}
			if more {
				return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "too many file commands in one command to check them against the session's deny list"}
			}
		}
		// cat < /etc/shadow: an input redirection reads its target like an argument does
		for _, r := range s.Redirs {
			if !r.writes() && strings.TrimLeft(r.Op, "0123456789") == "<" {
				if why := st.denied(aiExpandHome(r.Target, home)); why != "" {
					return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: r.Target + " is a sensitive file (" + why + ")"}
				}
			}
		}
		if len(s.Words) == 0 {
			continue
		}
		name, _ := cmdName(s.Words[0])
		if all {
			w := s.Words // ts=$(date) only sets a variable
			for len(w) > 0 && reAssignment.MatchString(w[0]) {
				w = w[1:]
			}
			if len(w) > 0 {
				// trap 'rm "$f"' EXIT: the text of a trap or alias is no name
				if n, _ := cmdName(strings.Fields(w[0] + " x")[0]); strings.ContainsAny(n, "$`") {
					return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "the name of the command is in a variable (" + truncateStr(w[0], 80) + ")"}
				}
			}
		}
		st.at(segs, i)
		stack.leave(s, st.sure)
		seg := s
		seg.Redirs = nil                                // checked above
		if why := st.hiddenSecrets(seg, 4); why != "" { // also a find that is harmless without the cat behind it
			return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "the command may read sensitive files (" + why + ")"}
		}
		if st.segment(seg).ReadOnly && !(all && shHoldsCommand(s.Words)) && (v.Git == "" || !isGit(s)) && len(s.Words) == len(p.Segs[i].Words) {
			continue
		}
		operands := aiPathOperands(name, s.Words[1:])
		if all := p.Segs[i].Words; len(all) > len(s.Words) { // trap 'cat /etc/shadow' EXIT
			first, _ := cmdName(all[0])
			operands = append(operands, aiPathOperands(first, all[1:])...)
		}
		for _, w := range operands {
			if why := st.operandDenied(w); why != "" {
				return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: w + " is a sensitive file (" + why + ")"}
			}
		}
		if line := strings.Join(p.Segs[i].Words, " "); matchAny(auto.Allow, line, false) == "" {
			return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "\"" + truncateStr(line, 80) + "\" is not in the session's allow list"}
		} else if moved && !all && shRunsFolder(s.Words, auto.Allow, line) && !oneOf(trimmed, auto.Allow...) {
			return aiDecision{Action: aiApprove, Rule: "auto_outside", Reason: "\"" + truncateStr(line, 80) + "\" runs what is in the current folder, and the line changes it: use a full path, such as make -C /srv/app build"}
		}
	}
	if all {
		return aiDecision{Action: aiAllow, Rule: "auto", Auto: true, Reason: "allowed: the session allows every command (*)"}
	}
	return aiDecision{Action: aiAllow, Rule: "auto", Auto: true, Reason: "allowed by the session's allow list"}
}

// shRunsFolder reports whether a command runs what it finds in the current folder: ./deploy.sh,
// or a tool whose file there says what to do. "make build" on the allow list means the folder
// the session starts in, not cd /tmp/x && make build.
func shRunsFolder(words, allow []string, line string) bool {
	words = behindWrappers(words)
	if len(words) == 0 {
		return false
	}
	name, args := words[0], words[1:]
	if strings.Contains(name, "/") && !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "~") {
		return true
	}
	if matchAny(allow, line+" --any other", false) != "" {
		return false // "docker *" allows every argument, so the folder changes nothing
	}
	for i, a := range args {
		opt, dir, attached := strings.Cut(a, "=")
		if oneOf(opt, "-C", "--directory", "--prefix", "--cwd", "--project-directory", "--project-dir") {
			if !attached && i+1 < len(args) {
				dir = args[i+1]
			}
			if strings.HasPrefix(dir, "/") {
				return false
			}
		}
	}
	name = strings.TrimRight(path.Base(name), "0123456789.")
	switch {
	case oneOf(name, "docker", "podman", "nerdctl"):
		return slices.ContainsFunc(args, func(a string) bool { return oneOf(a, "compose", "build", "buildx", "stack") })
	case name == "kubectl":
		return slices.ContainsFunc(args, func(a string) bool {
			return strings.HasPrefix(a, "-f") || strings.HasPrefix(a, "-k") || strings.HasPrefix(a, "--filename") || strings.HasPrefix(a, "--kustomize")
		})
	case oneOf(name, "bash", "sh", "dash", "zsh", "ksh", "python", "pypy", "node", "deno", "bun", "php", "ruby", "perl", "source", "", "java"):
		return slices.ContainsFunc(args, func(a string) bool {
			return !strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "/") && !strings.HasPrefix(a, "~")
		})
	}
	return oneOf(name, "make", "gmake", "ninja", "cmake", "meson", "npm", "npx", "yarn", "pnpm", "gulp", "grunt", "docker-compose", "podman-compose", "cargo", "go", "dotnet", "mvn", "mvnw",
		"gradle", "gradlew", "ant", "rake", "bundle", "composer", "just", "task", "tox", "poetry", "uv", "pytest", "ansible", "ansible-playbook", "terraform", "tofu", "helm", "skaffold", "vagrant", "git")
}

// behindWrappers leaves out sudo, timeout and the like, with their options.
func behindWrappers(words []string) []string {
	for len(words) > 0 {
		switch {
		case reAssignment.MatchString(words[0]):
			words = words[1:]
		case oneOf(path.Base(words[0]), "sudo", "doas", "env", "nohup", "nice", "ionice", "timeout", "time", "command", "exec", "stdbuf", "setsid", "xargs"):
			words = words[1:]
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || reDuration.MatchString(words[0])) {
				value := oneOf(words[0], "-u", "-g", "-s", "-k", "-c", "--user", "--group", "--signal")
				words = words[1:]
				if value && len(words) > 0 {
					words = words[1:]
				}
			}
		default:
			return words
		}
	}
	return nil
}

func aiExpandHome(p, home string) string {
	if home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
		return strings.TrimSuffix(home, "/") + strings.TrimPrefix(p, "~")
	}
	if strings.HasPrefix(p, "/") && !hasGlob(p) {
		return cleanRemotePath(p)
	}
	return p
}

func expandAll(pats []string, home string) []string {
	out := make([]string, 0, len(pats))
	for _, p := range pats {
		out = append(out, aiExpandHome(p, home))
	}
	return out
}

// userAllowed checks that the session's access is still given (live_access.go) and the user
// against the policy of its transport.
func (s *aiSession) userAllowed() (bool, string) {
	why, err := s.refusedWith(s.access.refusedNow())
	if err != nil {
		logLine("ai: the access of session #%d could not be read: %v", s.ID, err)
		return false, databaseDownMessage
	}
	return why == "", why
}

// stillAllowed is the same question about a session that is only open: when WRM cannot check, it
// stays and is asked again.
func (s *aiSession) stillAllowed() (bool, string) {
	why, err := s.access.refused()
	if err == nil {
		why, err = s.refusedWith(why)
	}
	return err != nil || why == "", why
}

// refusedWith adds the policies of the transport to a refusal of the access (why, "" = none).
func (s *aiSession) refusedWith(why string) (string, error) {
	if why != "" {
		return why, nil
	}
	if s.Transport != "mcp" {
		return aiUserRefused(s.UserID)
	}
	kind := ""
	if ocIsChild(s) {
		kind = "opencode"
	}
	if ok, why := mcpUserAllowedKind(s.UserID, kind); !ok {
		_, err := readUserRole(s.UserID) // refused only because nothing can be read?
		return why, err
	}
	if s.TokenID > 0 {
		g, err := loadGrant(s.TokenID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
		if err != nil || !g.active(time.Now()) {
			return "the AI connection was revoked or has expired", nil
		}
		if !g.hasConn(s.ConnID) || (s.grantPolicy != "" && s.grantPolicy != mcpPolicySignature(g)) {
			return "AI connection permissions changed; reopen the session with the same token", nil
		}
	}
	return "", nil
}

func aiAllowedFlag(userID int) bool {
	ok, _ := aiUserAllowed(userID)
	return ok
}
