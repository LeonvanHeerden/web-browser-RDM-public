package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ─── guacd on Windows and macOS ─────────────────────────────────────────────
//
// Linux installs guacd as a normal service. Windows and macOS usually do not have
// it, so WRM starts the official guacd container in Docker Desktop and keeps it
// running (restart policy "unless-stopped"). The container publishes guacd on
// 127.0.0.1:4822 only, so it is not reachable from the network. Both the browser
// and WRM keep speaking the Guacamole protocol; nothing else in the desktop path
// changes.
//
// Automatic setup runs only when guacd_address points at the local machine and
// guacd_auto is on. A custom guacd (another host) is never touched.

const (
	guacdManagedContainer = "wrm-guacd"
	// 1.6.0 fixes CVE-2024-35164 (0.8.0 to 1.5.5: a server can run code in guacd through its
	// terminal, which Telnet uses). The digest is the multi-platform index on Docker Hub.
	guacdManagedImage  = "guacamole/guacd:1.6.0@sha256:8974eaa9ba32f713daf311e7cc8cd7e4cdfba1edea39eed75524e78ef4b08f4f"
	guacdManagedLabel  = "guacd" // of wrm.managed: WRM created this container and may replace it
	guacdContainerPort = "4822"
)

var (
	errGuacdNoDocker          = errors.New("Docker Desktop is not installed on this computer")
	errGuacdDockerDown        = errors.New("Docker Desktop is installed but is not running")
	errGuacdWindowsContainers = errors.New("Docker Desktop is using Windows containers")
	errGuacdNotLocal          = errors.New("guacd_address is not a local address")
	errGuacdAutoOff           = errors.New("automatic guacd setup is off")
)

// Replaced in tests.
var (
	guacdGOOS          = runtime.GOOS
	guacdDockerCLI     = mediumDockerCLI
	guacdReady         = func() error { _, err := guacdCheck(); return err }
	guacdDockerCommand = func(ctx context.Context, args ...string) ([]byte, error) {
		cli := guacdDockerCLI()
		if cli == "" {
			return nil, errGuacdNoDocker
		}
		// cli comes from mediumDockerCLI()'s fixed local paths and every argument is
		// built by WRM (container/image/port names), never by a remote user.
		cmd := childCommand(ctx, cli, args...)
		cmd.Env = childEnv(dockerPathEnv(cli))
		return cmd.CombinedOutput()
	}
)

var (
	guacdSetupGate = make(chan struct{}, 1)
	guacdManaged   = struct {
		sync.Mutex
		starting bool
		lastErr  string
		lastTry  time.Time
		lastOK   time.Time
	}{}
)

// guacdLocalTarget returns the local port guacd should listen on.
func guacdLocalTarget() (port string, ok bool) {
	raw := strings.TrimSpace(getSetting("guacd_address"))
	if raw == "" {
		raw = "127.0.0.1:4822"
	}
	host, p, err := net.SplitHostPort(raw)
	if err != nil {
		return "", false
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 {
		return "", false
	}
	host = strings.Trim(host, "[]")
	if host != "127.0.0.1" && host != "::1" && !strings.EqualFold(host, "localhost") {
		return "", false
	}
	return p, true
}

// guacdAutoEnabled says whether WRM may manage the local guacd container.
func guacdAutoEnabled() bool {
	if guacdGOOS != "windows" && guacdGOOS != "darwin" {
		return false
	}
	if !settingBool("desktop_enabled") || !settingBool("guacd_auto") {
		return false
	}
	_, ok := guacdLocalTarget()
	return ok
}

// guacdPrepare starts guacd if needed and waits up to wait for it. It is called
// from the WebSocket handler so a stopped container starts with the first click.
func guacdPrepare(wait time.Duration) (bool, error) {
	if err := guacdReady(); err == nil {
		return true, nil
	}
	if !guacdAutoEnabled() {
		return false, errGuacdAutoOff
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- guacdEnsure(ctx, false) }()
	select {
	case err := <-done:
		return err == nil, err
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// guacdStartAsync starts the container in the background and returns immediately.
func guacdStartAsync() bool {
	if !guacdAutoEnabled() {
		return false
	}
	guacdManaged.Lock()
	if guacdManaged.starting {
		guacdManaged.Unlock()
		return false
	}
	guacdManaged.starting = true
	guacdManaged.lastTry = time.Now()
	guacdManaged.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		err := guacdEnsure(ctx, false)
		cancel()
		guacdManaged.Lock()
		guacdManaged.starting = false
		if err != nil {
			guacdManaged.lastErr = truncateStr(err.Error(), 300)
			log.Printf("guacd: automatic start failed: %v", err)
		} else {
			guacdManaged.lastErr = ""
			guacdManaged.lastOK = time.Now()
			log.Printf("guacd: ready at %s", getSetting("guacd_address"))
		}
		guacdManaged.Unlock()
	}()
	return true
}

// guacdEnsure makes the managed container run and waits until guacd answers.
// force is used by -setup-guacd and ignores guacd_auto, but still refuses a
// non-local guacd_address.
func guacdEnsure(ctx context.Context, force bool) error {
	if err := guacdReady(); err == nil {
		return nil
	}
	port, ok := guacdLocalTarget()
	if !ok {
		return fmt.Errorf("%w (%s); set guacd_address to 127.0.0.1:4822 or start guacd yourself", errGuacdNotLocal, getSetting("guacd_address"))
	}
	if !force && !guacdAutoEnabled() {
		return errGuacdAutoOff
	}
	select {
	case guacdSetupGate <- struct{}{}:
		defer func() { <-guacdSetupGate }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := guacdReady(); err == nil {
		return nil
	}
	if guacdDockerCLI() == "" {
		return errGuacdNoDocker
	}

	// A fast error here means the Docker engine (Docker Desktop) is not running.
	vctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	out, err := guacdDockerCommand(vctx, "version", "--format", "{{.Server.Os}}")
	cancel()
	if err != nil {
		return fmt.Errorf("%w (%s)", errGuacdDockerDown, guacdCommandError(out, err))
	}
	if engineOS := strings.ToLower(strings.TrimSpace(string(out))); engineOS != "" && engineOS != "linux" {
		return fmt.Errorf("%w (%s); switch Docker Desktop to Linux containers", errGuacdWindowsContainers, engineOS)
	}

	state := ""
	ictx, cancel := context.WithTimeout(ctx, 15*time.Second)
	out, err = guacdDockerCommand(ictx, "inspect", "--format", "{{.State.Running}}|{{.Config.Image}}", guacdManagedContainer)
	cancel()
	if err == nil {
		parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 2)
		if len(parts) != 2 {
			return fmt.Errorf("Docker returned an unexpected answer for container %q: %s", guacdManagedContainer, guacdCommandError(out, nil))
		}
		state = strings.TrimSpace(parts[0])
		image := strings.TrimSpace(parts[1])
		if !strings.Contains(image, "guacamole/guacd") {
			return fmt.Errorf("the container %q already exists with image %q; remove it or set guacd_address to another guacd", guacdManagedContainer, image)
		}
	} else if !strings.Contains(strings.ToLower(string(out)), "no such") {
		return fmt.Errorf("Docker cannot inspect %s: %s", guacdManagedContainer, guacdCommandError(out, err))
	}

	switch state {
	case "true":
		// Running; only wait for the port.
	case "false":
		sctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		out, err = guacdDockerCommand(sctx, "start", guacdManagedContainer)
		cancel()
		if err != nil {
			return fmt.Errorf("cannot start %s: %s", guacdManagedContainer, guacdCommandError(out, err))
		}
	default:
		if err := guacdRunContainer(ctx, port); err != nil {
			return err
		}
	}
	return guacdWait(ctx)
}

// guacdRunContainer creates and starts WRM's guacd container.
func guacdRunContainer(ctx context.Context, port string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := guacdDockerCommand(ctx, "run", "-d", "--name", guacdManagedContainer,
		"--restart", "unless-stopped", "--label", "wrm.managed="+guacdManagedLabel,
		"--cap-drop=ALL", "--security-opt=no-new-privileges:true", "--pids-limit=128",
		"-p", "127.0.0.1:"+port+":"+guacdContainerPort, guacdManagedImage)
	if err != nil {
		return fmt.Errorf("cannot start the guacd container: %s", guacdCommandError(out, err))
	}
	return nil
}

var guacdStartTimeout = 60 * time.Second // tests shorten it

// guacdWait waits until guacd answers.
func guacdWait(ctx context.Context) error {
	wctx, cancel := context.WithTimeout(ctx, guacdStartTimeout)
	defer cancel()
	for {
		if err := guacdReady(); err == nil {
			return nil
		}
		select {
		case <-wctx.Done():
			return fmt.Errorf("guacd was started but does not answer at %s: %v", getSetting("guacd_address"), wctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// guacdSessions counts the open remote desktops: an update waits until there are none.
var guacdSessions atomic.Int32

var errGuacdInUse = errors.New("remote desktops are open")

// guacdOpenDesktops counts the desktops of this process.
func guacdOpenDesktops(context.Context) (int, error) { return int(guacdSessions.Load()), nil }

// guacdContainerDesktops counts the desktops in WRM's container, whoever opened them: guacd
// runs one more process for each. For the command line, which is another process than WRM.
func guacdContainerDesktops(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := guacdDockerCommand(ctx, "top", guacdManagedContainer, "-eo", "pid,args")
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "not running") {
			return 0, nil
		}
		return 0, fmt.Errorf("cannot find out whether remote desktops are open: %s", guacdCommandError(out, err))
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.Fields(line); len(f) > 1 && path.Base(f[1]) == "guacd" { // not the shell that started it
			n++
		}
	}
	return max(n-1, 0), nil
}

// guacdUpdate replaces the container that WRM created when it runs another image than
// guacdManagedImage and desktops counts none that is open. The new image is downloaded first,
// and the old container is kept until the new one answers, so a computer without internet
// stays with a working guacd.
func guacdUpdate(ctx context.Context, desktops func(context.Context) (int, error)) (updated bool, err error) {
	port, ok := guacdLocalTarget()
	if !ok || guacdDockerCLI() == "" {
		return false, nil
	}
	select {
	case guacdSetupGate <- struct{}{}:
		defer func() { <-guacdSetupGate }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	docker := func(limit time.Duration, args ...string) ([]byte, error) {
		dctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		return guacdDockerCommand(dctx, args...)
	}
	out, err := docker(15*time.Second, "inspect", "--format", `{{index .Config.Labels "wrm.managed"}}|{{.Config.Image}}`, guacdManagedContainer)
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "no such") {
			return false, nil // no container of WRM
		}
		return false, fmt.Errorf("%w (%s)", errGuacdDockerDown, guacdCommandError(out, err))
	}
	label, image, _ := strings.Cut(strings.TrimSpace(string(out)), "|")
	if label != guacdManagedLabel || image == guacdManagedImage {
		return false, nil
	}
	if out, err = docker(10*time.Minute, "pull", guacdManagedImage); err != nil {
		return false, fmt.Errorf("cannot download %s: %s", guacdManagedImage, guacdCommandError(out, err))
	}
	if n, err := desktops(ctx); err != nil {
		return false, err
	} else if n > 0 {
		return false, fmt.Errorf("%w (%d)", errGuacdInUse, n)
	}
	old := guacdManagedContainer + "-old"
	docker(time.Minute, "rm", "-f", old) // left from an update that was interrupted
	if out, err = docker(time.Minute, "stop", guacdManagedContainer); err != nil {
		return false, fmt.Errorf("cannot stop %s: %s", guacdManagedContainer, guacdCommandError(out, err))
	}
	if out, err = docker(time.Minute, "rename", guacdManagedContainer, old); err == nil {
		if err = guacdRunContainer(ctx, port); err == nil {
			err = guacdWait(ctx)
		}
		if err == nil {
			docker(time.Minute, "rm", "-f", old)
			return true, nil
		}
		docker(time.Minute, "rm", "-f", guacdManagedContainer)
		docker(time.Minute, "rename", old, guacdManagedContainer)
	} else {
		err = errors.New(guacdCommandError(out, err))
	}
	docker(time.Minute, "start", guacdManagedContainer)
	return false, fmt.Errorf("the container with %s was put back: %v", image, err)
}

// guacdDockerRetry is how long guacdUpdateLoop waits for Docker. Tests shorten it.
var guacdDockerRetry = 3 * time.Minute

// guacdUpdateLoop updates WRM's container at the start of WRM, when no desktop is open.
// Docker Desktop often starts after WRM and then brings back the old container by itself:
// the loop ends only when Docker has answered.
func guacdUpdateLoop() {
	waiting := false
	for attempt := 0; attempt < 3; {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		updated, err := guacdUpdate(ctx, guacdOpenDesktops)
		cancel()
		switch {
		case errors.Is(err, errGuacdInUse):
			time.Sleep(time.Minute)
			continue
		case errors.Is(err, errGuacdDockerDown):
			if !waiting {
				waiting = true
				log.Printf("guacd: Docker does not answer yet; the version of the container is checked when it does")
			}
			time.Sleep(guacdDockerRetry)
			continue
		case err == nil:
			if updated {
				log.Printf("guacd: the container %s was updated to %s", guacdManagedContainer, guacdManagedImage)
			}
			return
		}
		attempt++
		log.Printf("guacd: update failed (attempt %d/3), the installed version stays in use: %v", attempt, err)
		if attempt < 3 {
			time.Sleep(10 * time.Minute)
		}
	}
}

func guacdCommandError(out []byte, err error) string {
	s := strings.TrimSpace(string(out))
	if s == "" && err != nil {
		s = err.Error()
	}
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		s = "unknown error"
	}
	return truncateStr(s, 240)
}

// guacdFailureMessage is shown in the desktop window when guacd is not ready.
func guacdFailureMessage(err error) string {
	addr := getSetting("guacd_address")
	switch {
	case errors.Is(err, errGuacdNoDocker):
		return "Remote desktop needs Docker Desktop on this computer to run guacd. Install Docker Desktop (Medium → step 2), or set guacd_address to an existing guacd."
	case errors.Is(err, errGuacdDockerDown):
		return "Docker Desktop is installed but is not running. Start Docker Desktop, then try the remote desktop again."
	case errors.Is(err, errGuacdWindowsContainers):
		return "Docker Desktop is using Windows containers. Switch it to Linux containers (right-click the Docker icon → Switch to Linux containers), then try the remote desktop again."
	case errors.Is(err, errGuacdNotLocal):
		return "Remote desktop needs guacd at " + addr + ", but it is not reachable. Start it there, or set guacd_address to the WRM machine (127.0.0.1:4822) so WRM can start it."
	case guacdAutoEnabled():
		detail := ""
		if err != nil && !errors.Is(err, context.DeadlineExceeded) {
			detail = " (" + truncateStr(err.Error(), 120) + ")"
		}
		return "WRM is starting guacd automatically at " + addr + ". The first start can take a minute; try again shortly." + detail
	default:
		return "Remote desktop needs guacd at " + addr + ", but it is not reachable. Install it on the WRM machine (apt install guacd, or the guacd service in docker-compose.yml) or set guacd_address."
	}
}

// guacdManagedStatus is added to the admin overview.
func guacdManagedStatus() map[string]interface{} {
	guacdManaged.Lock()
	defer guacdManaged.Unlock()
	st := map[string]interface{}{
		"auto":      guacdAutoEnabled(),
		"managed":   guacdDockerCLI() != "",
		"container": guacdManagedContainer,
		"starting":  guacdManaged.starting,
	}
	if guacdManaged.lastErr != "" {
		st["last_error"] = guacdManaged.lastErr
	}
	if !guacdManaged.lastTry.IsZero() {
		st["last_try"] = guacdManaged.lastTry.UTC().Format(time.RFC3339)
	}
	if !guacdManaged.lastOK.IsZero() {
		st["last_ok"] = guacdManaged.lastOK.UTC().Format(time.RFC3339)
	}
	return st
}

// guacdAutoStartLoop tries to start guacd when WRM starts. Docker Desktop may
// start after the service, so the desktop window and the admin button retry.
func guacdAutoStartLoop() {
	if !guacdAutoEnabled() {
		return
	}
	time.Sleep(5 * time.Second)
	defer guacdUpdateLoop()
	for attempt := 0; attempt < 3; attempt++ {
		if err := guacdReady(); err == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		err := guacdEnsure(ctx, false)
		cancel()
		if err == nil {
			log.Printf("guacd: started automatically at %s", getSetting("guacd_address"))
			return
		}
		if errors.Is(err, errGuacdNoDocker) || errors.Is(err, errGuacdDockerDown) || errors.Is(err, errGuacdNotLocal) {
			log.Printf("guacd: automatic start unavailable: %v", err)
			return
		}
		log.Printf("guacd: automatic start failed (attempt %d/3): %v", attempt+1, err)
		if attempt < 2 {
			time.Sleep(2 * time.Minute)
		}
	}
}

// runSetupGuacd implements -setup-guacd. An update closes the desktops that are open in the
// container, so it needs force then.
func runSetupGuacd(stdout io.Writer, force bool) int {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	desktops := guacdContainerDesktops
	if force {
		desktops = func(context.Context) (int, error) { return 0, nil }
	}
	updated, err := guacdUpdate(ctx, desktops)
	if errors.Is(err, errGuacdInUse) {
		fmt.Fprintf(stdout, "Nothing was changed: %v in the container %s, and its update would close them.\nRun the command again when nobody works there, or add -force to update it now.\n", err, guacdManagedContainer)
		return 1
	}
	if err != nil && !errors.Is(err, errGuacdDockerDown) { // guacdEnsure below says more about Docker
		fmt.Fprintf(stdout, "guacd update failed: %v\n", err)
		return 1
	}
	if updated {
		fmt.Fprintf(stdout, "The guacd container %s was updated.\n", guacdManagedContainer)
	}
	if v, err := guacdCheck(); err == nil {
		fmt.Fprintf(stdout, "guacd %s already answers at %s.\n", v, getSetting("guacd_address"))
		if guacdOutdated(v) {
			fmt.Fprintln(stdout, "WARNING: "+guacdOldText)
		}
		return 0
	}
	if err := guacdEnsure(ctx, true); err != nil {
		fmt.Fprintf(stdout, "guacd setup failed: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "guacd is ready at %s (Docker container %s, restarts with Docker).\n", getSetting("guacd_address"), guacdManagedContainer)
	return 0
}
