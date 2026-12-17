package main

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Diagnostics (v14.28.0): the Admin panel Diagnostics tab runs the same read-only checks
// as `wrm doctor` in the running server and adds runtime information. It never returns
// key material, passwords or tokens.

// GET /api/admin/diagnostics — administrator only, read-only.
func apiAdminDiagnosticsHandler(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		jsonError(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	checks := collectAdminDoctorChecks()
	dbPath := resolveDBPath()
	out := map[string]interface{}{
		"version": AppVersion, "ok": doctorOK(checks), "checks": checks,
		"generated_at": nowRFC(), "uptime_s": int(time.Since(startedAt).Seconds()),
		"runtime": map[string]interface{}{"os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version(), "goroutines": runtime.NumGoroutine()},
	}
	if st, err := os.Stat(dbPath); err == nil && !st.IsDir() {
		out["db_size"] = st.Size()
	}
	out["data_dir"] = filepath.Dir(dbPath)
	jsonOK(w, out)
}
