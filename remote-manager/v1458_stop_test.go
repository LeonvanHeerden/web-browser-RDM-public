package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

const v1458StuckEnv = "WRM_V1458_STUCK"

// In its own process: the real serve(), whose database has no free connection once it runs.
func init() {
	if os.Getenv(v1458StuckEnv) == "" {
		return
	}
	shutdownLimit = 3 * time.Second
	go func() {
		for {
			resp, err := http.Get("http://" + os.Getenv("LISTEN_ADDR") + "/healthz")
			if err == nil && resp.StatusCode == 200 {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		for i := 0; i < liteConnections; i++ {
			if _, err := db.Conn(context.Background()); err != nil {
				fmt.Println("NOT HELD:", err)
				os.Exit(3)
			}
		}
		fmt.Println("ALL CONNECTIONS TAKEN")
	}()
	os.Exit(serve(nil))
}

// A stop used to wait for ever for the last heartbeat, which waited for a connection.
func TestV1458StopEndsWithoutTheDatabase(t *testing.T) {
	sqliteOnly(t)
	if runtime.GOOS == "windows" {
		t.Skip("needs SIGTERM")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0]) // #nosec G204 -- this test program
	cmd.Dir = t.TempDir()
	cmd.Env = v1452Environ(v1458StuckEnv+"=1", "DB_PATH="+filepath.Join(cmd.Dir, "wrm.db"), "LISTEN_ADDR="+addr)
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	for in := bufio.NewScanner(out); in.Scan(); {
		log.WriteString(in.Text() + "\n")
		if strings.HasPrefix(in.Text(), "ALL CONNECTIONS TAKEN") {
			cmd.Process.Signal(syscall.SIGTERM)
		}
	}
	if err := cmd.Wait(); err != nil || !strings.Contains(log.String(), "WRM did not stop in 3s and ends now") {
		t.Errorf("a stop with a database that does not answer: %v\n%s", err, log.String())
	}
}
