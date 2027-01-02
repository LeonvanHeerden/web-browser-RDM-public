package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ─── APPLICATION SETTINGS (admin policies) ───────────
//
// Settings live in the app_settings table and are edited in Admin panel → Policies.
// Every setting can also be forced with an environment variable WRM_<KEY IN UPPER CASE>
// (e.g. WRM_REGISTRATION=open). A setting forced by the environment is shown as locked
// in the admin panel and cannot be changed there — useful for configuration management.
// Some settings also accept a shorter alias (e.g. AUDIT_ENABLED).

type settingSpec struct {
	Key     string   `json:"key"`
	Default string   `json:"default"`
	Kind    string   `json:"kind"` // bool | int | enum | string | json
	Enum    []string `json:"enum,omitempty"`
	Min     int      `json:"min,omitempty"`
	Max     int      `json:"max,omitempty"`
	Restart bool     `json:"-"`
	Alias   string   `json:"-"` // additional environment variable name
}

var settingSpecs = []settingSpec{
	// Accounts & sign-in
	{Key: "security_level", Default: "home", Kind: "enum", Enum: securityLevels},
	{Key: "registration", Default: "closed", Kind: "enum", Enum: []string{"closed", "open"}},
	{Key: "require_https", Default: "0", Kind: "bool"},
	{Key: "hsts", Default: "1", Kind: "bool"},
	// Access model (v14.46.0, security plan P5). Empty install_profile means
	// "infer from LISTEN_ADDR" for existing installations; access_mode=any keeps
	// the previous behaviour.
	{Key: "install_profile", Default: "", Kind: "enum", Enum: []string{"personal", "server"}},
	{Key: "share_listen_addr", Default: "", Kind: "string", Restart: true},
	{Key: "access_mode", Default: "any", Kind: "enum", Enum: []string{"any", "allowlist", "proxy"}},
	{Key: "access_allow_cidrs", Default: "", Kind: "string"},
	{Key: "cf_access_team_domain", Default: "", Kind: "string"},
	{Key: "cf_access_aud", Default: "", Kind: "string"},
	{Key: "cf_access_email_login", Default: "0", Kind: "bool"},
	{Key: "require_2fa", Default: "off", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "require_step_up", Default: "0", Kind: "bool"},
	// Passkeys (passkeys.go, v14.63.0)
	{Key: "passkeys", Default: "1", Kind: "bool"},
	{Key: "passkey_login", Default: "passwordless", Kind: "enum", Enum: []string{"passwordless", "second_factor", "off"}},
	{Key: "passkey_synced", Default: "1", Kind: "bool"},
	{Key: "step_up_minutes", Default: "10", Kind: "int", Min: 1, Max: 240},
	// Just-in-time access for people (v14.47.0, plan A1): off by default, so an upgrade changes nothing.
	{Key: "jit_enabled", Default: "0", Kind: "bool"},
	{Key: "jit_max_minutes", Default: "480", Kind: "int", Min: 15, Max: 1440},
	{Key: "jit_default_minutes", Default: "60", Kind: "int", Min: 1, Max: 1440},
	{Key: "jit_require_reason", Default: "1", Kind: "bool"},
	// Stored sudo passwords (sudo_grant.go). Off: no account can store or use one.
	{Key: "sudo_enabled", Default: "1", Kind: "bool"},
	// WRM as SSH certificate authority (v14.48.0, ssh_ca.go). Off by default: no
	// existing login changes until a CA key is created and a connection chooses WRM_CA.
	{Key: "ssh_ca_enabled", Default: "0", Kind: "bool"},
	{Key: "ssh_ca_ttl_seconds", Default: "300", Kind: "int", Min: 60, Max: 3600},
	{Key: "ssh_ca_principals", Default: "{conn_user}", Kind: "string"},
	{Key: "ssh_ca_source_address", Default: "", Kind: "string"},
	{Key: "ssh_ca_users", Default: "admins", Kind: "enum", Enum: []string{"admins", "all"}},
	{Key: "ssh_ca_user_principals", Default: "", Kind: "string"},
	// Screen lock (lock.go, v13.7)
	{Key: "screen_lock_mode", Default: "server", Kind: "enum", Enum: []string{"browser", "remember", "server"}},
	{Key: "screen_lock_max_minutes", Default: "0", Kind: "int", Min: 0, Max: 1440},
	{Key: "screen_lock_pin", Default: "1", Kind: "bool"},
	{Key: "screen_lock_max_failures", Default: "0", Kind: "int", Min: 0, Max: 100},
	// Appearance (static/appearance.js, v13.7): the theme new users start with and whether
	// users may add their own CSS to their own interface.
	{Key: "appearance_default_theme", Default: "graphite", Kind: "string"},
	{Key: "appearance_custom_css", Default: "1", Kind: "bool"},
	// v14.11.8 (appearance_themes.go): one colour theme for everyone, and themes the
	// administrator publishes from Settings → Appearance.
	{Key: "appearance_lock", Default: "0", Kind: "bool"},
	{Key: "ui_mode_lock", Default: "0", Kind: "bool"},
	{Key: "appearance_shared_themes", Default: "[]", Kind: "json"},
	{Key: "break_glass_ips", Default: "", Kind: "string"},
	{Key: "local_login", Default: "all", Kind: "enum", Enum: []string{"all", "break_glass"}},
	{Key: "oidc_revalidate_minutes", Default: "60", Kind: "int", Min: 5, Max: 1440},
	{Key: "oidc_unverified_hours", Default: "12", Kind: "int", Min: 1, Max: 720},
	{Key: "ldap_sync_minutes", Default: "15", Kind: "int", Min: 5, Max: 1440},
	// Security alerts (alerts.go)
	{Key: "alert_failed_signins", Default: "10", Kind: "int", Min: 0, Max: 1000},
	{Key: "alert_failed_signins_minutes", Default: "10", Kind: "int", Min: 1, Max: 1440},
	{Key: "alert_break_glass", Default: "1", Kind: "bool"},
	{Key: "alert_new_admin", Default: "1", Kind: "bool"},
	{Key: "alert_secret_reveal", Default: "1", Kind: "bool"},
	{Key: "alert_ai_full_access", Default: "1", Kind: "bool"},
	{Key: "alert_audit_off", Default: "1", Kind: "bool"},
	{Key: "alert_cli_reset", Default: "1", Kind: "bool"},
	{Key: "mail_security_notices", Default: "1", Kind: "bool"},
	{Key: "user_email_self", Default: "1", Kind: "bool"},
	{Key: "password_reset_mail", Default: "all", Kind: "enum", Enum: []string{"all", "users", "off"}},
	{Key: "registration_verify_email", Default: "1", Kind: "bool"},
	{Key: "cli_password_reset", Default: "alert", Kind: "enum", Enum: []string{"alert", "stopped", "confirm"}},
	{Key: "password_min_length", Default: "8", Kind: "int", Min: 6, Max: 128},
	{Key: "session_idle_hours", Default: "168", Kind: "int", Min: 1, Max: 8760},
	{Key: "session_max_days", Default: "30", Kind: "int", Min: 1, Max: 365},
	{Key: "login_max_failures", Default: "10", Kind: "int", Min: 3, Max: 100},
	// Connections
	{Key: "allow_server_keys", Default: "0", Kind: "bool"},
	{Key: "host_key_policy", Default: "tofu", Kind: "enum", Enum: []string{"tofu", "strict", "off"}},
	{Key: "max_upload_mb", Default: "0", Kind: "int", Min: 0, Max: 1048576},
	{Key: "allow_secret_export", Default: "1", Kind: "bool"},
	// Sharing & collaboration
	{Key: "allow_link_shares", Default: "1", Kind: "bool"},
	{Key: "link_share_max_days", Default: "0", Kind: "int", Min: 0, Max: 3650},
	{Key: "chat_file_max_mb", Default: "5", Kind: "int", Min: 0, Max: 25},
	{Key: "voice_enabled", Default: "1", Kind: "bool"},
	{Key: "voice_max_participants", Default: "12", Kind: "int", Min: 2, Max: 50},
	{Key: "ice_servers", Default: `[{"urls":["stun:stun.l.google.com:19302","stun:stun.cloudflare.com:3478"]}]`, Kind: "json"},
	{Key: "turn_enabled", Default: "1", Kind: "bool", Restart: true},
	{Key: "turn_bind", Default: "127.0.0.1", Kind: "string", Restart: true},
	{Key: "turn_port", Default: "3478", Kind: "int", Min: 1, Max: 65535, Restart: true},
	{Key: "turn_public_ip", Default: "", Kind: "string", Restart: true},
	{Key: "turn_host", Default: "", Kind: "string"},
	{Key: "turn_relay_ports", Default: "49152-65535", Kind: "string", Restart: true},
	{Key: "turn_allow_private", Default: "0", Kind: "bool", Restart: true},
	// SSH tunnels (port forwarding)
	{Key: "tunnels_enabled", Default: "1", Kind: "bool", Alias: "TUNNELS_ENABLED"},
	{Key: "tunnel_users", Default: "all", Kind: "enum", Enum: []string{"all", "admins"}},
	{Key: "tunnel_bind_any", Default: "0", Kind: "bool"},
	{Key: "tunnel_remote_forward", Default: "off", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "tunnel_idle_minutes", Default: "0", Kind: "int", Min: 0, Max: 10080},
	// Terminal content security (v14.24.0): remote output is untrusted.
	{Key: "terminal_clipboard_write", Default: "0", Kind: "bool"}, // OSC 52 clipboard writes
	{Key: "terminal_links", Default: "confirm", Kind: "enum", Enum: []string{"off", "confirm", "open"}},
	{Key: "terminal_inline_images", Default: "0", Kind: "bool"},
	// Terminal productivity
	{Key: "broadcast_enabled", Default: "1", Kind: "bool", Alias: "BROADCAST_ENABLED"},
	// Remote desktop (RDP / VNC / Telnet through guacd)
	{Key: "desktop_enabled", Default: "1", Kind: "bool", Alias: "REMOTE_DESKTOP_ENABLED"},
	// Each connection has its own switch as well (desktop_sandbox.go).
	{Key: "desktop_clipboard", Default: "0", Kind: "bool"},
	{Key: "desktop_file_transfer", Default: "0", Kind: "bool"}, // RDP drive and printer, browser <-> desktop file streams
	{Key: "guacd_address", Default: "127.0.0.1:4822", Kind: "string", Alias: "GUACD_ADDRESS"},
	{Key: "guacd_auto", Default: "1", Kind: "bool"},
	{Key: "desktop_tunnel_bind", Default: "127.0.0.1", Kind: "string"},
	// Out-of-band management (BMC) and serial ports
	{Key: "bmc_enabled", Default: "1", Kind: "bool", Alias: "BMC_ENABLED"},
	{Key: "serial_ports", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	// Network tools (port check, ping, traceroute, DNS, HTTP/TLS)
	{Key: "network_tools", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	// Saved proxies (SOCKS / HTTP CONNECT): who may define them (everybody may use shared ones)
	{Key: "proxies", Default: "all", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	// Live up/down status of connections
	{Key: "status_enabled", Default: "1", Kind: "bool", Alias: "STATUS_ENABLED"},
	{Key: "status_interval_seconds", Default: "60", Kind: "int", Min: 15, Max: 3600},
	{Key: "status_jump_checks", Default: "0", Kind: "bool"},
	// Workboard: disk, CPU and RAM read over SSH for servers without a fresh Monitoring sample
	{Key: "workboard_ssh_metrics", Default: "1", Kind: "bool"},
	// Addons: who may install personal addons (visible only to themselves)
	{Key: "addon_personal", Default: "all", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	// Who may use addons that reach web sites through WRM (http capability).
	{Key: "addon_personal_max", Default: "25", Kind: "int", Min: 1, Max: 1000},
	{Key: "addon_personal_mb", Default: "256", Kind: "int", Min: 1, Max: 100000},
	{Key: "addon_http", Default: "all", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	// Addon apps (app.proxy): each instance on its own origin, a port from this range or
	// app-<instance>.<addon_app_domain> (wildcard DNS and certificate); idle transports close.
	{Key: "addon_servers", Default: "all", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "addon_app_ports", Default: "18780-18879", Kind: "string"},
	{Key: "addon_app_domain", Default: "", Kind: "string"},
	{Key: "addon_app_idle_minutes", Default: "30", Kind: "int", Min: 1, Max: 1440},
	// Local app addons: who may point an instance at this computer (127.0.0.1 of the WRM host),
	// and what WRM does with addon offers that installed software publishes here.
	{Key: "addon_app_local", Default: "admins", Kind: "enum", Enum: []string{"off", "admins"}},
	{Key: "addon_local_offers", Default: "ask", Kind: "enum", Enum: []string{"off", "ask", "auto"}},
	// Notifications (e-mail, chat and push channels)
	{Key: "notifications_enabled", Default: "1", Kind: "bool", Alias: "NOTIFICATIONS_ENABLED"},
	{Key: "notify_min_interval_seconds", Default: "60", Kind: "int", Min: 0, Max: 86400},
	// Git workspace (compare services on servers with GitLab / GitHub or offline bundles)
	{Key: "git_enabled", Default: "1", Kind: "bool", Alias: "GIT_ENABLED"},
	{Key: "git_checks", Default: "all", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_check_interval_minutes", Default: "60", Kind: "int", Min: 0, Max: 10080},
	{Key: "git_backup_words", Default: defaultBackupWords, Kind: "string"},
	{Key: "git_check_parallel", Default: "8", Kind: "int", Min: 1, Max: 64},
	{Key: "git_check_per_server", Default: "2", Kind: "int", Min: 1, Max: 8},
	{Key: "git_update", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_upgrade", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_rollback", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_restart", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_install", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_medium", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "medium_log_output", Default: "all", Kind: "enum", Enum: []string{"none", "admins", "all"}},
	// Medium native engine: who deploys, rolls back and releases locks; time limits of one step
	{Key: "medium_native", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "medium_command_timeout", Default: "300", Kind: "int", Min: 30, Max: 86400},
	{Key: "medium_default_engine", Default: "native", Kind: "enum", Enum: []string{"native", "original"}},
	{Key: "medium_build_user", Default: "", Kind: "string"},
	{Key: "medium_transfer_timeout", Default: "3600", Kind: "int", Min: 600, Max: 86400},
	{Key: "medium_docker_install", Default: "1", Kind: "bool"},
	{Key: "medium_host_ca", Default: "1", Kind: "bool"},
	{Key: "medium_ca_file", Default: "", Kind: "string"},
	{Key: "git_transfer", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_gitignore_mr", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "git_schedule_grace_minutes", Default: "30", Kind: "int", Min: 1, Max: 1440},
	// Updates: check the GitHub releases of update_repo daily; one-click self-update
	{Key: "update_check", Default: "1", Kind: "bool"},
	{Key: "update_repo", Default: defaultUpdateRepo, Kind: "string"},
	{Key: "update_proxy", Default: "", Kind: "string"},
	{Key: "update_signing_keys", Default: "", Kind: "string"},
	// Without a trusted release key a self-update is refused unless this is on (audited when used).
	{Key: "update_allow_unsigned", Default: "0", Kind: "bool"},
	{Key: "self_update", Default: "admins", Kind: "enum", Enum: []string{"off", "admins"}},
	{Key: "bitwarden", Default: "all", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "bitwarden_idle_minutes", Default: "15", Kind: "int", Min: 1, Max: 240},
	// AI assistant: who may use it, permission modes, providers, data handling, kill switch
	{Key: "ai_assistant", Default: "off", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "ai_help", Default: "assistant", Kind: "enum", Enum: []string{"off", "assistant", "admins", "all"}},
	{Key: "ai_kill_switch", Default: "0", Kind: "bool"},
	{Key: "ai_modes", Default: "read_only,ask", Kind: "string"},
	{Key: "ai_profile_default", Default: "policy", Kind: "enum", Enum: aiProfileOrder},
	{Key: "ai_default_mode", Default: "read_only", Kind: "enum", Enum: []string{"read_only", "ask"}},
	{Key: "ai_mode_rules", Default: "[]", Kind: "json"},
	{Key: "ai_personal_keys", Default: "off", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "ai_provider_kinds", Default: aiAllProviderKinds, Kind: "string"},
	{Key: "ai_models", Default: "", Kind: "string"},
	{Key: "ai_ollama_manage", Default: "0", Kind: "bool"},
	{Key: "ai_delegate", Default: "0", Kind: "bool"},
	{Key: "ai_delegate_provider", Default: "0", Kind: "int", Min: 0, Max: 2147483647},
	{Key: "ai_delegate_models", Default: "", Kind: "string"},
	{Key: "ai_delegate_max_kb", Default: "64", Kind: "int", Min: 1, Max: 1024},
	{Key: "ai_delegate_training", Default: "user", Kind: "enum", Enum: []string{"off", "user", "all"}},
	{Key: "ai_opencode", Default: "all", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "ai_opencode_version", Default: opencodeDefaultVersion, Kind: "string"},
	{Key: "ai_opencode_registry", Default: "https://registry.npmjs.org", Kind: "string"},
	{Key: "ai_opencode_path", Default: "", Kind: "string"},
	{Key: "ai_opencode_max_sessions", Default: "4", Kind: "int", Min: 1, Max: 50},
	{Key: "ai_opencode_sandbox", Default: "off", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "ai_opencode_sandbox_image", Default: opencodeSandboxDefaultImage, Kind: "string"},
	{Key: "ai_redact_output", Default: "1", Kind: "bool"},
	{Key: "ai_show_thinking", Default: "1", Kind: "bool"},
	{Key: "ai_auto_titles", Default: "1", Kind: "bool"},
	{Key: "ai_keep_saved_sessions", Default: "1", Kind: "bool"},
	{Key: "ai_share_notes", Default: "1", Kind: "bool"},
	{Key: "ai_windows", Default: "1", Kind: "bool"}, // AI and MCP on RDP connections with PowerShell remoting (WinRM)
	// WinRM only over HTTPS with a verified or pinned certificate (winrm.go); forced on Business and Enterprise
	{Key: "winrm_require_tls", Default: "0", Kind: "bool"},
	{Key: "ai_transcript_retention_days", Default: "90", Kind: "int", Min: 1, Max: 3650},
	{Key: "ai_approval_timeout_seconds", Default: "300", Kind: "int", Min: 30, Max: 3600},
	{Key: "ai_auto_max_minutes", Default: "60", Kind: "int", Min: 1, Max: 1440},
	{Key: "ai_auto_max_actions", Default: "50", Kind: "int", Min: 1, Max: 1000},
	{Key: "ai_auto_until_grant", Default: "0", Kind: "bool"},
	{Key: "ai_sensitive_reads", Default: "deny", Kind: "enum", Enum: []string{"ask", "deny"}},
	{Key: "ai_full_access", Default: "0", Kind: "bool"},
	{Key: "ai_full_access_mode", Default: "all", Kind: "enum", Enum: []string{"all", "connection", "user"}},
	{Key: "ai_full_access_blocked", Default: "deny", Kind: "enum", Enum: []string{"ask", "deny"}},
	{Key: "ai_allow_power", Default: "off", Kind: "enum", Enum: []string{"off", "ask"}},
	{Key: "ai_blocked_commands", Default: "", Kind: "string"},
	{Key: "ai_read_deny_paths", Default: "", Kind: "string"},
	{Key: "ai_provider_header_seconds", Default: "900", Kind: "int", Min: 30, Max: 7200},
	{Key: "ai_provider_request_seconds", Default: "3600", Kind: "int", Min: 60, Max: 14400},
	{Key: "ai_provider_stream_idle_seconds", Default: "600", Kind: "int", Min: 30, Max: 7200},
	{Key: "ai_command_timeout_seconds", Default: "60", Kind: "int", Min: 5, Max: 3600},
	{Key: "ai_output_max_kb", Default: "64", Kind: "int", Min: 4, Max: 1024},
	{Key: "ai_max_steps", Default: "25", Kind: "int", Min: 1, Max: 200},
	{Key: "ai_idle_minutes", Default: "60", Kind: "int", Min: 5, Max: 1440},
	// AI desktop apps (MCP)
	{Key: "ai_mcp_enabled", Default: "0", Kind: "bool"},
	{Key: "ai_mcp", Default: "admins", Kind: "enum", Enum: []string{"off", "admins", "all"}},
	{Key: "ai_mcp_scopes", Default: mcpDefaultScopes, Kind: "string"},
	{Key: "ai_mcp_modes", Default: "read_only,ask", Kind: "string"},
	{Key: "ai_mcp_token_hours", Default: "168", Kind: "int", Min: 1, Max: 8760},
	{Key: "ai_mcp_max_token_hours", Default: "720", Kind: "int", Min: 1, Max: 8760},
	{Key: "ai_mcp_oauth", Default: "1", Kind: "bool"},
	{Key: "ai_mcp_redirect_uris", Default: mcpDefaultRedirectURIs, Kind: "string"},
	{Key: "ai_mcp_allowed_origins", Default: "", Kind: "string"},
	{Key: "ai_mcp_public_url", Default: "", Kind: "string"},
	{Key: "ai_mcp_elicitation", Default: "0", Kind: "bool"},
	{Key: "ai_mcp_later_approval", Default: "run", Kind: "enum", Enum: []string{"run", "repeat"}},
	{Key: "ai_mcp_transfer_max_mb", Default: "100", Kind: "int", Min: 1, Max: 10240},
	{Key: "ai_mcp_max_connections", Default: "1000", Kind: "int", Min: 1, Max: 10000},
	// Audit & session recording
	{Key: "audit_enabled", Default: "1", Kind: "bool", Alias: "AUDIT_ENABLED"},
	{Key: "audit_retention_days", Default: "365", Kind: "int", Min: 7, Max: 3650},
	// Object storage (Storages): a section of its own with S3 endpoints.
	{Key: "storages_enabled", Default: "1", Kind: "bool"},
	{Key: "storage_edit_kb", Default: "2048", Kind: "int", Min: 1, Max: 8192},
	// Minutes between the background HeadBucket checks behind the list's status dots and the
	// storage.down/up alerts; 0 turns the background check off.
	{Key: "storage_check_minutes", Default: "15", Kind: "int", Min: 0, Max: 1440},
	// Protected backups (backup.go, v14.49.0): encrypted, immutable copies of the database in an
	// S3-compatible storage. Off by default; changed only in Admin → Backups.
	{Key: "backup_enabled", Default: "0", Kind: "bool"},
	{Key: "backup_storage_id", Default: "0", Kind: "int", Min: 0, Max: 2147483647},
	{Key: "backup_prefix", Default: "wrm-backups", Kind: "string"},
	{Key: "backup_interval_minutes", Default: "15", Kind: "int", Min: 5, Max: 1440},
	{Key: "backup_lock_days", Default: "30", Kind: "int", Min: 1, Max: 3650},
	{Key: "backup_recipients", Default: "", Kind: "string"},
	{Key: "backup_include_key", Default: "0", Kind: "bool"},
	// Shared file storage (file_storage.go): recordings and addon files encrypted in an
	// S3-compatible storage. The local disk is the default; changed only in Admin → File storage.
	{Key: "file_storage", Default: "local", Kind: "enum", Enum: []string{"local", "s3"}},
	{Key: "file_storage_id", Default: "0", Kind: "int", Min: 0, Max: 2147483647},
	{Key: "file_storage_prefix", Default: "wrm-files", Kind: "string"},
	// Chains: live monitoring of a service chain; the interval is the default for a chain without one.
	{Key: "chains_enabled", Default: "1", Kind: "bool"},
	{Key: "chain_interval_s", Default: "30", Kind: "int", Min: 15, Max: 3600},
	// A chain's storage checks ask the bucket at most this often (HEAD, or one LIST for a prefix);
	// in between the last answer is reused. 0 asks on every poll.
	{Key: "chain_storage_check_s", Default: "300", Kind: "int", Min: 0, Max: 86400},
	// Outbound targets for Git sources, NetBox, AI providers and OIDC (security.go). With
	// public_only, private and loopback addresses are refused unless listed in
	// egress_allow_hosts (names, addresses or CIDR blocks, comma separated).
	{Key: "egress_policy", Default: "allow_private", Kind: "enum", Enum: []string{"allow_private", "public_only"}},
	{Key: "egress_allow_hosts", Default: "", Kind: "string"},
	// File edit history (file_edits.go, v13.14.0): diffs of files saved from the editor or written by the AI
	{Key: "file_edit_history", Default: "1", Kind: "bool"},
	{Key: "file_edit_max_kb", Default: "1024", Kind: "int", Min: 16, Max: 10240},
	{Key: "session_recording", Default: "1", Kind: "bool", Alias: "SESSION_RECORDING_ENABLED"},
	{Key: "session_recording_input", Default: "0", Kind: "bool"},
	{Key: "recording_retention_days", Default: "90", Kind: "int", Min: 7, Max: 3650},
	{Key: "recording_max_mb", Default: "100", Kind: "int", Min: 0, Max: 102400},
}

var settingsStore = struct {
	sync.RWMutex
	values map[string]string
}{values: map[string]string{}}

func settingSpecFor(key string) (settingSpec, bool) {
	for _, s := range settingSpecs {
		if s.Key == key {
			return s, true
		}
	}
	return settingSpec{}, false
}

func settingEnvName(key string) string { return "WRM_" + strings.ToUpper(key) }

// settingEnv returns the environment override of a setting and the variable it came from.
func settingEnv(key string) (string, string) {
	if v := os.Getenv(settingEnvName(key)); v != "" {
		return v, settingEnvName(key)
	}
	if s, ok := settingSpecFor(key); ok && s.Alias != "" {
		if v := os.Getenv(s.Alias); v != "" {
			return v, s.Alias
		}
	}
	return "", ""
}

// A database behind a network may still be starting when WRM starts.
var (
	settingsReadTries = 30
	settingsReadWait  = time.Second
)

// loadAppSettings reads every stored setting into memory (called once at startup). WRM does not
// start without them: with the defaults it would drop the rules an administrator set (2FA,
// allowed networks, who may use what) without a word.
func loadAppSettings() {
	if err := readAppSettings(); err != nil {
		log.Fatalf("WRM cannot start: its settings could not be read from the database: %v", err)
	}
}

func readAppSettings() error {
	values := map[string]string{}
	read := func() error { return readSettingRows(values) }
	err := read()
	for try := 1; err != nil && try < settingsReadTries; try++ {
		logLine("settings: %v (trying again)", err)
		time.Sleep(settingsReadWait)
		err = read()
	}
	if err != nil {
		return err
	}
	settingsStore.Lock()
	for k, v := range values {
		settingsStore.values[k] = v
	}
	settingsStore.Unlock()
	for _, s := range settingSpecs {
		if env, name := settingEnv(s.Key); env != "" {
			if _, err := validateSetting(s, env); err != nil {
				log.Printf("WARNING: ignoring %s=%q: %v", name, env, err)
			}
		}
	}
	return nil
}

func readSettingRows(values map[string]string) error {
	err := eachRow(`SELECT key, value FROM app_settings`, func(row rowScanner) error {
		var k, v string
		err := row.Scan(&k, &v)
		values[k] = v
		return err
	})
	// v13.4.0: an installation that saved the old "all provider kinds" value gets
	// OpenCode Go without editing the policy. A custom list stays untouched.
	if v, ok := values["ai_provider_kinds"]; ok {
		if n, err := normalizeAIKinds(v); err == nil && n == aiProviderKindsOldDefault {
			values["ai_provider_kinds"] = aiAllProviderKinds
		}
	}
	if v, ok := values["ai_mcp_scopes"]; ok && v == mcpDefaultScopesOld {
		values["ai_mcp_scopes"] = mcpDefaultScopes
	}
	return err
}

// settingsWrite keeps the database and the memory in step: whoever changes or follows a setting
// has it from the statement to the end.
var settingsWrite sync.Mutex

// followSettings takes over what another node changed, with everything the change means for what
// runs here.
func followSettings() {
	settingsWrite.Lock()
	values, changed := map[string]string{}, map[string]string{}
	err := readSettingRows(values)
	if err == nil {
		settingsStore.Lock()
		for k, v := range values {
			if old, ok := settingsStore.values[k]; !ok || old != v {
				settingsStore.values[k] = v
				if !strings.HasPrefix(k, "_") {
					changed[k] = v
				}
			}
		}
		settingsStore.Unlock()
	}
	settingsWrite.Unlock()
	if err != nil {
		logLine("settings: %v (they stay as they were)", err)
	}
	if len(changed) > 0 {
		settingsChanged(0, changed)
	}
}

// settingsWake starts the next round of followNodes: a setting was changed at another node.
var settingsWake = make(chan struct{}, 1)

func wakeSettings() {
	select {
	case settingsWake <- struct{}{}:
	default:
	}
}

// followNodes keeps up with the other nodes, even when their messages get lost.
func followNodes() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-settingsWake:
		case <-t.C:
			followSetupCode()
		}
		followSettings()
	}
}

// getSetting returns the effective value: environment override, stored value or default.
func getSetting(key string) string {
	s, known := settingSpecFor(key)
	if known {
		if env, _ := settingEnv(key); env != "" {
			if v, err := validateSetting(s, env); err == nil {
				return v
			}
		}
	}
	settingsStore.RLock()
	v, ok := settingsStore.values[key]
	settingsStore.RUnlock()
	if ok {
		return v
	}
	return s.Default
}

func settingBool(key string) bool { return getSetting(key) == "1" }

func settingInt(key string) int {
	n, err := strconv.Atoi(getSetting(key))
	if err != nil {
		s, _ := settingSpecFor(key)
		n, _ = strconv.Atoi(s.Default)
	}
	return n
}

func settingLocked(key string) bool {
	env, _ := settingEnv(key)
	return env != ""
}

// number reads the value of an "int" setting.
func (s settingSpec) number(v string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("expected a number")
	}
	if n < s.Min || (s.Max > 0 && n > s.Max) {
		return 0, fmt.Errorf("must be between %d and %d", s.Min, s.Max)
	}
	return n, nil
}

func validateSetting(s settingSpec, v string) (string, error) {
	v = strings.TrimSpace(v)
	switch s.Kind {
	case "bool":
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return "1", nil
		case "0", "false", "no", "off", "":
			return "0", nil
		}
		return "", fmt.Errorf("expected true/false")
	case "int":
		n, err := s.number(v)
		if err != nil {
			return "", err
		}
		return strconv.Itoa(n), nil
	case "enum":
		for _, e := range s.Enum {
			if strings.EqualFold(v, e) {
				return e, nil
			}
		}
		if whoPolicies[s.Key] {
			if w, err := validateWhoValue(v); err == nil {
				return w, nil
			} else if strings.HasPrefix(strings.ToLower(v), "teams:") {
				return "", err
			}
			return "", fmt.Errorf("must be one of %s, operators or teams:<name>,<name>", strings.Join(s.Enum, ", "))
		}
		return "", fmt.Errorf("must be one of %s", strings.Join(s.Enum, ", "))
	case "json":
		if v == "" {
			return "[]", nil
		}
		var tmp []map[string]interface{}
		if err := json.Unmarshal([]byte(v), &tmp); err != nil {
			return "", fmt.Errorf("invalid JSON: %v", err)
		}
		if s.Key == "ai_mode_rules" {
			return validateAIModeRules(v)
		}
		if s.Key == "appearance_shared_themes" {
			return validateSharedThemes(v)
		}
		return v, nil
	}
	limit := 4096
	if s.Key == "backup_recipients" {
		limit = 2048 * backupMaxRecipients // a post-quantum public key has almost 2,000 characters
	}
	if len(v) > limit {
		return "", fmt.Errorf("value too long")
	}
	switch s.Key {
	case "backup_prefix", "file_storage_prefix":
		return validateBackupPrefix(v)
	case "backup_recipients":
		_, canonical, err := parseBackupRecipients(v)
		return canonical, err
	case "break_glass_ips":
		return validateIPList(v)
	case "share_listen_addr":
		if err := validateListenAddr(v); err != nil {
			return "", err
		}
	case "access_allow_cidrs":
		if _, err := parseAccessAllowlist(v); err != nil {
			return "", err
		}
	case "cf_access_team_domain":
		if _, err := normalizeCfAccessTeamDomain(v); err != nil {
			return "", err
		}
		return strings.ToLower(v), nil
	case "cf_access_aud":
		if len(v) > 512 || strings.ContainsAny(v, "\r\n\t") {
			return "", fmt.Errorf("not a valid audience")
		}
	case "medium_build_user":
		if v != "" && !regexp.MustCompile(`^[a-z_][a-z0-9_.-]{0,31}$`).MatchString(v) {
			return "", fmt.Errorf("use an OS account name such as wrm-build")
		}
		if v == "root" {
			return "", fmt.Errorf("the build user must not be root")
		}
	case "turn_public_ip":
		if v != "" && net.ParseIP(v) == nil {
			return "", fmt.Errorf("not an IP address")
		}
	case "addon_app_ports":
		if v != "" {
			lo, hi, err := parseAddonAppPorts(v)
			if err != nil {
				return "", err
			}
			if int(hi)-int(lo) > 1000 {
				return "", fmt.Errorf("use a range of at most 1000 ports, such as 18780-18879")
			}
			if own := wrmOwnPort(); own > 0 && own >= int(lo) && own <= int(hi) {
				return "", fmt.Errorf("port %d is WRM's own listener port; choose ports that do not include it", own)
			}
		}
	case "addon_app_domain":
		v = strings.ToLower(strings.TrimSpace(v))
		if v != "" && !addonAppDomainPattern.MatchString(v) {
			return "", fmt.Errorf("use a domain such as apps.wrm.example.com (with wildcard DNS *.apps.wrm.example.com)")
		}
		return v, nil
	case "turn_relay_ports":
		if _, _, err := parsePortRange(v); err != nil {
			return "", err
		}
	case "ai_modes", "ai_mcp_modes":
		return normalizeAIModes(v)
	case "ai_mcp_scopes":
		return normalizeMCPScopes(v)
	case "ai_mcp_redirect_uris":
		return validateRedirectPatterns(v)
	case "ai_mcp_allowed_origins":
		var out []string
		for _, o := range splitPatterns(v) {
			u, err := url.Parse(o)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || (u.Path != "" && u.Path != "/") || u.User != nil {
				return "", fmt.Errorf("use origins such as https://app.example.com: %s", o)
			}
			out = append(out, u.Scheme+"://"+u.Host)
		}
		return strings.Join(out, ","), nil
	case "ai_mcp_public_url":
		if v != "" {
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" {
				return "", fmt.Errorf("use the public address of WRM, such as https://wrm.example.com")
			}
			return strings.TrimRight(v, "/"), nil
		}
	case "ai_provider_kinds":
		return normalizeAIKinds(v)
	case "ai_opencode_version":
		if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.]+)?$`).MatchString(v) {
			return "", fmt.Errorf("use a version such as %s", opencodeDefaultVersion)
		}
	case "ai_opencode_registry":
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" {
			return "", fmt.Errorf("use an https registry URL such as https://registry.npmjs.org")
		}
		return strings.TrimRight(v, "/"), nil
	case "ai_opencode_sandbox_image":
		if v == "" {
			v = opencodeSandboxDefaultImage
		}
		if !regexp.MustCompile(`^[a-z0-9][a-z0-9._/:@-]{0,254}$`).MatchString(v) || strings.Contains(v, "..") {
			return "", fmt.Errorf("use a Docker image reference such as %s or registry.example.com/team/image:tag", opencodeSandboxDefaultImage)
		}
		return v, nil
	case "ai_opencode_path":
		if v != "" && !filepath.IsAbs(v) {
			return "", fmt.Errorf("use an absolute path to the opencode binary")
		}
	case "ai_delegate_models":
		var out []string
		for _, m := range splitPatterns(v) {
			if len(m) > 200 || strings.ContainsAny(m, " \t\"'<>") {
				return "", fmt.Errorf("invalid model name %q", m)
			}
			out = append(out, m)
		}
		return strings.Join(out, ","), nil
	case "appearance_default_theme":
		// A built-in theme id, or addon:<addon>:<theme>; the page falls back to graphite for
		// a theme it does not know (for example an addon that was removed).
		if v == "" {
			v = "graphite"
		}
		if !appearanceThemeRe.MatchString(v) {
			return "", fmt.Errorf("use a theme id such as graphite, daylight or addon:my-addon:my-theme")
		}
	case "update_repo":
		if !updateRepoRe.MatchString(v) {
			return "", fmt.Errorf("use the form owner/repository")
		}
	case "update_signing_keys":
		keys, err := parseReleaseKeyList(v)
		if err != nil {
			return "", err
		}
		var out []string
		for _, k := range keys {
			out = append(out, formatReleasePublicKey(k))
		}
		return strings.Join(out, ","), nil
	case "update_proxy":
		if v != "" {
			u, err := url.Parse(v)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
				return "", fmt.Errorf("use a proxy URL such as http://proxy.example.com:3128")
			}
		}
	case "ssh_ca_principals":
		return validateSSHCAPrincipals(v)
	case "ssh_ca_source_address":
		return validateSSHCASourceAddress(v)
	case "ssh_ca_user_principals":
		return validateSSHCAUserPrincipals(v)
	}
	return v, nil
}

var appearanceThemeRe = regexp.MustCompile(`^(addon:[a-z0-9][a-z0-9._-]{0,63}:)?[a-z0-9][a-z0-9-]{0,31}$`)

func parsePortRange(v string) (uint16, uint16, error) {
	parts := strings.SplitN(strings.TrimSpace(v), "-", 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("use the form 49152-65535")
	}
	lo, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	hi, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil || lo < 1024 || hi > 65535 || lo > hi {
		return 0, 0, fmt.Errorf("invalid port range (1024-65535, low-high)")
	}
	return uint16(lo), uint16(hi), nil
}

// parseAddonAppPorts parses App ports: one port (84, same as 84-84) or a range
// (84-85), 1-65535. Other port-range settings keep parsePortRange (1024-65535).
func parseAddonAppPorts(v string) (uint16, uint16, error) {
	v = strings.TrimSpace(v)
	parts := strings.Split(v, "-")
	if len(parts) > 2 {
		return 0, 0, fmt.Errorf("use one port (84) or a range (84-85), 1-65535")
	}
	lo, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || lo < 1 || lo > 65535 {
		return 0, 0, fmt.Errorf("invalid port (1-65535): use one port (84) or a range (84-85)")
	}
	hi := lo
	if len(parts) == 2 {
		hi, err = strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || hi < 1 || hi > 65535 || lo > hi {
			return 0, 0, fmt.Errorf("invalid port range (1-65535, low-high): use one port (84) or a range (84-85)")
		}
	}
	return uint16(lo), uint16(hi), nil
}

var errSettingNotStored = errors.New(databaseDownMessage)

func setSetting(key, value string) (string, error) {
	s, ok := settingSpecFor(key)
	if !ok {
		return "", fmt.Errorf("unknown setting %q", key)
	}
	if _, name := settingEnv(key); name != "" {
		return "", fmt.Errorf("%s is set by the environment variable %s", key, name)
	}
	v, err := validateSetting(s, value)
	if err != nil {
		return "", fmt.Errorf("%s: %v", key, err)
	}
	settingsWrite.Lock()
	defer settingsWrite.Unlock()
	// Memory holds what the database has, exactly as after the next start.
	var stored string
	if err := db.QueryRow(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value RETURNING value`, key, v).Scan(&stored); err != nil {
		logLine("setting %s: %v", key, err)
		return "", errSettingNotStored
	}
	settingsStore.Lock()
	settingsStore.values[key] = stored
	settingsStore.Unlock()
	tellNodes(msgSettings, 0, nil)
	return stored, nil
}

// Internal (non-admin-editable) values such as the server secret share the table.
func getInternal(key string) string {
	var v string
	db.QueryRow(`SELECT value FROM app_settings WHERE key=?`, "_"+key).Scan(&v)
	return v
}

func setInternal(key, value string) error {
	_, err := db.Exec(`INSERT INTO app_settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, "_"+key, value)
	return err
}

// ─── ADMIN API ───────────────────────────────────────

// GET  /api/admin/settings → every setting with value, default and lock state
// PUT  /api/admin/settings → {"key": "value", ...}
func apiAdminSettingsHandler(w http.ResponseWriter, r *http.Request) {
	adminID, ok := requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		out := []map[string]interface{}{}
		devs := securityDeviations()
		for _, s := range settingSpecs {
			envName := settingEnvName(s.Key)
			if _, name := settingEnv(s.Key); name != "" {
				envName = name
			}
			val := getSetting(s.Key)
			// An existing installation that never chose a profile shows the
			// inferred one (server for a non-loopback listener, else personal).
			if s.Key == "install_profile" && val == "" {
				val = installProfile()
			}
			item := map[string]interface{}{
				"key": s.Key, "value": val, "default": s.Default, "kind": s.Kind,
				"enum": s.Enum, "min": s.Min, "max": s.Max, "locked": settingLocked(s.Key),
				"env": envName, "restart": s.Restart,
			}
			if whoPolicies[s.Key] {
				item["who"] = true // also accepts operators and teams:<names>
			}
			if need := levelNeed(securityLevel(), s.Key); need != "" {
				item["required"] = need
			}
			if d, ok := devs[s.Key]; ok {
				item["deviation"] = d
			}
			out = append(out, item)
		}
		jsonOK(w, out)
	case http.MethodPut:
		if !requireStepUp(w, r, "settings") {
			return
		}
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			jsonError(w, "Bad JSON", 400)
			return
		}
		// A value looser than the security level needs a note: {"_deviation_notes": {"key": "why"}}.
		notes := map[string]string{}
		if raw, ok := payload["_deviation_notes"].(map[string]interface{}); ok {
			for k, v := range raw {
				if s, ok := v.(string); ok {
					notes[k] = strings.TrimSpace(s)
				}
			}
		}
		delete(payload, "_deviation_notes")
		if _, ok := payload["security_level"]; ok {
			jsonError(w, "Change the security level in Admin → Security, which first shows what changes", 400)
			return
		}
		for _, k := range backupSettings {
			if _, ok := payload[k]; ok {
				jsonError(w, "Change the backup settings in Admin → Backups, which checks the target", 400)
				return
			}
		}
		for _, k := range fileStorageSettings {
			if _, ok := payload[k]; ok {
				jsonError(w, "Change the file storage in Admin → File storage, which checks the target", 400)
				return
			}
		}
		values := map[string]string{}
		for k, raw := range payload {
			var v string
			switch x := raw.(type) {
			case string:
				v = x
			case bool:
				v = map[bool]string{true: "1", false: "0"}[x]
			case float64:
				v = strconv.FormatFloat(x, 'f', -1, 64)
			default:
				b, _ := json.Marshal(x)
				v = string(b)
			}
			if getSetting(k) == strings.TrimSpace(v) {
				continue
			}
			spec, ok := settingSpecFor(k)
			if !ok {
				jsonError(w, fmt.Sprintf("unknown setting %q", k), 400)
				return
			}
			nv, err := validateSetting(spec, v)
			if err != nil {
				jsonError(w, fmt.Sprintf("%s: %v", k, err), 400)
				return
			}
			if need := levelNeed(securityLevel(), k); need != "" && !levelMeets(k, nv, need) && len(notes[k]) < 3 && deviationNote(k) == "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]interface{}{
					"error":     fmt.Sprintf("%s: the security level %s requires %s; a looser value is a deviation and needs a note", k, securityLevel(), need),
					"deviation": map[string]string{"key": k, "value": nv, "required": need, "level": securityLevel()},
				})
				return
			}
			values[k] = v
		}
		// Cloudflare Access settings only make sense as a pair. Clearing one
		// side also clears the other, so a half-cleared configuration cannot
		// keep an old audience or team domain around.
		if v, ok := values["cf_access_team_domain"]; ok && v == "" {
			if _, audIn := values["cf_access_aud"]; !audIn {
				values["cf_access_aud"] = ""
			}
		}
		if v, ok := values["cf_access_aud"]; ok && v == "" {
			if _, teamIn := values["cf_access_team_domain"]; !teamIn {
				values["cf_access_team_domain"] = ""
			}
		}
		// Access model changes are sensitive: always fresh confirmation, and a
		// list or mode that would lock the current administrator out is refused.
		newList, listChanged := values["access_allow_cidrs"]
		newMode, modeChanged := values["access_mode"]
		if listChanged || modeChanged {
			if !requireStepUpAlways(w, r, "access_allowlist") {
				return
			}
			effList := getSetting("access_allow_cidrs")
			if listChanged {
				effList = newList
			}
			effMode := accessMode()
			if modeChanged {
				if m, ok := validAccessMode(newMode); ok {
					effMode = m
				}
			}
			if listChanged || effMode == accessModeAllowlist {
				if err := accessAllowlistCoversPeer(effList, r.RemoteAddr); err != nil {
					jsonError(w, err.Error(), 400)
					return
				}
			}
			if modeChanged && effMode == accessModeProxy {
				if !proxiedTrustReady() {
					jsonError(w, "Proxy access mode needs a non-empty WRM_TRUSTED_PROXIES list without WRM_TRUST_PROXY=1 trust-any mode; set it and restart WRM first.", 400)
					return
				}
				if !isTrustedProxyAddr(r.RemoteAddr) && !isLoopbackPeer(r.RemoteAddr) {
					jsonError(w, "Your current address is not in WRM_TRUSTED_PROXIES; add it first so proxy mode does not lock you out.", 400)
					return
				}
				if isLoopbackPeer(r.RemoteAddr) && !isTrustedProxyAddr(r.RemoteAddr) {
					jsonError(w, "Localhost is not in WRM_TRUSTED_PROXIES; add it first if you administer WRM on this host, otherwise continue through the proxy.", 400)
					return
				}
			}
		}
		if v, ok := values["install_profile"]; ok && v == installProfilePersonal && !isLoopbackPeer(r.RemoteAddr) {
			jsonError(w, "The personal profile keeps the main interface on localhost; open WRM on this computer to choose it, or choose the server profile.", 400)
			return
		}
		if values["local_login"] == "break_glass" && !adminUnderBreakGlassPolicy(w) {
			return
		}
		changed := map[string]string{}
		var failed error // what was stored before it counts, so it is recorded and applied
		for k, v := range values {
			nv, err := setSetting(k, v)
			if err != nil {
				failed = err
				break
			}
			changed[k] = nv
		}
		if len(changed) > 0 {
			auditLog(r, adminID, "admin.settings", "", changed)
		}
		for k := range changed {
			syncDeviation(r, adminID, k, notes[k])
		}
		settingsChanged(adminID, changed)
		if failed != nil {
			code := 400
			if errors.Is(failed, errSettingNotStored) {
				code = http.StatusServiceUnavailable
			}
			jsonError(w, failed.Error(), code)
			return
		}
		jsonOK(w, map[string]interface{}{"ok": true, "changed": changed})
	default:
		jsonError(w, "Method not allowed", 405)
	}
}

// settingsChanged applies what changed settings mean for running sessions, tunnels and AI.
func settingsChanged(adminID int, changed map[string]string) {
	turnChanged := false
	for k := range changed {
		if strings.HasPrefix(k, "turn_") {
			turnChanged = true
		}
	}
	if turnChanged {
		restartTURN()
	}
	if v, ok := changed["ai_kill_switch"]; ok && v == "1" {
		aiKillAllHere(adminID, "kill switch turned on by an administrator")
	}
	if v, ok := changed["ai_assistant"]; ok && v == "off" {
		aiKillWhere(func(s *aiSession) bool { return s.Transport != "mcp" }, adminID, "the AI assistant was turned off")
	} else if ok && v != "all" {
		aiKillWhere(func(s *aiSession) bool { return s.Transport != "mcp" && !policyAllows(s.UserID, v) }, adminID, "the policy no longer allows the AI assistant for the user")
	}
	if v, ok := changed["ai_mcp_enabled"]; ok && v == "0" {
		mcpShutdownHere(adminID, "AI connections (MCP) were turned off", nil)
	}
	if v, ok := changed["ai_opencode"]; ok && v != "all" {
		aiKillWhere(func(s *aiSession) bool {
			return s.Transport == "opencode" && !policyAllows(s.UserID, v)
		}, adminID, "the policy no longer allows OpenCode agents")
	}
	if v, ok := changed["ai_opencode_sandbox"]; ok && v != "all" {
		aiKillWhere(func(s *aiSession) bool {
			s.mu.Lock()
			sb := s.oc != nil && s.oc.sandbox
			s.mu.Unlock()
			return sb && !policyAllows(s.UserID, v)
		}, adminID, "the policy no longer allows OpenCode's Docker sandbox")
	}
	if _, ok := changed["ai_mcp"]; ok {
		mcpShutdownHere(adminID, "the policy no longer allows AI connections for the user", func(uid int) bool { ok, _ := mcpUserAllowed(uid); return !ok })
	}
	for k := range changed {
		if strings.HasPrefix(k, "tunnel") {
			tunnelMgr.applyPolicy()
			break
		}
	}
	for key := range changed {
		if strings.HasPrefix(key, "ai_") {
			hub.sendAllHere([]byte(`{"type":"ai_policy_changed"}`))
			break
		}
	}
}
