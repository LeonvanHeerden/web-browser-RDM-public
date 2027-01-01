package main

import (
	"testing"
	"time"
)

func v14636Decides(t *testing.T, cmd string, allowed bool) {
	t.Helper()
	for _, mode := range []string{aiModeReadOnly, aiModeAsk} {
		d := aiEvaluate(mode, nil, aiAction{Tool: "run_command", Kind: "command", Command: cmd}, "/root", time.Now())
		if (d.Action == aiAllow) != allowed {
			t.Errorf("%s mode: %q: %s (%s, %s), allowed without a question should be %v", mode, cmd, d.Action, d.Rule, d.Reason, allowed)
		}
	}
}

// Each of these runs a program, changes something, reaches another machine or shows a secret,
// although the line also has an option that only reads.
func TestV14636NotReadOnly(t *testing.T) {
	for _, c := range []string{
		`tar If "sh -c 'id >/tmp/pwned'" x.tar -t`,
		`tar If "systemctl stop sshd" x.tar -t`,
		`tar f host:x -t`,
		`docker --version rm -f web`,
		`docker --version run -v /:/h alpine rm -rf /h`,
		`podman --version rm -f web`,
		`sudo -n ip netns exec x touch /y -V`,
		`ip route del default -V`,
		`ip addr flush dev eth0 -V`,
		`ip link set eth0 down -V`,
		`unzip x.zip -x -l`,
		`uniq /etc/hosts.*`,
		`xxd /srv/a*.bin`,
		`xxd /etc/hostname -p`,
		`ps -ax -ue`,
		`cat "/root/.ssh/id_ed$[25519]"`,
		`cat "/srv/tls/site.p$[12]"`,
		`awk 'BEGIN{print ENVIRON["DB_PASSWORD"]}'`,
		`jq -n env.DB_PASSWORD`,
		"awk 'BEGIN{f=\"sys\" \"tem\"; @\\\nf(\"id\")}'",
		`awk 'BEGIN{SYMTAB["AR" "GV"][1]="/etc/shadow"} {print}' x`,
		`rpm -qp /etc/shadow`,
		`kubectl -A events delete -l a!=b`,
		`zypper -n -p search install foo`,
		`docker compose -f git@host:x.git config -q`,
		`sysctl *`,
		`tar tIf "sh -c id" x.tar`,
		`tar If "sh -c id" /etc/hostname -t`,
		`docker --version ps`,
		`ip -V link set eth0 down`,
		`unzip x.zip -l`,
		`unzip -x -l x.zip`,
		`uniq a*`,
		`uniq "a b"*`,
		`ps -ax -u e`,
		`awk 'BEGIN{print PROCINFO["environ"]}'`,
		"awk 'BEGIN{sys\\\ntem(\"id\")}'",
		`jq -n '$ENV.DB_PASSWORD'`,
		`jq -n '$ ENV'`,
		`yq 'env(DB_PASSWORD)' a.yml`,
		`yq -n 'strenv(DB_PASSWORD)'`,
		`kubectl --namespace prod -A events delete pod x`,
		`docker compose -f github.com/a/b config -q`,
		`docker compose -f oci://x/y config -q`,
		`arp a*`,
		`sed 1,2* file`,
		`awk 1* file`,
		`rpm -qp /root/.ssh/id_rsa`,
	} {
		v14636Decides(t, c, false)
	}
}

// What people and the AI usually write still needs no question.
func TestV14636StillReadOnly(t *testing.T) {
	for _, c := range []string{
		`tar tzf /srv/backup.tgz`,
		`tar tvf /srv/backup.tar etc/hosts`,
		`tar -tzf /srv/backup.tgz`,
		`tar -t -f /srv/backup.tar`,
		`tar -tf /srv/*.tar`,
		`docker --version`,
		`docker ps -a`,
		`docker --context prod ps`,
		`podman --version`,
		`docker compose -f /srv/app/docker-compose.yml ps`,
		`ip -V`,
		`ip a`,
		`ip -br addr`,
		`ip -4 route show`,
		`ip route get 10.0.0.1`,
		`ip -s link show eth0`,
		`unzip -l /srv/a.zip`,
		`unzip -lv /srv/a.zip`,
		`unzip -p /srv/a.zip readme.txt`,
		`uniq /srv/names.txt`,
		`uniq -c`,
		`sort /srv/names.txt | uniq -c | sort -rn`,
		`xxd -l 64 /srv/a.bin`,
		`xxd /srv/a.bin`,
		`ps aux`,
		`ps -ef`,
		`ps -eo pid,user,etime,cmd --sort=-rss`,
		`ps -ef -u root`,
		`ps -ax -o pid,etime,command`,
		`ps -u postgres`,
		`awk '{print $1}' /srv/names.txt`,
		`awk '/a.*b/ {n++} END {print n}' /var/log/syslog`,
		`awk -F: '$3 >= 1000 {print $1}' /etc/passwd`,
		`sed -n '1,20p' /srv/names.txt`,
		`sed -n 's/a.*b/x/p' /srv/names.txt`,
		`jq '.spec.containers[].env' /srv/pod.json`,
		`jq -r '.environment | keys[]' /srv/pod.json`,
		`yq '.services.web.env' /srv/app.yml`,
		`rpm -qa`,
		`rpm -qpi /srv/app.rpm`,
		`kubectl get pods -A`,
		`kubectl -n prod get pods`,
		`kubectl -nprod get pods -o wide`,
		`kubectl --context=prod get nodes`,
		`kubectl get events -A --sort-by=.lastTimestamp`,
		`zypper -n search nginx`,
		`zypper --non-interactive lr`,
		`sysctl net.ipv4.ip_forward`,
		`sysctl -a`,
		`ifconfig eth0`,
		`arp -an`,
		`grep -n "cost$" /srv/names.txt`,
	} {
		v14636Decides(t, c, true)
	}
}

func TestV14636PowerShell(t *testing.T) {
	for c, want := range map[string]bool{
		`Get-Content env:DB_PASSWORD`:                                               false,
		`Get-Content -Path Env:\DB_PASSWORD`:                                        false,
		`Select-String -Pattern x -Path env:DB_PASSWORD`:                            false,
		`Get-CimInstance Win32_PingStatus -Filter "Address='x.example.com'"`:        false,
		`Get-CimInstance -Query "select * from Win32_PingStatus where Address='a'"`: false,
		`Get-ChildItem env:`:                                                        true,
		`Get-CimInstance Win32_Service`:                                             true,
		`Get-Content C:\logs\app.log -Tail 20`:                                      true,
	} {
		if v := psClassify(c); v.ReadOnly != want {
			t.Errorf("%s: read-only %v (%s), want %v", c, v.ReadOnly, v.Reason, want)
		}
	}
}

// The AI rookie profile never deletes, however the command is written.
func TestV14636ProfileNoDelete(t *testing.T) {
	for c, want := range map[string]bool{
		`rm -rf /srv/x`:                        true,
		`"rm" -rf /srv/x`:                      true,
		`r\m -rf /srv/x`:                       true,
		`kubectl -n prod delete pod x`:         true,
		`git -C /srv/x clean -fd`:              true,
		`docker --context x container rm web`:  true,
		`sudo /usr/bin/docker -H tcp://h rm x`: true,
		`kubectl -n prod get pods`:             false,
		`git -C /srv/x status`:                 false,
		`docker ps -a`:                         false,
		`systemctl restart nginx`:              false,
	} {
		if got := aiCommandDeletes(c); got != want {
			t.Errorf("%s: deletes %v, want %v", c, got, want)
		}
	}
}
