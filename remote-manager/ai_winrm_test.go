package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPSClassify(t *testing.T) {
	ro := []string{
		"Get-Service",
		"Get-Service -Name 'W32Time' | Format-List *",
		"Get-WinEvent -LogName System -MaxEvents 20 | Select-Object TimeCreated, Id, Message",
		"Get-ChildItem C:\\IR -Recurse -Filter *.log | Sort-Object LastWriteTime | Select-Object -Last 5",
		"sc.exe query winrm",
		"net localgroup",
		"Get-Content 'C:\\IR\\a b.log' -Tail 50",
		"ipconfig /all",
	}
	for _, c := range ro {
		if v := psClassify(c); !v.ReadOnly {
			t.Errorf("%q should be read-only: %s", c, v.Reason)
		}
	}
	change := []string{
		"Stop-Service W32Time",
		"Get-Service | Stop-Service",
		"Get-Service; Restart-Service W32Time",
		"$s = Get-Service",
		"Get-Service | Where-Object { $_.Status -eq 'Running' }",
		"Get-Content (Remove-Item C:\\x)",
		"Get-Item \"$env:TEMP\"",
		"Get-Service -ComputerName other",
		"sc config winrm start= auto",
		"net user bob Secret1 /add",
		"net localgroup administrators bob",
		"Invoke-Expression 'Get-Service'",
		"& 'C:\\x.exe'",
		"Get-Service > C:\\out.txt",
		"C:\\tools\\x.exe",
		"Microsoft.PowerShell.Management\\Stop-Service x",
		"Get-Service 'unbalanced",
	}
	for _, c := range change {
		if v := psClassify(c); v.ReadOnly {
			t.Errorf("%q must not be read-only", c)
		}
	}
}

func TestPSPolicy(t *testing.T) {
	now := time.Now()
	cases := []struct {
		mode, cmd, want, rule string
	}{
		{aiModeReadOnly, "Get-Service", aiAllow, "readonly"},
		{aiModeReadOnly, "Restart-Service W32Time", aiDeny, "mode"},
		{aiModeAsk, "Restart-Service W32Time", aiApprove, "ask"},
		{aiModeAsk, "Format-Volume -DriveLetter D", aiDeny, "ps_disk"},
		{aiModeAsk, "Clear-EventLog -LogName Security", aiDeny, "ps_eventlog"},
		{aiModeAsk, "wevtutil cl System", aiDeny, "ps_eventlog"},
		{aiModeAsk, "vssadmin delete shadows /all /quiet", aiDeny, "ps_recovery"},
		{aiModeAsk, "Remove-Item C:\\ -Recurse -Force", aiDeny, "ps_rmroot"},
		{aiModeAsk, "Remove-Item 'C:\\Windows' -Recurse", aiDeny, "ps_rmroot"},
		{aiModeAsk, "Remove-Item C:\\IR\\old.log", aiApprove, "ask"},
		{aiModeAsk, "Disable-PSRemoting -Force", aiDeny, "ps_winrm"},
		{aiModeAsk, "Stop-Service WinRM", aiDeny, "ps_winrm"},
	}
	for _, c := range cases {
		d := aiEvaluate(c.mode, nil, aiAction{Tool: "run_powershell", Kind: "powershell", Command: c.cmd}, "", now)
		if d.Action != c.want || d.Rule != c.rule {
			t.Errorf("%s %q: got %s/%s, want %s/%s (%s)", c.mode, c.cmd, d.Action, d.Rule, c.want, c.rule, d.Reason)
		}
	}
	auto := &aiAutoLimits{Allow: []string{"Restart-Service W32Time"}, Deny: []string{"*Spooler*"}, Until: now.Add(time.Hour), MaxActions: 10}
	if d := aiEvaluatePS(aiModeAuto, auto, "Restart-Service W32Time", now); d.Action != aiAllow {
		t.Errorf("allow list: %+v", d)
	}
	if d := aiEvaluatePS(aiModeAuto, auto, "Restart-Service W32Time; Remove-Item C:\\x", now); d.Action != aiApprove {
		t.Errorf("a second statement must not ride on the allow list: %+v", d)
	}
	if d := aiEvaluatePS(aiModeAuto, auto, "Restart-Service Spooler", now); d.Action != aiDeny {
		t.Errorf("deny list: %+v", d)
	}
}

func TestWinPlanQuoting(t *testing.T) {
	s := &aiSession{win: true}
	pl, err := s.planWindows("win_event_log", aiToolInput{Log: "System", Grep: "x'); Remove-Item C:\\ ;('", Level: "error"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(pl.Script, `'x''); Remove-Item C:\ ;('''`) {
		t.Fatalf("grep is not quoted: %s", pl.Script)
	}
	pl, _ = s.planWindows("win_services", aiToolInput{Name: "x$(Stop-Service y)"})
	if strings.Count(pl.Script, `x$(Stop-Service y)`) != strings.Count(pl.Script, `'x$(Stop-Service y)'`) {
		t.Fatalf("a service name must only appear in single quotes: %s", pl.Script)
	}
	if _, err := s.planWindows("win_event_log", aiToolInput{Log: "System'; Remove-Item x"}); err == nil {
		t.Fatal("a bad log name must be refused")
	}
	if _, err := s.planWindows("win_files", aiToolInput{Path: "/etc/passwd"}); err == nil {
		t.Fatal("a Linux path must be refused")
	}
	pl, err = s.planWindows("win_files", aiToolInput{Path: "C:/IR", Grep: "failed"})
	if err != nil || pl.Act.Path != `C:\IR` || !strings.Contains(pl.Script, "Select-String") {
		t.Fatalf("win_files: %v %+v", err, pl)
	}
	if why := aiReadDenied(`C:\Windows\System32\config\SAM`); why == "" {
		t.Fatal("the SAM hive must be a sensitive file")
	}
	if why := aiReadDenied(`C:\IR\report.log`); why != "" {
		t.Fatalf("a log is not sensitive: %s", why)
	}
	pl, _ = s.planWindows("win_security_check", aiToolInput{Updates: true})
	if pl.Timeout < 5*time.Minute || !strings.Contains(pl.Script, "CreateUpdateSearcher") {
		t.Fatal("the update search needs a longer time limit")
	}
	for _, spec := range aiWinTools {
		if spec.Kind == "read" {
			if pl, err := s.planWindows(spec.Def.Name, aiToolInput{Path: `C:\IR`}); err != nil || pl.Act.Kind != "read" {
				t.Errorf("%s: %v", spec.Def.Name, err)
			}
		}
	}
	lin := &aiSession{}
	rc, _ := aiToolSpecFor("run_command")
	ps, _ := aiToolSpecFor("run_powershell")
	if s.aiWinMismatch(rc) == "" || s.aiWinMismatch(ps) != "" || lin.aiWinMismatch(ps) == "" || lin.aiWinMismatch(rc) != "" {
		t.Fatal("tool sets are not separated by the server's system")
	}
}

func TestWinrmSplitUser(t *testing.T) {
	for _, c := range []struct{ in, dom, user, wantDom string }{
		{`CORP\admin`, "", "admin", "CORP"},
		{`admin`, "CORP", "admin", "CORP"},
		{`.\admin`, "", "admin", ""},
		{`admin@corp.example.com`, "", "admin@corp.example.com", ""},
		{`OTHER\admin`, "CORP", "admin", "CORP"},
	} {
		u, d := winrmSplitUser(c.in, c.dom)
		if u != c.user || d != c.wantDom {
			t.Errorf("%q/%q: got %q %q", c.in, c.dom, u, d)
		}
	}
}

// decodePS checks the short bootstrap command line and decodes the script that came on
// standard input (the Send streams of one command): the wrapper and the user's script.
func decodePS(t *testing.T, args, stdin string) string {
	if !strings.Contains(args, "-EncodedCommand "+psEncode(psBootstrap)) {
		t.Fatalf("not the bootstrap command line: %s", args)
	}
	b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(stdin), ""))
	if err != nil {
		t.Fatal(err)
	}
	outer := string(b)
	// the user's script is base64 inside the wrapper
	const mark = "FromBase64String('"
	j := strings.Index(outer, mark)
	if j < 0 {
		t.Fatalf("the script is not base64-wrapped: %s", outer)
	}
	inner := outer[j+len(mark):]
	inner = inner[:strings.Index(inner, "'")]
	in, err := base64.StdEncoding.DecodeString(inner)
	if err != nil {
		t.Fatal(err)
	}
	return outer + "\n" + string(in)
}

// sendStream returns the decoded stdin data of a Send request and whether it closes stdin.
func sendStream(t *testing.T, s string) (string, bool) {
	i := strings.Index(s, `<rsp:Stream Name="stdin"`)
	if i < 0 {
		t.Fatalf("no stdin stream: %s", s)
	}
	tag := s[i : i+strings.Index(s[i:], ">")+1]
	data := s[i+len(tag) : i+strings.Index(s[i:], "</rsp:Stream>")]
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), strings.Contains(tag, `End="true"`)
}

// a fake WS-Management endpoint: Create, Command, one timed-out Receive, output, Delete
func TestWinrmRunFake(t *testing.T) {
	winrmTestNoAuth = true
	defer func() { winrmTestNoAuth = false }()
	var mu sync.Mutex
	var actions []string
	var script, cmdArgs, stdin string
	receives := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s := string(body)
		mu.Lock()
		defer mu.Unlock()
		act := s[strings.Index(s, "<a:Action"):]
		act = act[strings.Index(act, ">")+1 : strings.Index(act, "</a:Action>")]
		actions = append(actions, act[strings.LastIndex(act, "/")+1:])
		w.Header().Set("Content-Type", "application/soap+xml;charset=UTF-8")
		switch {
		case strings.HasSuffix(act, "/Create"):
			io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell"><s:Body><rsp:Shell><rsp:ShellId>SHELL-1</rsp:ShellId></rsp:Shell></s:Body></s:Envelope>`)
		case strings.HasSuffix(act, "/Command"):
			a := s[strings.Index(s, "<rsp:Arguments>")+len("<rsp:Arguments>") : strings.Index(s, "</rsp:Arguments>")]
			cmdArgs = a
			io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell"><s:Body><rsp:CommandResponse><rsp:CommandId>CMD-1</rsp:CommandId></rsp:CommandResponse></s:Body></s:Envelope>`)
		case strings.HasSuffix(act, "/Send"):
			d, end := sendStream(t, s)
			stdin += d
			if end {
				script = decodePS(t, cmdArgs, stdin)
			}
			io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body/></s:Envelope>`)
		case strings.HasSuffix(act, "/Receive"):
			receives++
			if receives == 1 {
				w.WriteHeader(500)
				io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><s:Fault><s:Reason><s:Text xml:lang="en-US">The WS-Management service cannot complete the operation within the time specified in OperationTimeout.</s:Text></s:Reason><s:Detail><f:WSManFault xmlns:f="http://schemas.microsoft.com/wbem/wsman/1/wsmanfault" Code="2150858793"/></s:Detail></s:Fault></s:Body></s:Envelope>`)
				return
			}
			out := base64.StdEncoding.EncodeToString([]byte("Status   Name\r\nRunning  W32Time\r\n"))
			io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell"><s:Body><rsp:ReceiveResponse><rsp:Stream Name="stdout" CommandId="CMD-1">`+out+`</rsp:Stream><rsp:Stream Name="stdout" CommandId="CMD-1" End="true"></rsp:Stream><rsp:CommandState CommandId="CMD-1" State="http://schemas.microsoft.com/wbem/wsman/1/windows/shell/CommandState/Done"><rsp:ExitCode>3</rsp:ExitCode></rsp:CommandState></rsp:ReceiveResponse></s:Body></s:Envelope>`)
		default:
			io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body/></s:Envelope>`)
		}
	}))
	defer srv.Close()
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	tg := winrmTarget{Host: host, User: "admin", Password: "x", Dial: func(ctx context.Context, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}}
	tg.Port = atoiOr(port, 0)
	// longer than one stdin chunk, so it takes several Send messages
	long := "Get-Service W32Time\n" + strings.Repeat("# padding to make the script long\n", 1000)
	out, code, err := winrmRunPS(context.Background(), tg, long, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if code != 3 || !strings.Contains(out, "Running  W32Time") || strings.Contains(out, "\r") {
		t.Fatalf("got %d %q", code, out)
	}
	if !strings.Contains(script, "Get-Service W32Time") || !strings.Contains(script, "Out-String") {
		t.Fatalf("the script was not wrapped: %s", script)
	}
	mu.Lock()
	got := strings.Join(actions, ",")
	mu.Unlock()
	if got != "Create,Command,Send,Send,Receive,Receive,Delete" {
		t.Fatalf("actions: %s", got)
	}
}

func TestPSClixml(t *testing.T) {
	in := `#< CLIXML
<Objs Version="1.1.0.1" xmlns="http://schemas.microsoft.com/powershell/2004/04"><S S="Error">Get-Item : not found_x000D__x000A_</S><S S="Progress">x</S></Objs>`
	if got := psClixmlText(in); !strings.Contains(got, "Get-Item : not found") || strings.Contains(got, "_x000") {
		t.Fatalf("got %q", got)
	}
	// what a program writes to stderr stands around the XML, and warnings are part of it
	objs := func(items string) string {
		return `<Objs Version="1.1.0.1" xmlns="http://schemas.microsoft.com/powershell/2004/04">` + items + `</Objs>`
	}
	for in, want := range map[string]string{
		"plain text\r\n": "plain text\r\n",
		"#< CLIXML\r\nfrom stderr\r\n" + objs(`<Obj S="progress" RefId="0"><S>Preparing</S></Obj>`):                                                           "from stderr",
		"before\r\n#< CLIXML\r\n" + objs(`<S S="warning">low &lt;disk&gt;</S><S S="verbose">v</S>`) + "after":                                                 "before\nWARNING: low <disk>\nVERBOSE: v\nafter",
		"#< CLIXML\r\n" + objs(`<S S="Error">one_x000D__x000A_</S>`) + "\r\n#< CLIXML\r\n" + objs(`<S S="Error">two</S>`) + "x < y":                           "one\ntwo\nx < y",
		"#< CLIXML\r\n" + objs(`<S S="warning">no setup_x005F_x64.dll,_x0009_100 &lt; 200 &amp; _xD83D__xDE00_ _x005F_x000D_</S>`):                            "WARNING: no setup_x64.dll,\t100 < 200 & 😀 _x000D_",
		"#< CLIXML\r\n" + objs(`<S S="verbose">one</S>tool: a < b & c failed`+"\r\n"+`<S S="verbose">tw`+"tool: x & y\r\n"+`o</S><S S="Error">  + three</S>`): "VERBOSE: one\ntool: a < b & c failed\nVERBOSE: twtool: x & y\r\no\n  + three",
		"#< CLIXML\r\n" + objs(`<Obj S="progress" RefId="0"><MS><Obj N="a" RefId="1"><S>x</S></Obj><S>y</S></MS></Obj><S S="Error">kept</S>`):                 "kept",
		"#< CLIXML\r\n" + `<Objs Version="1.1.0.1"><S S="Error">cut o`:                                                                                        "cut o",
	} {
		if got := psClixmlText(in); got != want {
			t.Errorf("%q: %q instead of %q", in, got, want)
		}
	}
}

// fakeWinRM is a WS-Management endpoint without authentication that runs nothing: it
// records the PowerShell scripts it receives and answers each with "ran <n>".
type fakeWinRM struct {
	mu      sync.Mutex
	scripts []string
	args    string
	stdin   string
	port    string
}

func (f *fakeWinRM) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.scripts...)
}

func startFakeWinRM(t *testing.T) *fakeWinRM {
	f, _ := startFakeWinRMServer(t, false)
	return f
}

// startFakeWinRMServer starts the fake WS-Management server over HTTP or, with useTLS,
// over HTTPS with a self-signed certificate.
func startFakeWinRMServer(t *testing.T, useTLS bool) (*fakeWinRM, *httptest.Server) {
	f := &fakeWinRM{}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		s := string(body)
		w.Header().Set("Content-Type", "application/soap+xml;charset=UTF-8")
		env := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:rsp="http://schemas.microsoft.com/wbem/wsman/1/windows/shell"><s:Body>`
		switch {
		case strings.Contains(s, "transfer/Create<"):
			io.WriteString(w, env+`<rsp:Shell><rsp:ShellId>S1</rsp:ShellId></rsp:Shell></s:Body></s:Envelope>`)
		case strings.Contains(s, "shell/Command<"):
			a := s[strings.Index(s, "<rsp:Arguments>")+len("<rsp:Arguments>") : strings.Index(s, "</rsp:Arguments>")]
			f.mu.Lock()
			f.args, f.stdin = a, ""
			f.mu.Unlock()
			io.WriteString(w, env+`<rsp:CommandResponse><rsp:CommandId>C1</rsp:CommandId></rsp:CommandResponse></s:Body></s:Envelope>`)
		case strings.Contains(s, "shell/Send<"):
			d, end := sendStream(t, s)
			f.mu.Lock()
			f.stdin += d
			if end {
				f.scripts = append(f.scripts, decodePS(t, f.args, f.stdin))
			}
			f.mu.Unlock()
			io.WriteString(w, env+`</s:Body></s:Envelope>`)
		case strings.Contains(s, "shell/Receive<"):
			f.mu.Lock()
			n := len(f.scripts)
			f.mu.Unlock()
			out := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("ran %d\r\n", n)))
			io.WriteString(w, env+`<rsp:ReceiveResponse><rsp:Stream Name="stdout" CommandId="C1">`+out+`</rsp:Stream><rsp:CommandState CommandId="C1" State="http://schemas.microsoft.com/wbem/wsman/1/windows/shell/CommandState/Done"><rsp:ExitCode>0</rsp:ExitCode></rsp:CommandState></rsp:ReceiveResponse></s:Body></s:Envelope>`)
		default:
			io.WriteString(w, env+`</s:Body></s:Envelope>`)
		}
	}))
	if useTLS {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	_, f.port, _ = net.SplitHostPort(srv.Listener.Addr().String())
	return f, srv
}

// MCP on a Windows server: the RDP connection with WinRM is offered, the Windows tools run,
// changes wait for the user's approval and destructive cmdlets are refused.
func TestMCPWindowsWinRM(t *testing.T) {
	winrmTestNoAuth = true
	defer func() { winrmTestNoAuth = false }()
	e := newMCPEnv(t)
	f := startFakeWinRM(t)
	res, err := db.Exec(`INSERT INTO connections (name, protocol, host, username, auth_method, password, user_id, options) VALUES (?,?,?,?,?,?,?,?)`,
		"demo-win", "RDP", "127.0.0.1", "admin", "PASSWORD", encryptValue("demo-Pass-1"), e.user.userID, `{"winrm":"http","winrm_port":"`+f.port+`","domain":"DEMO"}`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	e.connID = int(id)
	tok, _ := e.pat("ask", []string{"read_logs", "run_with_approval"}, nil)
	c := e.client(tok)
	c.initialize(false)
	names := strings.Join(c.toolNames(), ",")
	for _, n := range []string{"win_event_log", "win_files", "win_security_check", "run_powershell"} {
		if !strings.Contains(names, n) {
			t.Fatalf("%s is not offered: %s", n, names)
		}
	}
	sid := c.open("demo-win")
	s := mcpSessionOf(sid)
	if s == nil || !s.win {
		t.Fatal("the session is not a Windows session")
	}
	text, isErr := c.call("win_services", map[string]interface{}{"session_id": sid, "filter": "problems"})
	if isErr || !strings.Contains(text, "ran ") {
		t.Fatalf("win_services: %s", text)
	}
	if text, isErr = c.call("run_command", map[string]interface{}{"session_id": sid, "command": "uptime"}); !isErr || !strings.Contains(text, "Windows server") {
		t.Fatalf("an SSH tool on Windows: %s", text)
	}
	before := len(f.all())
	if text, isErr = c.call("run_powershell", map[string]interface{}{"session_id": sid, "script": "Clear-EventLog -LogName Security", "reason": "x"}); !isErr || !strings.Contains(text, "blocked") {
		t.Fatalf("destructive: %s", text)
	}
	if len(f.all()) != before || pendingOf(s) != nil {
		t.Fatal("a blocked script ran or asked")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		text, isErr = c.call("run_powershell", map[string]interface{}{"session_id": sid, "script": "Restart-Service W32Time", "reason": "time drift"})
	}()
	a := (&aiEnv{t: t}).waitApproval(s)
	if len(f.all()) != before {
		t.Fatal("the change ran before the approval")
	}
	if code, v := e.user.aiDo("POST", fmt.Sprintf("/api/ai/sessions/%d/approvals/%s", s.ID, a.ID), map[string]interface{}{"decision": "approve"}); code != 200 {
		t.Fatalf("approve: %d %v", code, v)
	}
	wg.Wait()
	all := f.all()
	if isErr || len(all) != before+1 || !strings.Contains(all[len(all)-1], "Restart-Service W32Time") {
		t.Fatalf("approved script: %v %s", isErr, text)
	}
	if mcpAuditCount("ai.approved", "") == 0 {
		t.Error("the approval is not audited")
	}
}
