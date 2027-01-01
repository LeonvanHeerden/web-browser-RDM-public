package main

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
)

// ─── AI: PROFILES (ROLES FOR AI ACCESS) ──────────────
//
// An AI profile bundles the AI permissions of a user into one choice an administrator
// picks from a list instead of writing scope and mode lists by hand:
//
//   policy   – "By the AI policies": the global settings (ai_modes, ai_mcp_modes,
//              ai_mcp_scopes, ai_mcp_elicitation, full access settings), as before
//   observer – reads only: read-only mode, logs, read-only commands, storages and chains
//   rookie   – reads and changes with an approval of every change, never deletes
//              (deleting commands are refused, no storage_delete), no automatic mode
//   operator – everything except full access and addon management, automatic mode allowed
//   god      – every scope including full access and addon management; every change
//              still asks, approvals in the AI app (Claude …) when the client supports it
//
// A user's profile is users.ai_profile ('' = the default profile, setting
// ai_profile_default, which starts at "policy" so an upgrade changes nothing). A profile
// replaces the global mode and scope lists for that user; the per-connection mode rules,
// the kill switch, the user's AI switch, the security level and the destructive class
// still apply on top. Core destructive commands are never approved in the AI app
// (aiPlanNeedsHuman), whatever the profile.

const aiProfilePolicy = "policy"

// aiProfileUnknown is the profile of an account whose own one could not be read. It allows
// nothing: the default profile may allow more than the one an administrator chose.
const aiProfileUnknown = "unknown"

type aiProfile struct {
	ID       string   `json:"id"`
	Modes    []string `json:"modes"`
	Scopes   []string `json:"scopes"`
	NoDelete bool     `json:"no_delete"`
	Elicit   bool     `json:"approve_in_app"`
	Full     bool     `json:"full_access"`
}

var aiProfileOrder = []string{aiProfilePolicy, "observer", "rookie", "operator", "god"}

var aiBuiltinProfiles = map[string]aiProfile{
	"observer": {ID: "observer", Modes: []string{aiModeReadOnly},
		Scopes: []string{"read_logs", "run_readonly", "storage_read", "chains"}, Elicit: true},
	"rookie": {ID: "rookie", Modes: []string{aiModeReadOnly, aiModeAsk},
		Scopes:   []string{"read_logs", "run_readonly", "run_with_approval", "edit_file_with_approval", "transfer", "storage_read", "storage_write", "chains"},
		NoDelete: true, Elicit: true},
	"operator": {ID: "operator", Modes: []string{aiModeReadOnly, aiModeAsk, aiModeAuto},
		Scopes: []string{"read_logs", "run_readonly", "run_with_approval", "edit_file_with_approval", "transfer", "storage_read", "storage_write", "storage_delete", "chains", "addon_tools"},
		Elicit: true},
	"god": {ID: "god", Modes: []string{aiModeReadOnly, aiModeAsk, aiModeAuto},
		Scopes: strings.Split(mcpAllScopes, ","), Elicit: true, Full: true},
}

func validAIProfile(v string) bool { return oneOf(v, aiProfileOrder...) }

// aiProfileID is the profile that applies to a user: their own, else the default.
func aiProfileID(userID int) string {
	var p string
	if userID > 0 {
		err := db.QueryRow(`SELECT COALESCE(ai_profile,'') FROM users WHERE id=?`, userID).Scan(&p)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			logLine("ai: the profile of user #%d could not be read: %v", userID, err)
			return aiProfileUnknown
		}
	}
	if !validAIProfile(p) {
		p = getSetting("ai_profile_default")
	}
	if !validAIProfile(p) {
		p = aiProfilePolicy
	}
	return p
}

// aiProfileFor returns the user's effective profile, with the security level applied, and
// false when the user follows the global AI policies.
func aiProfileFor(userID int) (aiProfile, bool) {
	id := aiProfileID(userID)
	if id == aiProfileUnknown {
		return aiProfile{ID: id, NoDelete: true}, true
	}
	p, ok := aiBuiltinProfiles[id]
	if !ok {
		return aiProfile{ID: aiProfilePolicy}, false
	}
	return aiProfileCapped(p, securityLevel()), true
}

// aiProfileCapped narrows a profile to what the security level allows: Business and
// Enterprise keep their minimum for modes, full access and approvals in the AI app.
func aiProfileCapped(p aiProfile, level string) aiProfile {
	if need := levelNeed(level, "ai_mcp_modes"); need != "" {
		var m []string
		for _, x := range p.Modes {
			if oneOf(x, splitPatterns(need)...) {
				m = append(m, x)
			}
		}
		p.Modes = m
	}
	if levelNeed(level, "ai_full_access") == "0" {
		p.Full = false
	}
	if levelNeed(level, "ai_mcp_elicitation") == "0" {
		p.Elicit = false
	}
	var sc []string
	for _, s := range p.Scopes {
		if s != "full_access" || p.Full {
			sc = append(sc, s)
		}
	}
	p.Scopes = sc
	return p
}

// aiModesBase is the mode list the mode rules start from for a user and transport.
func aiModesBase(transport string, userID int) string {
	p, own := aiProfileFor(userID)
	return aiProfileModes(transport, p, own)
}

// aiProfileModes: the modes of the profile, or the global ones when the user has none (own).
func aiProfileModes(transport string, p aiProfile, own bool) string {
	if own {
		return strings.Join(p.Modes, ",")
	}
	if transport == "mcp" {
		return getSetting("ai_mcp_modes")
	}
	return getSetting("ai_modes")
}

// mcpAllowedScopesFor: the scopes a user may give an AI connection.
func mcpAllowedScopesFor(userID int) []string {
	p, own := aiProfileFor(userID)
	return aiProfileScopes(p, own, isAdminUser(userID))
}

func aiProfileScopes(p aiProfile, own, admin bool) []string {
	if !own {
		return mcpAllowedScopes()
	}
	var out []string
	for _, s := range p.Scopes {
		if s == "addons.manage" && !admin {
			continue
		}
		out = append(out, s)
	}
	return out
}

// mcpAllowedModesFor: the modes a user may give an AI connection.
func mcpAllowedModesFor(userID int) []string {
	l, _ := normalizeModeList(aiModesBase("mcp", userID))
	return l
}

// mcpElicitFor reports whether approvals (and the server picker) may be answered in the
// user's AI app through MCP elicitation.
func mcpElicitFor(userID int) bool {
	if p, ok := aiProfileFor(userID); ok {
		return p.Elicit
	}
	return settingBool("ai_mcp_elicitation")
}

// aiProfileFullAccess: a profile with full access gives it to AI connections that carry
// the full_access scope, without the global full-access switches.
func aiProfileFullAccess(s *aiSession) bool {
	p, ok := aiProfileFor(s.UserID)
	return ok && p.Full && s.Transport == "mcp" && oneOf("full_access", s.Scopes...)
}

// aiProfileNoDelete reports whether the user's profile refuses deleting commands.
func aiProfileNoDelete(userID int) bool {
	p, ok := aiProfileFor(userID)
	return ok && p.NoDelete
}

// reAIDelete finds commands that delete something. It errs on the side of refusing: a
// profile without delete rights would rather ask a person than lose data.
var reAIDelete = regexp.MustCompile(`(?i)(^|[\s;&|(/\\` + "`" + `]|\$\()` +
	`(rm|rmdir|unlink|shred|wipefs|truncate|userdel|groupdel|deluser|delgroup|dropdb|del|erase|rd|ri|remove-\w+|clear-content|clear-recyclebin)(\.exe)?($|[\s;&|)])` +
	`|\s-delete\b|\s--delete\b|\bgit\s+(clean|rm|branch\s+-[dD]|push\s+\S+\s+:|push\s+.*--delete)` +
	`|\b(docker|podman|nerdctl)\s+(\w+\s+)?(rm|rmi|prune)\b|\bkubectl\s+delete\b|\bhelm\s+(uninstall|delete)\b` +
	`|\b(apt|apt-get|dnf|yum|zypper|apk|snap|flatpak|pip3?|npm)\s+(-\S+\s+)*(remove|purge|autoremove|erase|uninstall|del)\b|\bpacman\s+-R` +
	`|\bdrop\s+(table|database|schema|user|index|view)\b|\bdelete\s+from\b|\btruncate\s+table\b` +
	`|\bsystemctl\s+(\S+\s+)*(disable|mask)\b|\bcrontab\s+-r\b|\bfind\b.*\s-exec\s+rm\b`)

// aiCommandDeletes reports whether a shell or PowerShell command deletes something.
func aiCommandDeletes(cmd string) bool {
	if reAIDelete.MatchString(cmd) {
		return true
	}
	// The same words without quotes, and behind options of the program: kubectl -n prod delete.
	for _, s := range shParse(cmd).Segs {
		if reAIDelete.MatchString(strings.Join(s.Words, " ")) {
			return true
		}
		if aiVerbDeletes(s.Words) {
			return true
		}
	}
	return false
}

// aiVerbs are the programs whose subcommand deletes: the verbs, groups of subcommands that a
// verb follows, and the options before them that take the next word as their value.
var aiVerbs = map[string]struct{ verbs, groups, values string }{
	"git":     {"clean rm", "", "-C -c --git-dir --work-tree --namespace --exec-path"},
	"kubectl": {"delete", "", "-n --namespace --context --cluster --user -s --server --kubeconfig --token --as --request-timeout -v"},
	"helm":    {"uninstall delete un del", "", "-n --namespace --kube-context --kubeconfig --kube-apiserver --kube-token"},
	"docker":  {"rm rmi prune remove down", aiDockerGroups, aiDockerValues},
	"podman":  {"rm rmi prune remove down", aiDockerGroups, aiDockerValues},
	"nerdctl": {"rm rmi prune remove down", aiDockerGroups, aiDockerValues},
}

const (
	aiDockerGroups = "container image volume network system builder buildx compose stack service secret config context plugin pod machine manifest node swarm"
	aiDockerValues = "-H --host -c --context -l --log-level --config --tlscacert --tlscert --tlskey -n --namespace -f --file -p --project-name --project-directory --profile --env-file --url --connection --root"
)

// aiVerbDeletes finds the subcommand behind the options of a program: kubectl -n prod delete.
func aiVerbDeletes(words []string) bool {
	for i, w := range words {
		prog, ok := aiVerbs[strings.TrimSuffix(strings.ToLower(path.Base(w)), ".exe")]
		if !ok {
			continue
		}
		rest := words[i+1:]
		for k := 0; k < len(rest); k++ {
			switch {
			case strings.HasPrefix(rest[k], "-"):
				if oneOf(rest[k], strings.Fields(prog.values)...) {
					k++
				}
			case oneOf(rest[k], strings.Fields(prog.verbs)...):
				return true
			case oneOf(rest[k], "branch", "push") && prog.groups == "" && strings.Contains(prog.verbs, "clean"):
				return slices.ContainsFunc(rest[k+1:], func(a string) bool {
					return oneOf(a, "-d", "-D", "--delete") || strings.HasPrefix(a, ":") && len(a) > 1
				})
			case !oneOf(rest[k], strings.Fields(prog.groups)...):
				return false
			}
		}
		return false
	}
	return false
}

// aiProfileDecision applies the profile's delete rule to a command decision.
func aiProfileDecision(userID int, act aiAction, dec aiDecision) aiDecision {
	if dec.Action == aiDeny || dec.ReadOnly || (act.Kind != "command" && act.Kind != "powershell") {
		return dec
	}
	if aiProfileNoDelete(userID) && aiCommandDeletes(act.Command) {
		return aiDecision{Action: aiDeny, Rule: "profile_no_delete",
			Reason: "your AI profile (AI rookie) may not delete: the command removes something. Ask a person with a stronger AI profile, or run it yourself in a terminal"}
	}
	return dec
}

// aiProfilesView describes the profiles for the browser.
func aiProfilesView() []map[string]interface{} {
	out := []map[string]interface{}{}
	level := securityLevel()
	for _, id := range aiProfileOrder {
		if id == aiProfilePolicy {
			l, _ := normalizeModeList(getSetting("ai_mcp_modes"))
			out = append(out, map[string]interface{}{"id": id, "modes": l, "scopes": mcpAllowedScopes(),
				"approve_in_app": settingBool("ai_mcp_elicitation"), "no_delete": false, "full_access": settingBool("ai_full_access")})
			continue
		}
		p := aiProfileCapped(aiBuiltinProfiles[id], level)
		out = append(out, map[string]interface{}{"id": id, "modes": p.Modes, "scopes": p.Scopes,
			"approve_in_app": p.Elicit, "no_delete": p.NoDelete, "full_access": p.Full})
	}
	return out
}

// aiProfilesHandler: GET /api/ai/profiles – the profiles and the caller's own.
func aiProfilesHandler(w http.ResponseWriter, r *http.Request, userID int) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", 405)
		return
	}
	jsonOK(w, map[string]interface{}{"profiles": aiProfilesView(), "mine": aiProfileID(userID),
		"default": getSetting("ai_profile_default"), "level": securityLevel()})
}

// mcpRevokeOutsideProfile revokes the user's AI connections whose mode or scopes the
// user's (new) profile no longer allows. It returns how many were revoked. A profile or role that
// cannot be read revokes nothing: the janitor asks again.
func mcpRevokeOutsideProfile(r *http.Request, userID, byID int) int {
	p, own := aiProfileFor(userID)
	role, err := readUserRole(userID)
	if err != nil || p.ID == aiProfileUnknown {
		return 0
	}
	var ids []int64
	modes, _ := normalizeModeList(aiProfileModes("mcp", p, own))
	scopes := aiProfileScopes(p, own, role == userRoleAdmin)
	err = eachRow(`SELECT `+mcpGrantCols+` FROM mcp_tokens WHERE user_id=? AND revoked_at=''`, func(rows rowScanner) error {
		g, err := scanGrant(rows)
		if err != nil || g.Kind == "opencode" {
			return err
		}
		bad := !oneOf(g.Mode, modes...)
		for _, s := range g.Scopes {
			if !oneOf(s, scopes...) {
				bad = true
			}
		}
		if bad {
			ids = append(ids, g.ID)
		}
		return nil
	}, userID)
	if err != nil { // those that were read are revoked, the janitor finds the rest
		logLine("ai: the AI connections of user #%d could not be read: %v", userID, err)
	}
	n := 0
	for _, id := range ids {
		if done, _ := mcpRevoke(r, id, byID, "the AI profile of the account changed"); done { // else the janitor tries again
			n++
		}
	}
	return n
}

// approvalLink opens only this approval in WRM (?approval=<id>), for the AI app, the
// operating-system notification and the deferred tool result.
func (s *aiSession) approvalLink(id string) string {
	if s.LinkBase == "" || id == "" {
		return ""
	}
	return s.LinkBase + "/?approval=" + url.QueryEscape(id)
}

func (s *aiSession) approvalLinkText(id string) string {
	if l := s.approvalLink(id); l != "" {
		return " Give the user this link, which opens only this request in WRM with Approve / Deny: " + l + " ."
	}
	return ""
}

// mcpRevokeOutsideProfiles (janitor): AI connections of users with a profile that no longer
// fits it, for example after the default profile or the security level changed.
func mcpRevokeOutsideProfiles() {
	var users []int
	if err := eachRow(`SELECT DISTINCT user_id FROM mcp_tokens WHERE revoked_at='' AND kind<>'opencode'`, func(sc rowScanner) error {
		var id int
		err := sc.Scan(&id)
		users = append(users, id)
		return err
	}); err != nil {
		logLine("ai: the AI connections could not be read: %v", err)
		return
	}
	for _, id := range users {
		if aiProfileID(id) != aiProfilePolicy {
			mcpRevokeOutsideProfile(nil, id, 0)
		}
	}
}
