package main

import (
	"log"
	"os"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
)

// ─── WRM_* VARIABLES THAT NOTHING READS ──────────────
//
// A wrong value of a setting is reported at the start, a misspelled name was not: the policy
// somebody thinks they turned on stays off. TestV1458EnvNames compares this list with the
// sources and the documentation, so a new variable has to be added here.

// wrmEnvNames are the variables that are neither a setting (settingSpecs) nor one of the key
// store (keystoreEnvNames).
var wrmEnvNames = strings.Fields(`
	WRM_ALLOWED_ORIGINS WRM_ALLOW_ANY_ORIGIN WRM_APPIMAGE WRM_BITWARDEN_CLI WRM_BITWARDEN_NPM_REGISTRY
	WRM_DB_INSECURE WRM_INITIAL_SECURITY_LEVEL WRM_LOCKDOWN WRM_NODE WRM_NODE_ADDRESS WRM_NODE_LISTEN
	WRM_MEDIUM_CONTAINER_IMAGE WRM_MEDIUM_DOCKER WRM_MEDIUM_KEY WRM_MEDIUM_PYTHON WRM_MEDIUM_RUNTIME
	WRM_MEDIUM_SSH_AUTH_SOCK WRM_MEDIUM_TOOL WRM_NO_SERVICE_PROMPT WRM_RECORDINGS_DIR WRM_SERVICE_ENV_FILE
	WRM_SWITCHED_FROM WRM_TRUSTED_PROXIES WRM_TRUST_PROXY WRM_VERSION_PROBE
	WRM_OPENCODE_KEY WRM_OPENCODE_MCP_TOKEN WRM_BW_PASSWORD
	WRM_ADDON_CHAINS WRM_GITLAB_TOKEN WRM_RELAY_KEY WRM_RELEASE_SIGNING_KEY WRM_WRITE_HELP_INDEX WRM_WRITE_PLUGIN_MCPB
	WRM_MCP_CA_FILE WRM_MCP_CONFIG WRM_MCP_CONNECT_WAIT_MS WRM_MCP_INIT_TIMEOUT_MS WRM_MCP_INIT_TRIES
	WRM_MCP_NOTIFY WRM_MCP_NO_BROWSER WRM_MCP_RECONNECT_MS WRM_MCP_TOKEN WRM_MCP_URL
	WRM_URL WRM_TOKEN WRM_USER WRM_PASS WRM_SHOTS`)

var wrmEnvPrefixes = []string{"WRM_ADDON_SECRET_", "WRM_MEDIUM_ENV_", "WRM_TEST_"}

// wrmEnvOfKubernetes: Kubernetes and old Docker links set these for a service called wrm-….
var wrmEnvOfKubernetes = regexp.MustCompile(`_SERVICE_(HOST|PORT(_[A-Z0-9_]+)?)$|_PORT(_[0-9]+_(TCP|UDP|SCTP)(_(PROTO|PORT|ADDR))?)?$`)

func wrmEnvKnown(name, value string) bool {
	if slices.Contains(wrmEnvNames, name) || slices.Contains(keystoreEnvNames, name) || hasAnyPrefix(name, wrmEnvPrefixes) {
		return true
	}
	if _, ok := settingSpecFor(strings.ToLower(strings.TrimPrefix(name, "WRM_"))); ok {
		return true
	}
	return wrmEnvOfKubernetes.MatchString(name) && (strings.Contains(value, "://") || !strings.HasSuffix(name, "_PORT") || strings.HasSuffix(name, "_SERVICE_PORT"))
}

// unknownEnvNames lists the WRM_* variables with a value that nothing in WRM reads.
func unknownEnvNames(environ []string) []string {
	var out []string
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		if runtime.GOOS == "windows" { // there the case of a name does not matter
			name = strings.ToUpper(name)
		}
		if strings.HasPrefix(name, "WRM_") && value != "" && !wrmEnvKnown(name, value) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func warnUnknownEnv() {
	if names := unknownEnvNames(os.Environ()); len(names) > 0 {
		log.Printf("WARNING: WRM %s does not know these environment variables, they have no effect (misspelled, or of another version?): %s", AppVersion, strings.Join(names, ", "))
	}
}
