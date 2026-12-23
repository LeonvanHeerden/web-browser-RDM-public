package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ─── ADDON PANELS: THE FILES OF THE SANDBOXED PAGE ───
//
// A panel runs in an iframe without allow-same-origin. For the browser it has an origin of its
// own, so it loads its style sheets, scripts, pictures and fonts like another web site would:
// without WRM's session cookie, and only if the answer allows other origins. Its page is
// therefore served below an address with a token, which relative links in the page keep:
//
//	/api/addon-panel/<user>.<sign-in session>.<signature>/<addon>/<file>
//
// The token opens the files of this one addon, which the panel can read anyway, and only while
// the sign-in session lives and the addon is enabled. Files at /api/addons/<addon>/asset/ stay
// for WRM's own pages, with the cookie.

const addonPanelPath = "/api/addon-panel/"

func addonPanelSignature(userID, sessionID int, key string) string {
	return signValue("addon-panel-v1", strconv.Itoa(userID), strconv.Itoa(sessionID), key)
}

// addonPanelRedirect sends the panel's iframe, which has the cookie, to the address with the token.
func addonPanelRedirect(w http.ResponseWriter, r *http.Request, userID int, key, rel string) {
	s, err := lookupSession(r)
	if err != nil {
		jsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	token := strconv.Itoa(userID) + "." + strconv.Itoa(s.ID) + "." + addonPanelSignature(userID, s.ID, key)
	u := url.URL{Path: addonPanelPath + token + "/" + key + "/" + rel, RawQuery: r.URL.RawQuery}
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func addonPanelFileHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, addonPanelPath), "/")
	key, rel, _ := strings.Cut(rest, "/")
	part := strings.SplitN(token, ".", 3)
	if len(part) != 3 {
		jsonError(w, "Not found", http.StatusNotFound)
		return
	}
	userID, _ := strconv.Atoi(part[0])
	sessionID, _ := strconv.Atoi(part[1])
	if !verifySigned(part[2], "addon-panel-v1", strconv.Itoa(userID), strconv.Itoa(sessionID), key) {
		jsonError(w, "Not found", http.StatusNotFound)
		return
	}
	// The session is not kept alive: a panel that loads its files again is not a person at work.
	if _, ok := signInSessionLive(userID, sessionID); !ok {
		jsonError(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	ref, ok := addonParseKey(key, userID)
	if !ok {
		jsonError(w, "Addon not found", http.StatusNotFound)
		return
	}
	h := w.Header()
	h.Set("Cross-Origin-Resource-Policy", "cross-origin")
	h.Set("Vary", "Origin")
	if r.Header.Get("Origin") == "null" { // module scripts and fonts are always CORS requests
		h.Set("Access-Control-Allow-Origin", "null")
	}
	addonAssetHandler(w, r, ref, rel)
}
