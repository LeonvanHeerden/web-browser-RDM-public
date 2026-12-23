package main

import (
	"sort"
	"strings"
	"testing"
	"time"
)

func reviewLines(s string) []string { return strings.Split(strings.TrimSpace(s), "\n") }

func TestV1454ReviewShellRefused(t *testing.T) {
	for _, c := range reviewLines(`
echo /etc/shadow | xargs sudo -n grep '' --
find /etc/wireguard -type f | xargs grep '' --
echo ~/.aws/credentials | xargs jq -R . --
echo /etc/shadow | xargs sudo -n sed -n p --
echo /etc/shadow | xargs sudo -n awk 1 --
echo /etc/shadow | xargs sudo -n grep ''
sudo -n grep -d rec '' /etc
grep -drec '' ~/.docker
grep --directories=rec '' ~/.docker
grep --directories recurs '' ~/.docker
find /var/log -maxdepth 0 -printf '/etc/shadow\0' -print0 | xargs -0 sudo -n cat
find /var/log -maxdepth 0 -print -print0 | xargs -0 cat
find /var/log -maxdepth 0 -ls -print0 | xargs -0 cat
find /etc/nginx -maxdepth 0 -print0 | xargs -0 -I{} cat {}/../wireguard/wg0.conf
find /etc -maxdepth 0 -name '*.conf' -print0 | xargs -0 -I{} sudo -n cat {}/../shadow-
find /etc/nginx -maxdepth 0 -print0 | xargs -0 -I% cat %/../wireguard/wg0.conf
find /etc/nginx -maxdepth 0 -print0 | xargs -0 -I{} grep '' {}/../wireguard/wg0.conf
find -L /var/log -print0 | xargs -0 cat
find -H /var/log/x -print0 | xargs -0 cat
find /var/log -print0 | xargs -0 -d e cat
find /etc/wireguard -type f -print0 | xargs -0 grep ''
find ~ -type f -print0 | xargs -0 grep ''
find . -name '*' -print0 | xargs -0 grep ''
find . -name '*.php' -print0 | xargs -0 grep DB
find . -not -name '*.log' -print0 | xargs -0 grep ''
find /var/log -type f -print0 | xargs -0 grep
find /var/log -type f -print0 | xargs -0 sed -i s/a/b/
find /var/log -type f -print0 | xargs -0 uniq
awk --field-separator 'BEGIN{system("id")}' x
awk --assign 'BEGIN{system("id")}' x
awk --assign x=1 'BEGIN{system("id")}'
awk --assign=x=1 '{print}' x
sed -l -i.bak s/a/b/ /srv/app/app.conf
sed -l 5 -n p /srv/app/app.conf
sed -e -i.bak /srv/app/app.conf
sort -t -o/srv/x /srv/app/a.txt
cd /etc/wireguard && cat ~0/wg0.conf
cd /etc/wireguard && cat ~1/wg0.conf
cat ~+0/x
cat ~-/x
cd ~1
cat /etc/master.passwd
cat /etc/spwd.db
cat /etc/ipsec.secrets
cat /usr/local/etc/ipsec.secrets
cat /etc/ppp/chap-secrets
cat /etc/ppp/pap-secrets
cat /etc/rancher/k3s/k3s.yaml
grep -r token /etc/rancher
cat /private/etc/master.passwd
cat etc/shadow-
cat ~/etc/shadow
cat ~/.aw` + "\u017f" + `/credential` + "\u017f" + `
cat ~/.pgpa` + "\u00df" + `
cat ~/.` + "\u212a" + `ube/config
cat ~/.aws/cred` + "\u200c" + `entials
grep -rn --exclude=wp-config.php --include=*.php DB_ /srv/www
grep -rn --include=*.php -e --exclude=wp-config.php /srv/www
grep -rn --include=*.php --exclude=other.php DB_ /srv/www
`) {
		if v := classifyReadOnly(c); v.ReadOnly {
			t.Errorf("must ask: %s", c)
		}
	}
}

func TestV1454ReviewShellRuns(t *testing.T) {
	for _, c := range reviewLines(`
find . -name '*.log' -print0 | xargs -0 grep -h err
find /srv/app -name '*.log' -mtime -2 -print0 | xargs -0 grep -n timeout
find /var/log -type f -print0 | xargs -0 grep -h err
sudo -n find /var/log -type f -print0 | xargs -0 sudo -n grep -h err
find /etc/nginx -type f -print0 | xargs -0 grep -n listen
find /etc/nginx -type f -print0 | xargs -0 -I{} grep -Hn listen {}
find /var/log -name '*.log' -print0 | xargs -0 -n 5 tail -n 20
find /var/log -name '*.log' -print0 | xargs -0 cat
find /var/log -name '*.log' -print0 | xargs -0 wc -l
find /srv/app -name '*.log' -print0 | xargs -0 sort
find /var/log -name '*.log' -print0 | xargs -0 awk '{print $1}'
find /var/log -name '*.log' -print0 | xargs -0 sed -n 1,5p
find /var/log -type f -name '*.gz' | xargs ls -la
find . -name '*.php' | xargs grep -l mysqli
find / -perm -4000 -type f
find / -perm -u=s -type f
find /srv -size +100M -mtime -7
grep -d skip err /var/log/syslog
grep -d recurse err /var/log/nginx
grep -rn --include=*.php --exclude=wp-config.php DB_ /srv/www
grep -rn --include='*.php' --exclude 'wp-*' DB_ /srv/www
grep -rn --include=*.yml --exclude=database.yml --exclude-dir=.config image: /srv
grep -rn --include=*.json --exclude=credentials.json --exclude=config.json --exclude=auth.json --exclude=config.v2.json --exclude=credentials.tfrc.json version /srv
grep -rn --include=*.log err /srv
awk -F : -v n=1 '{print $n}' /etc/passwd
sed -n 1,20p /etc/nginx/nginx.conf
sort -t - -k 2 /tmp/a.txt
cat ~/dev/project/readme.md
cat ~/notes/Stra` + "\u00df" + `e.txt
cat /etc/ssh/sshd_config
openssl x509 -in /etc/ssl/certs/x.pem -noout -dates
`) {
		if v := classifyReadOnly(c); !v.ReadOnly {
			t.Errorf("should run without a question: %s\n\t%s", c, v.Reason)
		}
	}
}

// A refusal never recommends what was refused: following it leads to a command that runs.
func TestV1454ReviewShellHints(t *testing.T) {
	for _, c := range []struct{ cmd, hint, better string }{
		{"find /srv/app -name '*.log' | xargs grep err", "-print0", "find /srv/app -name '*.log' -print0 | xargs -0 grep err"},
		{"grep -rn --include=*.php DB_ /srv/www", "use grep -r --include='*.php' --exclude='wp-config.php'", "grep -rn --include=*.php --exclude='wp-config.php' DB_ /srv/www"},
		{"grep -rn --include=*.json x /srv", "--exclude='credentials.json'", "grep -rn --include=*.json --exclude='config.json' --exclude='credentials.json' --exclude='auth.json' --exclude='config.v2.json' --exclude='credentials.tfrc.json' x /srv"},
		{"find /etc/nginx -print0 | xargs -0 -I{} cat {}/x", "a word of its own", "find /etc/nginx -print0 | xargs -0 -I{} cat {}"},
		{"diff a b", "with its type", "diff a.conf b.conf"},
		{"find /srv/app -type f -print0 | xargs -0 cat", "-name '*.log'", "find /srv/app -type f -name '*.log' -print0 | xargs -0 cat"},
		{"cat /tmp/list | xargs grep err", "let find name them", "find /var/log -type f -print0 | xargs -0 grep err"},
	} {
		v := classifyReadOnly(c.cmd)
		if v.ReadOnly || !strings.Contains(v.Reason, c.hint) {
			t.Errorf("%s: %v %s", c.cmd, v.ReadOnly, v.Reason)
		}
		if v := classifyReadOnly(c.better); !v.ReadOnly {
			t.Errorf("the advice does not work: %s: %s", c.better, v.Reason)
		}
	}
	for _, c := range []string{"find . -type f -print0 | xargs -0 grep x", "find . -print0 | xargs -0 rm", "find . -print0 | xargs -0 docker rm"} {
		if v := classifyReadOnly(c); v.ReadOnly || strings.Contains(v.Reason, "xargs -0") {
			t.Errorf("%s: %+v", c, v)
		}
	}
}

// Only the commands of this list cannot write to a file they name, whatever their options are.
// Read the manual page before you add one: an output option (-o, -O, --output) or a subcommand
// that writes disqualifies it.
const reviewCannotWrite = `: [ b2sum basename bzgrep cat cd cksum cmp column comm cut df diff dirname du echo egrep expr false fgrep findmnt fmt fold free getcap getent getfacl
	grep groups hd head hexdump id join jq last lastb locate logname ls lsattr lsblk lscpu lsinitramfs lsmod lspci lsusb md5sum mlocate namei nl nm nproc objdump od paste pgrep plocate
	printf ps pwd readelf readlink realpath rev sha1sum sha224sum sha256sum sha384sum sha512sum stat strings sum tac tail test tr true tty type uname uptime users w wc whereis which who
	whoami xzgrep zgrep zipinfo`

func TestV1454ReviewProtectedFilesWholeTable(t *testing.T) {
	cannot := map[string]bool{}
	for _, n := range strings.Fields(reviewCannotWrite) {
		cannot[n] = true
	}
	names := []string{}
	for n := range roCommands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		spec := roCommands[n]
		if spec.reads != cannot[n] {
			t.Errorf("%s: +reads is %v in the table and %v in this test", n, spec.reads, cannot[n])
		}
		if spec.any && spec.reads {
			continue // every option is accepted: echo
		}
		line := n + " --wrm-no-such-option /etc/passwd"
		if v := classifyReadOnly(line); v.ReadOnly {
			t.Errorf("%s is read-only", line)
		} else if b := aiDestructive(line); !spec.reads && b == nil {
			t.Errorf("%s is not blocked", line)
		} else if spec.reads && b != nil {
			t.Errorf("%s cannot write and is blocked: %+v", line, b)
		}
	}
	auto := &aiAutoLimits{Allow: []string{"*"}, Until: time.Now().Add(time.Hour), MaxActions: 5}
	for _, c := range reviewLines(`
curl -o /etc/passwd https://example.com/x
curl -o/etc/passwd https://example.com/x
curl -sSLo/etc/passwd https://example.com/x
curl --output=/etc/sudoers https://example.com/x
curl --output /etc/sudoers https://example.com/x
wget -O /boot/vmlinuz https://example.com/x
wget -O/boot/vmlinuz https://example.com/x
wget -P /etc/sudoers.d https://example.com/x
sudo -n curl -o /etc/passwd https://example.com/x
openssl req -new -out /etc/passwd
openssl rand -out /etc/shadow 32
docker cp a:/x /etc/passwd
podman cp a:/x /etc/sudoers.d/x
kubectl cp a:/x /etc/passwd
command tee /etc/passwd
env tee /etc/passwd
ss -D /etc/passwd
zstdcat x.zst -o /etc/passwd
cp x /etc/master.passwd
`) {
		if d := aiEvaluate(aiModeAuto, auto, aiAction{Kind: "command", Command: c}, "/root", time.Now()); d.Action != aiDeny {
			t.Errorf("%s: %s (%s)", c, d.Action, d.Reason)
		}
	}
	for _, c := range reviewLines(`
cat --new-option /etc/passwd
ls --new-option /boot
stat --new-option /etc/passwd
docker cp a:/etc/passwd /tmp/x
curl -o /tmp/x https://example.com/etc/passwd
`) {
		if d := aiEvaluate(aiModeAsk, nil, aiAction{Kind: "command", Command: c}, "/root", time.Now()); d.Action != aiApprove {
			t.Errorf("%s: %s (%s)", c, d.Action, d.Reason)
		}
	}
}
