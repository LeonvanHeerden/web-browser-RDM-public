package main

import (
	"strings"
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
		"echo \"$\\\n(id)\"",
		"cat /etc/shado$\\\n{Z}w",
		"cat /etc/shado$\\\n\\\n{Z}w",
		"echo $\\\nDB_PASSWORD",
		"cat $\\\n'/etc/shado\\x77'",
		"cat /etc/shado{v.\\\n.x}",
		"cat f |\\\n| touch x",
		"cat /etc/shado\x00w",
		`uniq -f 1*`,
		`xxd -l 6* f`,
		`sed -e s,a*,b,p f`,
		`sed --expression=s,a*,b,p f`,
		`awk -v x=* '{print}' f`,
		`awk -F x* '{print}' f`,
		`sudo -n -u n* cat x`,
		`nice -n 5* cat f`,
		`git -C a* status`,
		`sysctl -r k*`,
		`docker --context p* ps`,
		`kubectl -n d* get pods`,
		`smartctl -l s* /dev/sda`,
		`ps -eHm -U root`,
		`ps -eHT`,
		`ps -e --forest -m`,
		`ps -eS`,
		`ps -ev`,
		`docker top web -eHm`,
		`bzgrep "--label=x -e . /etc/shadow" /dev/null f.bz2`,
		`bzgrep -A "1 -e . /etc/shadow" /dev/null f.bz2`,
		`bzgrep -m 1 pat f.bz2`,
		`gawk 1 /inet/tcp/0/secret.example.com/80`,
		`gawk 1 //inet4/udp/0/secret.example.com/80`,
		`jq -n 'null//env.DB_PASSWORD'`,
		`jq -n '0-env.DB_PASSWORD'`,
		`tar tf b*.tar`,
		`tar -tf b*.tar`,
		`docker inspect -f '{{index .Config.Env 0}}' web`,
		`docker inspect -f '{{range .Config.Env}}{{slice . 12}}{{end}}' web`,
		`kubectl get pods -o jsonpath='{..env[*].value}'`,
		`kubectl get cm app -o jsonpath='{.data.DB_PASSWORD}'`,
		`flatpak --arch uninstall list --all`,
		`date 010112002030>/dev/null`,
		`sudo -n date 010112002030</dev/null`,
		`uniq a 12>/dev/null`,
		`cat /etc/shado[w"]"]`,
		`cat /etc/shado[w\]]`,
		`cat ~/.ss[h"]"]/id_rs[a"]"]`,
		`grep .*`,
		`grep -e .*`,
		`grep -v .[a-z]*`,
		`cut -d .* -f1-`,
		`jq -R .*`,
		`jq --arg a .* . f`,
		`yq .*`,
		`ps -ef -o args -p 1`,
		`ps -ef -O pid`,
		`ps -e -o args -c`,
		`ps -ef --context`,
		`ps -e -k pid`,
		`kubectl get pods -o jsonpath='{..env[*].*}'`,
		`kubectl get pods -o go-template='{{range .items}}{{range $k,$v := .}}{{$v}}{{end}}{{end}}'`,
		`docker inspect -f '{{range .Config.Env}}{{js .}}{{end}}' web`,
		`docker inspect web | grep -o '=.*'`,
		`docker inspect -f '{{json .Config.Env}}' web | cut -d= -f2`,
		`docker inspect web | jq -r '.[0].Config.Env[]|split("=")[1]'`,
		`systemctl show-environment | cut -d= -f2`,
		`docker inspect web | jq '.[0].State, .[0].Config.Env[0][12:]'`,
		`docker inspect web | jq '.[0].State // .[0].Config.Env[0][12:]'`,
		`docker inspect web | jq '.[0] | .Config.Env[0][12:]'`,
		`docker inspect web | jq '.[0].Config | .Env[0][12:]'`,
		`docker inspect web | jq '.[0].Config.Env' | cut -d= -f2`,
		`docker inspect web | jq '. as $x | .[0].State | $x'`,
		`docker container inspect web | cut -d= -f2`,
		`podman inspect web | jq '.[0].Config.CreateCommand | .[5][12:]'`,
		`docker inspect web | jq '.[0].Config["Env"] | .[0][12:]'`,
		`docker service inspect web | jq '.[0].Spec.TaskTemplate | .ContainerSpec.Env[0][12:]'`,
		`docker service inspect web | jq '.[0].PreviousSpec | .TaskTemplate.ContainerSpec.Env[0][12:]'`,
		`docker image inspect web | jq '.[0].ContainerConfig | .Env[0][12:]'`,
		`docker plugin inspect p | jq '.[0].Settings | .Env[0][12:]'`,
		`docker inspect web | jq '.[0].State | env.DB_PASSWORD[1:]'`,
		`docker inspect web | jq '.[0]["Spec"] | .TaskTemplate.ContainerSpec.Env[0][12:]'`,
		`systemctl show -p Environment --value x | cut -d= -f2`,
		`yq null//env.DB_PASSWORD//.json f.yml`,
		`yq env.DB.json f.yml`,
		`uniq a \`,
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
		"docker ps \\\n  --all \\\n  --no-trunc",
		"cat /srv/a.txt | \\\ngrep x",
		"cat /srv/a.txt &&\\\nuptime",
		"grep -n \"a \\\nb\" /srv/a.txt",
		`ps -efH`,
		`ps -eLf`,
		`ps -e --forest`,
		`ps axf`,
		`grep -r --include=*.log error /var/log/app`,
		`find /var/log -name '*.log' -mtime -1`,
		`ls -la /srv/*.conf`,
		`head -n 5 /var/log/app/*.log`,
		`uptime 2>/dev/null`,
		`df -h 2>&1`,
		`docker inspect web`,
		`docker inspect web | grep -i status`,
		`docker inspect web | jq '.[0].State'`,
		`docker inspect web | jq -r '.[].NetworkSettings.Networks'`,
		`docker inspect -f '{{.Config.Image}}' web | sort | uniq -c`,
		`docker inspect -f '{{.Name}} {{.HostConfig.RestartPolicy.Name}}' web | awk '{print $1}'`,
		`systemctl show nginx -p ActiveState --value | tr a-z A-Z`,
		`systemctl show nginx`,
		`systemctl status nginx | head -20`,
		`systemctl list-units --failed | awk '{print $2}'`,
		`[ -f /srv/a.conf ]`,
		`grep "[0-9]" /srv/a.conf`,
		`ls /srv/[a-c]*`,
		`ps -ef --sort=-pcpu`,
		`ps -eo pid,args --sort=-rss`,
		`docker ps --filter 'name=web*'`,
		`docker inspect web | jq '.[0].State.Health.Log[-1].Output'`,
		`docker inspect web | jq '.[0].State | {Status, ExitCode, OOMKilled}'`,
		`docker inspect web | jq '.[] | .State.Health'`,
		`docker inspect web | jq '.[0].Mounts[] | {Source, Destination}'`,
		`docker inspect web | jq '.[0]["State"]'`,
		`docker service inspect web | jq '.[0].Spec.Mode | keys'`,
		`docker inspect web | jq '.[0].Config.Labels | keys'`,
		`docker inspect web | jq '.[0].NetworkSettings.Networks | keys'`,
		`docker inspect web | jq '.[0].State' | head -20`,
		`docker inspect web | jq -r '.[0].State.Status' | tr a-z A-Z`,
		`docker inspect web | jq -r '.[0].Config.Image' | cut -d: -f2`,
		`docker network inspect n | jq '.[0].Containers[] | .Name'`,
		`docker volume inspect v | jq '.[] | .Mountpoint'`,
		`ps -eo pid,args --sort -rss`,
		`docker inspect -f '{{.State.Status}}' web`,
		`docker inspect -f '{{json .Config.Env}}' web`,
		`docker inspect -f '{{index .Config.Labels "x"}}' web`,
		`kubectl get pods -o jsonpath='{.items[*].metadata.name}'`,
		`kubectl get pods -o custom-columns=NAME:.metadata.name,NODE:.spec.nodeName`,
		`kubectl get deploy web -o yaml`,
		`yq '.a' env/prod.yml`,
		`yq . env.yml`,
		`bzgrep -i error /srv/a.log.bz2`,
		`flatpak list --app`,
		`uniq -w 5 5`,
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
		`gci env:DB_PASSWORD | select -ExpandProperty Value`:                        false,
		`gci env: | sort Value | select -expand v*`:                                 false,
		`gci env: | Format-Table Name`:                                              true,
		`gci env:PATH`:                                                              true,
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

// A command on the allow list does not run what another folder holds.
func TestV14636AllowListAndFolders(t *testing.T) {
	allow := []string{"./deploy.sh", "make build", "systemctl restart nginx", "systemctl restart php", "make -C /srv/app build", "docker restart web", "python3.11 app.py", "make test", "cd /srv/app && make test", "/srv/app/run.sh *", "docker *", "./tool.sh *"}
	guardDecides(t, allow, aiApprove, `
cd /tmp/x && ./deploy.sh
cd /tmp/x && make build
cd /tmp/x; sudo -n make build
cd /tmp && cd x && make build
cd /tmp/x && make test
cd /tmp/x && ./tool.sh a
cd /tmp/x && python3.11 app.py`)
	guardDecides(t, allow, aiAllow, `
./deploy.sh
make build
cd /srv/app && make test
cd /tmp/x && systemctl restart nginx
cd /tmp/x && /srv/app/run.sh now
cd /srv/app && docker compose up -d
cd /srv/app && docker pull registry.example.com/x/y
cd /tmp && systemctl restart php
cd /srv/app && make -C /srv/app build
cd /var/log && docker restart web
uptime && make build`)
	guardDecides(t, []string{"*"}, aiAllow, `
cd /srv/app && make build
cd /srv/app && ./deploy.sh
(flock -n 200 || exit 1; /srv/backup.sh) 200>/var/lock/backup.lock
m["a"]=1; echo ${m["a"]}`)
	guardDecides(t, []string{"*"}, aiApprove, `cat /etc/shado[w"]"]`)
	guardDecides(t, []string{"*"}, aiDeny, "systemctl\x00 restart nginx")
}

// Secrets whose name and value stand apart.
func TestV14636RedactPairs(t *testing.T) {
	const secret = "Zx9!hunter two"
	for _, s := range []string{
		"env:\n  - name: DB_PASSWORD\n    value: " + secret + "\n",
		"- name: 'DB_PASSWORD'\n  value: '" + secret + "'\n",
		`{"name":"DB_PASSWORD","value":"` + secret + `"}`,
		"{\n  \"name\": \"API_TOKEN\",\n  \"value\": \"" + secret + "\"\n}",
		"Name  : DB_PASSWORD\r\nValue : " + secret + "\r\n",
		"\"Name\",\"Value\"\r\n\"DB_PASSWORD\",\"" + secret + "\"\r\n",
		"\nName                           Value\n----                           -----\nPATH                           C:\\x\nDB_PASSWORD                    " + secret + "\n",
		"- name: DB_PASSWORD\n  value: |\n    first\n\n    " + secret + "\n  other: 1\n",
		"- name: DB_PASSWORD\n  value: abc,def}" + secret + "\n",
	} {
		if out, n := redactSecrets(s); n == 0 || strings.Contains(out, "hunter") {
			t.Errorf("not hidden: %q", out)
		}
	}
	for _, s := range []string{
		"password  required  pam_unix.so sha512\n",
		"- name: LOG_LEVEL\n  value: debug\n",
		"- name: DB_PASSWORD\n  valueFrom:\n    secretKeyRef:\n",
		"Name   Value\n----   -----\nPATH   C:\\x\n",
		"- name: TOKEN_TTL\n  value: \"3600\"\n",
		`{"name":"secret_rotation","value":true}`,
		`{"name":"password_policy","value":{"min":8}}`,
		`{"name":"API_TOKEN","value": null}`,
		"\"secret-service\",\"running\"\n",
	} {
		if out, n := redactSecrets(s); n != 0 {
			t.Errorf("changed without need: %q", out)
		}
	}
}

func TestV14636RedactBlockEnds(t *testing.T) {
	out, _ := redactSecrets("- name: DB_PASSWORD\n  value: |\n    secret1\n- name: LOG\n  value: debug\n")
	if want := "- name: DB_PASSWORD\n  value: " + aiRedacted + "\n- name: LOG\n  value: debug\n"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
}
