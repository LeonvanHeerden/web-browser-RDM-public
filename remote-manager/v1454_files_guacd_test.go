package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// v1454Guacd starts a fake guacd that accepts the certificate parameters of 1.6.0.
func v1454Guacd(t *testing.T) *fakeGuacd {
	t.Helper()
	g := startFakeGuacd(t, false)
	g.is16(true)
	v1454UseGuacd(t, g.addr)
	return g
}

func (f *fakeGuacd) is16(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.newer, f.params = nil, nil
	if on {
		f.newer = []string{"cert-tofu", "cert-fingerprints"}
	}
}

func v1454RDPConn(t *testing.T, u *testClient, host string, opts map[string]string) int {
	t.Helper()
	body := map[string]interface{}{"name": "f54 rdp", "protocol": "RDP", "host": host, "auth_method": "PASSWORD", "username": "x", "password": "Secret!"}
	if opts != nil {
		body["options"] = opts
	}
	var v connView
	if code := u.jsonDo("POST", "/api/connections", body, &v); code != 201 {
		t.Fatalf("create: %d", code)
	}
	return v.ID
}

// v1454Docker keeps containers like Docker does, as far as the update of guacd needs it.
type v1454Docker struct {
	mu    sync.Mutex
	list  map[string]*v1454Container
	calls []string
	fail  string // command that fails
	bad   bool   // the new version starts but does not answer
}

type v1454Container struct {
	image, label string
	running      bool
}

func (d *v1454Docker) command(_ context.Context, args ...string) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, strings.Join(args, " "))
	no := func(s string) ([]byte, error) { return []byte(s), errors.New("exit status 1") }
	if args[0] == d.fail {
		return no("no network")
	}
	last := args[len(args)-1]
	c := d.list[last]
	switch args[0] {
	case "version":
		return []byte("linux\n"), nil
	case "inspect":
		if c == nil {
			return no("Error: No such object: " + last)
		}
		if strings.Contains(args[2], "Labels") {
			return []byte(c.label + "|" + c.image + "\n"), nil
		}
		return fmt.Appendf(nil, "%t|%s\n", c.running, c.image), nil
	case "pull":
		return nil, nil
	case "stop", "start":
		if c == nil {
			return no("No such container")
		}
		c.running = args[0] == "start"
		return nil, nil
	case "rename":
		if d.list[args[1]] == nil || c != nil {
			return no("name conflict")
		}
		d.list[last] = d.list[args[1]]
		delete(d.list, args[1])
		return nil, nil
	case "rm":
		delete(d.list, last)
		return nil, nil
	case "run":
		if d.list[guacdManagedContainer] != nil {
			return no("name conflict")
		}
		d.list[guacdManagedContainer] = &v1454Container{image: last, label: guacdManagedLabel, running: true}
		return []byte("id\n"), nil
	}
	return no("unexpected command")
}

func (d *v1454Docker) ready() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.list[guacdManagedContainer]
	if c == nil || !c.running || (d.bad && c.image == guacdManagedImage) {
		return errors.New("not reachable")
	}
	return nil
}

func (d *v1454Docker) state() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []string{}
	for n, c := range d.list {
		out = append(out, fmt.Sprintf("%s %s %t", n, c.image, c.running))
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}

// WRM's own container with an older guacd is replaced; when that fails it runs on.
func TestV1454FilesGuacdContainerUpdate(t *testing.T) {
	const old = "guacamole/guacd:1.5.5"
	if !strings.HasPrefix(guacdManagedImage, "guacamole/guacd:1.6.0@sha256:") {
		t.Fatalf("image %s", guacdManagedImage)
	}
	if b, err := os.ReadFile("../docker-compose.yml"); err != nil || !strings.Contains(string(b), "image: "+guacdManagedImage+"\n") {
		t.Fatalf("docker-compose.yml has another guacd: %v", err)
	}
	for _, c := range []struct {
		name            string
		image, label    string
		fail            string
		bad             bool
		sessions        int32
		updated, failed bool
		want            string
	}{
		{name: "old", image: old, label: guacdManagedLabel, updated: true, want: "wrm-guacd " + guacdManagedImage + " true"},
		{name: "current", image: guacdManagedImage, label: guacdManagedLabel, want: "wrm-guacd " + guacdManagedImage + " true"},
		{name: "made by somebody else", image: old, want: "wrm-guacd " + old + " true"},
		{name: "no internet", image: old, label: guacdManagedLabel, fail: "pull", failed: true, want: "wrm-guacd " + old + " true"},
		{name: "cannot start", image: old, label: guacdManagedLabel, fail: "run", failed: true, want: "wrm-guacd " + old + " true"},
		{name: "new one does not answer", image: old, label: guacdManagedLabel, bad: true, failed: true, want: "wrm-guacd " + old + " true"},
		{name: "in use", image: old, label: guacdManagedLabel, sessions: 1, failed: true, want: "wrm-guacd " + old + " true"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stubGuacd(t)
			d := &v1454Docker{fail: c.fail, bad: c.bad, list: map[string]*v1454Container{guacdManagedContainer: {c.image, c.label, true}}}
			guacdDockerCommand, guacdReady = d.command, d.ready
			wait := guacdStartTimeout
			guacdStartTimeout = 50 * time.Millisecond
			guacdSessions.Add(c.sessions)
			t.Cleanup(func() { guacdSessions.Add(-c.sessions); guacdStartTimeout = wait })
			updated, err := guacdUpdate(context.Background(), guacdOpenDesktops)
			if updated != c.updated || (err != nil) != c.failed || errors.Is(err, errGuacdInUse) != (c.sessions > 0) {
				t.Errorf("updated %v, %v", updated, err)
			}
			if got := d.state(); got != c.want {
				t.Errorf("containers: %s, want %s\n%s", got, c.want, strings.Join(d.calls, "\n"))
			}
		})
	}
}

// guacd sends the same protocol version in 1.5.x and 1.6.0: WRM tells them apart by what they
// accept, and warns about the old one.
func TestV1454FilesOldGuacdIsReported(t *testing.T) {
	g := v1454Guacd(t)
	for _, c := range []struct {
		current bool
		version string
		status  string
	}{{true, guacdCurrent, "ok"}, {false, "1.3", "warn"}} {
		g.is16(c.current)
		v, err := guacdCheck()
		if err != nil || v != c.version || guacdOutdated(v) == c.current {
			t.Errorf("version %q, %v", v, err)
		}
		if st := guacdStatus(); st["outdated"] != !c.current {
			t.Errorf("status %v", st)
		}
		if d := doctorGuacdCheck(db); d.Status != c.status {
			t.Errorf("doctor: %+v", d)
		}
	}
	if v := guacdVersion([]string{"VERSION_1_5_0", "hostname"}); v != "1.5" {
		t.Errorf("1.5.x: %q", v)
	}
}

// The files of a session on guacd's machine go when the session ends.
func TestV1454FilesDesktopDriveRemoved(t *testing.T) {
	setSetting("desktop_file_transfer", "1")
	t.Cleanup(func() { setSetting("desktop_file_transfer", "0") })
	g := v1454Guacd(t)
	made := make(chan string, 1)
	g.mu.Lock()
	g.onStart = func(p map[string]string) {
		if p["create-drive-path"] == "true" {
			os.Mkdir(p["drive-path"], 0700)
			os.WriteFile(filepath.Join(p["drive-path"], "salaries.xlsx"), []byte("x"), 0600)
		}
		made <- p["drive-path"]
	}
	g.mu.Unlock()
	u := newTestUser(t, newTestServer(t), "f54-drive", false)
	id := v1454RDPConn(t, u, "10.9.8.7", map[string]string{"ignore_cert": "true", "file_transfer": "true"})
	dc := u.openDesktop(id)
	drive := <-made
	t.Cleanup(func() { os.RemoveAll(drive) })
	waitUntil(t, "the desktop", func() bool { return strings.Contains(dc.text(), "4.sync,") })
	if _, err := os.Stat(filepath.Join(drive, "salaries.xlsx")); err != nil {
		t.Fatalf("drive of an open session: %v", err)
	}
	dc.ws.Close()
	waitUntil(t, "the drive to be deleted", func() bool { _, err := os.Stat(drive); return os.IsNotExist(err) })
}

// What a crash left goes later; open sessions and other folders stay.
func TestV1454FilesDesktopDriveSweep(t *testing.T) {
	docker := stubGuacd(t)
	dir := func(name string, age time.Duration) string {
		t.Helper()
		p := desktopDrivePrefix + "f54test-" + name
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(p) })
		os.WriteFile(filepath.Join(p, "x"), []byte("x"), 0600)
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	outside := filepath.Join(t.TempDir(), "keep")
	os.WriteFile(outside, []byte("x"), 0600)
	old, young, open := dir("old", 25*time.Hour), dir("young", 23*time.Hour), dir("open", 48*time.Hour)
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(old, "link")); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(old, time.Now().Add(-25*time.Hour), time.Now().Add(-25*time.Hour))
	desktopDrives.Store(open, true)
	t.Cleanup(func() { desktopDrives.Delete(open) })
	sweepDesktopDrives()
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	if exists(old) || !exists(young) || !exists(open) || !exists(outside) {
		t.Fatalf("old %v, young %v, open %v, outside %v", exists(old), exists(young), exists(open), exists(outside))
	}
	cmd := strings.Join(docker.called("exec"), " ")
	if !strings.HasPrefix(cmd, "exec wrm-guacd find /tmp -maxdepth 1 -name wrm-drive-* -mmin +1440 ! -name wrm-drive-f54test-open -exec rm -rf {} +") {
		t.Fatalf("in the container: %q", cmd)
	}

	// The folder of a session in WRM's container, and paths that are not a drive.
	docker.mu.Lock()
	docker.calls = nil
	docker.mu.Unlock()
	removeDesktopDrive(desktopDrivePrefix + "f54test-container")
	if cmd = strings.Join(docker.called("exec"), " "); cmd != "exec wrm-guacd rm -rf -- /tmp/wrm-drive-f54test-container" {
		t.Fatalf("in the container: %q", cmd)
	}
	docker.mu.Lock()
	docker.calls = nil
	docker.mu.Unlock()
	removeDesktopDrive(outside)
	removeDesktopDrive(desktopDrivePrefix + "x/../" + filepath.Base(young))
	v1454UseGuacd(t, "192.0.2.10:4822") // another machine
	removeDesktopDrive(young)
	if !exists(outside) || !exists(young) || docker.called("exec") != nil {
		t.Fatal("deleted something else")
	}
}
