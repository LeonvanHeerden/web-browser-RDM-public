package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// f632Import reads a file without storing anything.
func f632Import(t *testing.T, format, text string) (map[string]string, *importResult, error) {
	t.Helper()
	im := newImporter(1)
	im.dry = true
	res, err := importAuto(im, format, []byte(text), "", "f")
	got := map[string]string{}
	for _, it := range im.items {
		got[it.c.Name] = it.c.Username + "@" + it.c.Host + " via " + it.jumpName
	}
	return got, res, err
}

func f632Expect(t *testing.T, got map[string]string, want ...string) {
	t.Helper()
	if len(got) != len(want)/2 {
		t.Errorf("%d connections, expected %d: %q", len(got), len(want)/2, got)
	}
	for i := 0; i < len(want); i += 2 {
		if got[want[i]] != want[i+1] {
			t.Errorf("%s: %q, expected %q", want[i], got[want[i]], want[i+1])
		}
	}
}

func TestV14632SSHConfigAsSSHReadsIt(t *testing.T) {
	newTestServer(t)
	got, res, err := f632Import(t, "sshconfig", `
Host bastion
  HostName 203.0.113.5
  Port 2222
  User ops
Host web
  HostName 10.0.0.5
  ProxyJump ops@bastion
Host api
  ProxyJump deploy@bastion
Host db
  ProxyJump ssh://admin@gate.example.com:2200
Host *.corp !gw.corp
  User corpuser
Host gw.corp
  HostName 203.0.113.9
Host x.corp
Host app1 app2
  HostName 10.0.0.%h
Host node node.example.com
  HostName 10.0.0.9
Host viaalias
  ProxyCommand /usr/bin/ssh -q -o StrictHostKeyChecking=yes node.example.com -W %h:%p
Host vianc
  ProxyCommand ssh bastion nc %h %p 2>/dev/null
Host viaother
  ProxyCommand corkscrew proxy 8080 %h %p
Host six
  HostName 2001:db8::7
  Port 2022
# `+strings.Repeat("x", 2<<20)+`
Host last
Host *
  User everybody
`)
	if err != nil {
		t.Fatal(err)
	}
	f632Expect(t, got,
		"bastion", "ops@203.0.113.5:2222 via ",
		"web", "everybody@10.0.0.5 via bastion",
		"api", "everybody@api via deploy@bastion",
		"deploy@bastion", "deploy@203.0.113.5:2222 via ",
		"db", "everybody@db via ssh://admin@gate.example.com:2200",
		"ssh://admin@gate.example.com:2200", "admin@gate.example.com:2200 via ",
		"gw.corp", "everybody@203.0.113.9 via ",
		"x.corp", "corpuser@x.corp via ",
		"app1", "everybody@10.0.0.app1 via ",
		"app2", "everybody@10.0.0.app2 via ",
		"node", "everybody@10.0.0.9 via ",
		"viaalias", "everybody@viaalias via node",
		"vianc", "everybody@vianc via bastion",
		"viaother", "everybody@viaother via ",
		"six", "everybody@[2001:db8::7]:2022 via ",
		"last", "everybody@last via ",
	)
	notes := fmt.Sprint(res.Notes)
	for _, w := range []string{"another name for node", "corkscrew"} {
		if !strings.Contains(notes, w) {
			t.Errorf("no note with %q: %s", w, notes)
		}
	}
	for cmd, want := range map[string]string{
		"ssh -W %h:%p bastion": "bastion", "ssh bastion -W %h:%p": "bastion", "ssh -q bastion -W %h:%p": "bastion",
		"ssh -W [%h]:%p -p 2200 -l ops gate": "ops@gate:2200", "ssh -p2200 ops@gate -W %h:%p": "ops@gate:2200", "ssh gate": "", "ssh -J a b -W %h:%p": "", "nc %h %p": "",
	} {
		if got := proxyCommandJump(cmd); got != want {
			t.Errorf("%q leads to %q, expected %q", cmd, got, want)
		}
	}
	for _, x := range []struct {
		pattern, name string
		want          bool
	}{{"*", "", true}, {"*.corp", "a.corp", true}, {"*.corp", "a.corp.x", false}, {"a?c", "abc", true}, {"a?c", "ac", false}, {"*a*b*", "xxaxxbxx", true}, {"*a*b", "ab", true}, {"[ab]", "a", false}, {"a", "a", true}, {"a*", "b", false}} {
		if sshMatch(x.pattern, x.name) != x.want {
			t.Errorf("%q matches %q: %v", x.pattern, x.name, !x.want)
		}
	}
}

func TestV14632ImportKeepsWhatTheFileSays(t *testing.T) {
	newTestServer(t)
	const head = `<Connections ConfVersion="2.6" EncryptionEngine="AES" BlockCipherMode="GCM">`
	got, _, err := f632Import(t, "mremoteng", head+`<Node Type="Connection" Protocol="SSH2" Name="v6" Hostname="2001:db8::5" Port="2222" Username="u"/>`+
		`<Node Type="Connection" Protocol="SSH2" Name="v6d" Hostname="2001:db8::5" Port="22" Username="u"/></Connections>`)
	if err != nil {
		t.Fatal(err)
	}
	f632Expect(t, got, "v6", "u@[2001:db8::5]:2222 via ", "v6d", "u@2001:db8::5 via ")
	got, _, _ = f632Import(t, "rdm-csv", "Name,Host,ConnectionType,Port\nv6,2001:db8::5,SSHShell,2222\nn,h:2200,SSHShell,2222\n")
	f632Expect(t, got, "v6", "@[2001:db8::5]:2222 via ", "n", "@h:2200 via ")
	for host, want := range map[string]string{"2001:db8::5": "[2001:db8::5]:22", "[2001:db8::5]": "[2001:db8::5]:22", "[2001:db8::5]:2222": "[2001:db8::5]:2222", "h": "h:22", "h:2200": "h:2200"} {
		if got := ensurePort(host, "SSH"); got != want {
			t.Errorf("%s is dialled at %s, expected %s", host, got, want)
		}
	}

	// mRemoteNG writes its CSV without quoting.
	im := newImporter(1)
	im.dry = true
	if _, err := importMRemoteNGCSV(im, "Name;Id;Parent;NodeType;Username;Password;Hostname;Protocol\r\n"+
		"a;1;;Connection;u;\"Pa55;10.0.0.1;SSH2\r\nb;2;;Connection;u;p\"w;10.0.0.2;SSH2\r\nc;3;;Connection;u;\"q\";10.0.0.3;SSH2\r\n"); err != nil || len(im.items) != 3 ||
		im.items[0].c.Password != `"Pa55` || im.items[1].c.Password != `p"w` || im.items[2].c.Password != `"q"` {
		t.Errorf("%d connections, %v", len(im.items), err)
	}
	// The same file after a spreadsheet saved it.
	im = newImporter(1)
	im.dry = true
	if _, err := importMRemoteNGCSV(im, "Name;Id;Parent;NodeType;Username;Password;Hostname;Protocol\n"+
		"a;1;;Connection;u;\"Pa;55\";10.0.0.1;SSH2\nb;2;;Connection;u;pw;10.0.0.2;SSH2\n"); err != nil || len(im.items) != 2 || im.items[0].c.Password != "Pa;55" {
		t.Errorf("%d connections, %v", len(im.items), err)
	}

	got, res, err := f632Import(t, "winscp", "[Sessions\\%EF%BB%BFUred/%EF%BB%BFPoslu%C5%BEitelj]\r\nHostName=10.0.0.1\r\nUserName=%EF%BB%BFpero%C5%BE\r\nFSProtocol=2\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Preview) != 1 || strings.Contains(res.Preview[0].Name+res.Preview[0].Folder+res.Preview[0].Username, "\ufeff") {
		t.Errorf("WinSCP names: %q %+v", got, res.Preview)
	}
}

// An old confCons.xml (AES-CBC) has no checksum: one wrong password in 256 looks right.
func TestV14632OldMRemoteNGWrongMasterPassword(t *testing.T) {
	newTestServer(t)
	accepted := 0
	for i := range 1500 {
		x := `<Connections ConfVersion="2.5" Protected="` + mrEncryptCBC("ThisIsProtected", "right-master") + `"><Node Type="Connection" Protocol="SSH2" Name="n" Hostname="h" Username="u" Password="` + mrEncryptCBC("pw", "right-master") + `"/></Connections>`
		im := newImporter(1)
		im.dry = true
		if _, err := importMRemoteNGWith(im, []byte(x), fmt.Sprintf("wrong-%d", i)); err == nil {
			accepted++
		}
		if i == 0 {
			im = newImporter(1)
			im.dry = true
			if _, err := importMRemoteNGWith(im, []byte(x), "right-master"); err != nil || im.items[0].c.Password != "pw" {
				t.Fatalf("the right password: %v", err)
			}
		}
	}
	if accepted > 0 {
		t.Errorf("%d of 1500 wrong master passwords accepted", accepted)
	}
}

func TestV14632ImportStoresAllOrNothing(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-i-user", false)
	count := func(table string) (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE user_id=?`, u.userID).Scan(&n)
		return n
	}
	proxies := func() (n int) {
		db.QueryRow(`SELECT COUNT(*) FROM proxies WHERE owner_id=?`, u.userID).Scan(&n)
		return n
	}
	putty := "Windows Registry Editor Version 5.00\n\n[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\%s]\n\"HostName\"=\"h\"\n\"Protocol\"=\"ssh\"\n\"ProxyMethod\"=dword:00000002\n\"ProxyHost\"=\"proxy.example.com\"\n\"ProxyPort\"=dword:00000438\n"
	for name, x := range map[string]struct{ trigger, source, body string }{
		"a folder":     {`BEFORE INSERT ON folders WHEN NEW.name='two'`, "mremoteng", `<Connections ConfVersion="2.6"><Node Type="Connection" Protocol="SSH2" Name="n1" Hostname="h1"/><Node Type="Container" Name="one"><Node Type="Container" Name="two"><Node Type="Connection" Protocol="SSH2" Name="n2" Hostname="h2"/></Node></Node></Connections>`},
		"a connection": {`BEFORE INSERT ON connections WHEN NEW.name='n2'`, "sshconfig", "Host n1\nHost n2\n ProxyJump n1\n"},
		"a jump host":  {`BEFORE UPDATE OF jump_conn_id ON connections`, "sshconfig", "Host n1\nHost n2\n ProxyJump n1\n"},
		"a tunnel":     {`BEFORE INSERT ON connection_tunnels`, "sshconfig", "Host n1\nHost n2\n LocalForward 8080 db:80\n"},
		"with a proxy": {`BEFORE INSERT ON connections`, "putty", fmt.Sprintf(putty, "s1")},
	} {
		if _, err := db.Exec(`CREATE TRIGGER f632_import ` + x.trigger + ` BEGIN SELECT RAISE(ABORT,'disk full'); END`); err != nil {
			t.Skip("needs SQLite: ", err)
		}
		var out map[string]interface{}
		code := u.jsonDo("POST", "/api/config/import/"+x.source, map[string]string{"xml": x.body, "text": x.body}, &out)
		db.Exec(`DROP TRIGGER f632_import`)
		if code != 503 || count("connections")+count("folders")+count("connection_tunnels")+proxies() != 0 {
			t.Errorf("%s not stored: %d %v; %d connections, %d folders, %d tunnels, %d proxies are there", name, code, out, count("connections"), count("folders"), count("connection_tunnels"), proxies())
		}
	}
	// Everything at once, with folders below each other, a jump host defined later and a chain of them.
	x := `<Connections ConfVersion="2.6"><Node Type="Container" Name="A"><Node Type="Container" Name="B"><Node Type="Connection" Protocol="SSH2" Name="n1" Hostname="h1" SSHTunnelConnectionName="n2"/></Node>` +
		`<Node Type="Connection" Protocol="SSH2" Name="n2" Hostname="h2" SSHTunnelConnectionName="n3"/></Node><Node Type="Connection" Protocol="SSH2" Name="n3" Hostname="h3" SSHTunnelConnectionName="n1"/>` +
		`<Node Type="Connection" Protocol="SSH2" Name="n4" Hostname="h4" SSHTunnelConnectionName="n4"/><Node Type="Connection" Protocol="RDP" Name="r" Hostname="r"/><Node Type="Connection" Protocol="SSH2" Name="n5" Hostname="h5" SSHTunnelConnectionName="r"/></Connections>`
	for i := range 2 {
		var res importResult
		if code := u.jsonDo("POST", "/api/config/import/mremoteng", map[string]string{"xml": x}, &res); code != 200 {
			t.Fatalf("import: %d", code)
		}
		if want := [][4]int{{6, 2, 2, 0}, {0, 0, 0, 6}}[i]; [4]int{res.Imported, res.Folders, res.Jumps, len(res.Skipped)} != want {
			t.Errorf("run %d: %+v", i, res)
		}
	}
	n1, n2 := connByName(t, u.userID, "n1"), connByName(t, u.userID, "n2")
	if derefInt(n1.JumpID) != n2.ID || derefInt(n2.JumpID) != connByName(t, u.userID, "n3").ID || folderPathOf(u.userID, n1.FolderID) != "A / B" || connByName(t, u.userID, "n3").JumpID != nil {
		t.Errorf("n1 %+v, n2 %+v", n1, n2)
	}
}

func TestV14632ImportLimits(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "f632-m-user", false)
	peak := func(run func()) (mb uint64) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		before := m.HeapAlloc
		var stop atomic.Bool
		most := make(chan uint64)
		go func() {
			var top uint64
			for !stop.Load() {
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				top = max(top, m.HeapAlloc)
				time.Sleep(5 * time.Millisecond)
			}
			most <- top
		}()
		run()
		stop.Store(true)
		return (max(<-most, before) - before) >> 20
	}
	const size = 4 << 20
	fill := func(head, line, tail string) string {
		return head + strings.Repeat(line, size/len(line)) + tail
	}
	long := strings.Repeat("a", 1<<20)
	xmlHead := `<Connections ConfVersion="2.6" EncryptionEngine="AES" BlockCipherMode="GCM">`
	for name, x := range map[string][2]string{
		"one long folder name for every connection": {"mremoteng", fill(xmlHead+`<Node Type="Container" Name="`+long+`"><Node Type="Container" Name="b">`, `<Node Type="Connection" Protocol="SSH2" Hostname="h"/>`, `</Node></Node></Connections>`)},
		"empty nodes":              {"mremoteng", fill(xmlHead, `<Node/>`, `</Connections>`)},
		"nodes in nodes":           {"mremoteng", fill(xmlHead, `<Node>`, ``)},
		"a long name in a table":   {"mremoteng-csv", fill("Name;Id;Parent;NodeType;Protocol;Hostname\n"+long+";A;;Container;;\nb;B;A;Container;;\n", "n;1;B;Connection;SSH2;h\n", "")},
		"empty lines in a table":   {"rdm-csv", fill("Name,Host,ConnectionType\n", "a\n", "")},
		"servers of RDCMan":        {"rdcman", fill(`<RDCMan><file>`, `<server/>`, `</file></RDCMan>`)},
		"sections":                 {"winscp", fill("[Sessions\\a]\n", "[]\n", "")},
		"many hosts":               {"sshconfig", fill("Host *\n", "Host abcdefg\n", "")},
		"many hosts and patterns":  {"sshconfig", fill("", "Host b*c*d*e*f\n", "Host z\n")},
		"many sessions of PuTTY":   {"putty", fill("REGEDIT4\n", "[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\a]\n", "")},
		"lines of a Windows .rdp":  {"rdp", fill("full address:s:h\n", "a:s:b\n", "")},
		"empty lines of MobaXterm": {"mobaxterm", fill("[Bookmarks]\n", "\n", "")},
	} {
		var err error
		start := time.Now()
		mb := peak(func() {
			im := newImporter(u.userID)
			im.dry = true
			_, err = importAuto(im, x[0], []byte(x[1]), "", "f")
		})
		t.Logf("%-42s %4d MB %6d ms: %v", name, mb, time.Since(start).Milliseconds(), err)
		if mb > 300 || time.Since(start) > 30*time.Second {
			t.Errorf("%s: a file of %d MB takes %d MB of memory and %s", name, size>>20, mb, time.Since(start))
		}
	}

	// Many different hosts, below the limit of connections.
	var b strings.Builder
	for i := range importMaxItems - 1 {
		fmt.Fprintf(&b, "Host host%d\n", i)
	}
	start := time.Now()
	if got, _, err := f632Import(t, "sshconfig", b.String()); err != nil || len(got) != importMaxItems-1 || time.Since(start) > 20*time.Second {
		t.Errorf("%d hosts after %s: %v", len(got), time.Since(start), err)
	}

	// Passwords that ask for the most work a file can name.
	pw := func(i int) string {
		return base64.StdEncoding.EncodeToString(append(make([]byte, 60), byte(i>>16), byte(i>>8), byte(i), 0))
	}
	file := func(iterations, passwords int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `<Connections ConfVersion="2.6" KdfIterations="%d" EncryptionEngine="AES" BlockCipherMode="GCM">`, iterations)
		for i := range passwords {
			fmt.Fprintf(&b, `<Node Type="Connection" Protocol="SSH2" Name="n%d" Hostname="h" Password="%s"/>`, i, pw(i))
		}
		return b.String() + `</Connections>`
	}
	im := newImporter(u.userID)
	start = time.Now()
	if _, err := importMRemoteNGWith(im, []byte(file(2_000_000_000, 3)), ""); err == nil || !strings.Contains(err.Error(), "iterations") || time.Since(start) > 5*time.Second {
		t.Errorf("2 billion iterations: %v after %s", err, time.Since(start))
	}
	// The browser went away: the rest is not decrypted.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	im = newImporter(u.userID)
	im.ctx = ctx
	start = time.Now()
	if _, err := importMRemoteNGWith(im, []byte(file(100_000, 900)), ""); err == nil || time.Since(start) > 10*time.Second {
		t.Errorf("after the request ended: %v after %s", err, time.Since(start))
	}
	var n int
	if db.QueryRow(`SELECT COUNT(*) FROM connections WHERE user_id=?`, u.userID).Scan(&n); n != 0 {
		t.Errorf("%d connections stored", n)
	}

	done, err := importSlot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := importSlot(ctx); err == nil {
		t.Error("two imports at a time")
	}
	done()
	done()
	if again, err := importSlot(context.Background()); err != nil {
		t.Error(err)
	} else {
		again()
	}
}
