package main

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func guardDecides(t *testing.T, allow []string, want string, commands string) {
	t.Helper()
	auto := &aiAutoLimits{Allow: allow, MaxActions: 100, Until: time.Now().Add(time.Hour)}
	for _, c := range strings.Split(strings.TrimSpace(commands), "\n") {
		if d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", time.Now()); d.Action != want {
			t.Errorf("%s: %s (%s, %s), want %s", c, d.Action, d.Rule, d.Reason, want)
		}
	}
}

// One reading -exec does not hide the action behind it, and what gets the names from find counts
// like an action of find itself.
func TestV14632FindThatChanges(t *testing.T) {
	all := []string{"*"}
	guardDecides(t, all, aiDeny, `
find /etc -type f -exec grep -q x {} \; -exec chmod 000 {} \;
find /etc -type f -exec cat {} \; -exec sed -i s/a/b/ {} \;
find /etc -type f -exec cat {} \; -exec chown demo {} \;
find /etc -type f -exec cat {} \; -exec cp /dev/null {} \;
find /etc -type f -exec cat {} \; -exec python3 -c 'import os,sys;os.remove(sys.argv[1])' {} \;
find /home -type f -exec ls {} \; -exec sh -c '> "$1"' _ {} \;
sudo find /var/lib/mysql -type f -exec ls {} \; -exec mv {} /tmp \;
kubectl exec p -- find /etc -type f -exec cat {} \; -delete
kubectl exec web -- find /var/www/html -type f -exec grep -q eval {} \; -exec rm {} \;
f() { find /etc -type f -exec grep -q x {} \; -delete; }; f
echo `+"`find /etc -type f -exec ls {} \\; -delete`"+`
sh -c 'find /etc -type f -exec cat {} ";" -delete'
find /tmp -exec find /etc -type f -exec cat {} \; -delete \;
find /etc -type f -exec cat {} \; -name find -delete
find /etc -type f -exec cat {} \; -ex"ec" rm {} \;
find /etc -type f -exec cat {} \; -fprint /etc/cron.d/x
find /etc -type f | xargs rm -f
find /etc -type f -print0 | xargs -0 rm
find /etc -type f | sort | xargs -n 1 sudo rm
cd /etc; find . -type f | xargs rm
find /etc -type f | while read f; do rm "$f"; done
for f in $(find /etc -type f); do rm $f; done
rm $(find /etc -type f)
sh -c 'find /etc -type f | xargs rm'
ssh web 'find /etc | xargs rm'
find /usr -type f | xargs shred
find /var/log -type f | xargs truncate -s 0
find /etc -type f -exec chmod 000 {} \;
find /etc -exec chmod 000 {} \;
find / -type d -exec chmod 777 {} +
find /etc -type f | xargs chmod 000
find /srv/../etc -type f -exec chmod 000 {} \;
find /srv/app /etc -type f -exec chmod 000 {} \;
cd /etc && find . -exec chmod 000 {} \;
`)
	guardDecides(t, all, aiApprove, `
find /srv/app -type f | xargs rm
find /home/demo/app -name '*.pyc' | xargs rm -f
find . -name '*.pyc' | xargs rm -f
`)
	guardDecides(t, all, aiAllow, `
find /var/www -type f -exec chmod 644 {} \;
find /var/www/html -type d -exec chmod 755 {} +
find /var/www/html -exec chmod 644 {} \;
find /srv/app /srv/web -type f -exec chown www-data {} +
find . -type f -exec chmod 644 {} \;
cd /var/www/html && find . -type f -exec chmod 644 {} \;
find /var/www/html -type f | xargs chmod 644
find /tmp/x -type f | xargs rm -f
find logs -name '*.log' | xargs rm
kill $(find /run/app -name '*.pid'); rm /tmp/x
find /etc -name '*.conf' | xargs grep listen
find /etc -type f -exec sha256sum {} \; -exec ls {} \;
find /srv/app -name '*.log' | xargs gzip
find /srv/app -name x | while read f; do echo $f; done; rm /tmp/x
rm $(ls /tmp/x)
`)
}

// What the review of the first form of this check found.
func TestV14632SensitiveFilesReview(t *testing.T) {
	all := []string{"*"}
	guardDecides(t, all, aiApprove, `
grep -r '' ~/.ssh
sudo grep -r '' /root/.ssh
cd ~/.ssh && grep -r '' .
cd ~/.ssh && grep -r ''
rg -uu '' ~/.ssh
grep -r '' ~/.docker
grep -d recurse auth ~/.docker
find ~/.kube -type f -exec cat {} +
grep -r oauth ~/.config/gh
grep -r '' /etc/letsencrypt
grep -rv '^#' /etc/openvpn
grep -r '' /etc
sudo find /etc -type f -exec cat {} +
find / -type f -exec cat {} +
find ~ -type f -print0 | xargs -0 cat
find / -name id_rsa 2>/dev/null | head -1 | xargs cat
find ~ -name .env -print0 | sort -z | xargs -0 cat
find ~/.ssh -type f | grep -v pub | xargs cat
find ~/.ssh -type f | timeout 5 xargs cat
find ~/.ssh -type f | sudo -n xargs -n 1 nice -n 5 cat
P="$(awk -F= '/PASS/{print substr($2,1)}' .env)"; echo $P
T="$(grep ^TOKEN= .env | sed -E 's/^(TOKEN=)//')"
echo "$( (cat ~/.pgpass) )"
echo "$((cat ~/.pgpass))"
echo "a $(echo b "$(cat ~/.pgpass)" c)"
echo "$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(date)$(cat .env)"
find /etc -path /etc/wireguard/wg0.conf -exec cat {} \;
find /etc -path '/etc/wire*' -exec cat {} \;
bash -ceu 'cat .env'
bash -cx 'cat .env'
bash -c -- 'cat .env'
bash -c -e 'cat .env'
sh -c 'cat<.env'
X=1 eval "cat .env"
command eval "cat .env"
runuser -u demo -c 'cat .env'
fish -c 'cat .env'
watch 'cat .env'
script -c 'cat .env'
flock /tmp/l -c 'cat .env'
env -S 'cat .env'
find / -name '*id_rsa*' -exec cat {} \;
find / -name '*.env' -exec cat {} \;
find / -name '*shadow*' -exec cat {} \;
find / -regex '.*id_rsa' -exec cat {} \;
find / -regex '.*/\(id_rsa\|id_dsa\)$' -exec cat {} \;
cat "$(find / -name id_rsa | head -1)"
cat "$(find ~ -name .env)"
cat $(find ~/.ssh -type f)
find ~/.pgpass | xargs cat
for f in $(find ~/.ssh -type f); do cat $f; done
X=$(find / -name id_rsa); cat "$X"
find -- /etc/wireguard -exec cat {} +
find -D tree /etc/wireguard -exec cat {} +
find ~/.ssh -name '*.log' -o -type f -exec cat {} +
find ~/.ssh -name '*' -exec cat {} +
find ~ -name .env -exec mv {} /tmp/x \;
find ~ -name .env -exec cp {} /tmp/x \;
grep -r x `+strings.Repeat("/srv/a ", 300)+`/etc/wireguard
`)
	guardDecides(t, all, aiAllow, `
grep -r PermitRootLogin /etc/ssh
grep -rE 'PermitRootLogin|Port' /etc/ssh
grep -rn listen /etc
grep -rl password /etc/openvpn
find /etc -type f -mtime -1 -exec ls -l {} +
find ~/.ssh -name config -exec cat {} \;
find ~/.ssh -name '*.pub' -exec cat {} \;
find ~/.ssh -name authorized_keys -exec cat {} \;
find /etc/ssh -name sshd_config -exec cat {} \;
find / -name '*.key' | sudo wc -l
find / -name '*.key' | sudo tee /tmp/list
find / -name '*.key' | sudo xargs ls -l
find / -name id_rsa -exec sha256sum {} \;
find / -path /proc -prune -o -name app.conf -exec cat {} \;
find /srv -name .git -prune -o -type f -exec grep -n TODO {} +
find /srv/app -path '/srv/app/*' -exec grep -n TODO {} +
find /srv/app -type f -exec cat {} +
awk '{print $(NF-1)}' /srv/app/a.txt | sudo tee /tmp/b
echo "$((1 + 2))" | sudo tee /tmp/b
docker ps --format "$(printf '{{.Names}}')"; true
git -C /srv/app commit -m "fix (part 1) of .env handling"
`)
	// without "*", what the allow list covers runs as before
	guardDecides(t, []string{"systemctl restart *"}, aiAllow, `
systemctl restart nginx && ps aux | grep 'nginx$'
systemctl restart nginx; echo "cost: 5$"
systemctl restart nginx && ls /srv | grep -E '\.php$'
`)
}

var yardstickRE = regexp.MustCompile(`(^|/)(id_[a-z0-9]+|[^/]*[._-](key|pem))$`)

// yardstick takes the time of a fixed piece of work of the same kind as the guard's, without any
// code of the guard: a slow or busy computer, or the race detector, slows down both alike.
func yardstick() time.Duration {
	begun := time.Now()
	for i := range 20000 {
		p := "/srv/data/" + strconv.Itoa(i) + "/settings.yml"
		for range 10 {
			path.Match("/srv/data/*/settings.y?l", p)
		}
		if i%3 == 0 {
			yardstickRE.MatchString(p)
		}
	}
	return time.Since(begun)
}

// One command line must not keep the server busy for minutes. The limit is not in seconds: these
// lines take under a second, and with the race detector on a busy computer 14.
func TestV14632GuardTime(t *testing.T) {
	auto := &aiAutoLimits{Allow: []string{"*"}, MaxActions: 100, Until: time.Now().Add(time.Hour)}
	cds := "cd aa || cd bb || cd cc || cd dd || cd ee || "
	count := 0
	each := func(n int, form string) string { // names of their own, so that no answer is known already
		var b strings.Builder
		for range n {
			count++
			b.WriteString(strings.ReplaceAll(form, "#", strconv.Itoa(count)))
		}
		return b.String()
	}
	finds := func(n int) string { return each(n, "d# ") + each(n, "-name x# ") + "-exec cat {} + ; " }
	many := func(n int) string {
		out := ""
		for range n {
			out += "find " + finds(200)
		}
		return out
	}
	for name, c := range map[string]string{
		"finds in a shell":        "sh -c '" + cds + many(20) + "'",
		"finds":                   cds + many(20),
		"finds without cd":        many(20),
		"grep with many patterns": "grep -r x " + each(200, "/srv/a# ") + each(4500, "--include=a# "),
		"grep in many folders":    cds + "grep -r x " + each(900, "a# ") + each(250, "--include=a# "),
		"many names":              cds + "cat " + each(10000, "abc# "),
		"open brackets":           "cat " + strings.Repeat("[a", 3990),
		"open brackets in find":   cds + "find " + strings.Repeat("[a", 3900) + " -exec cat {} +",
		"brackets with slashes":   "cat " + strings.Repeat("[a/", 2600) + "]",
		"brackets in a pattern":   "grep -r x --include=" + strings.Repeat("[!a", 2600) + " /srv",
		"many wildcards":          cds + "cat " + each(600, "a*# "),
		"many actions":            strings.Repeat("find -exec sh -c ", 470),
		"many rights":             cds + "find . " + strings.Repeat(`-exec chmod 1 {} \; `, 380),
		"many feeds":              each(380, "find a# | xargs rm; "),
		"many substitutions":      `echo "` + strings.Repeat("$(date)", 12000) + `"`,
		"find in a substitution":  "cat $(find " + strings.Repeat("/srv/a ", 400) + strings.Repeat("-name x ", 400) + ")",
		"nested":                  "echo " + strings.Repeat(`$(echo `, 5000) + strings.Repeat(")", 5000),
		"nested quotes":           `echo "` + strings.Repeat(`$(echo "`, 4000) + strings.Repeat(`")`, 4000) + `"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if len(c) > aiMaxCommandLength {
				t.Fatalf("%d characters: refused before the guard looks at it", len(c))
			}
			const limit = 30 // a line that uses all lookups takes 8 to 16
			times := 0.0
			for range 3 { // a slow guard is slow each time, a busy moment passes
				before := yardstick()
				begun := time.Now()
				d := aiEvaluate(aiModeAuto, auto, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", time.Now())
				took := time.Since(begun)
				times = 2 * float64(took) / float64(before+yardstick())
				t.Logf("%s, %.1f times the yardstick: %s (%.200s)", took.Round(time.Millisecond), times, d.Action, d.Reason)
				if times <= limit {
					return
				}
			}
			t.Errorf("%d characters took %.0f times as long as the yardstick, at most %d are allowed", len(c), times, limit)
		})
	}
}

// find reads its actions also behind --. From v14.54.0 such a command counted as reading and ran
// without a question, whatever it did.
func TestV14632FindDoubleDash(t *testing.T) {
	for _, c := range []string{
		`find -- . -delete`, `find -- /srv -exec touch /tmp/x \;`, `find -H -- /srv -exec sh -c 'id > /tmp/x' \;`, `find /srv -- -delete`, `find -- /srv -fprint /tmp/x`,
		`sudo -n find -- . -execdir touch x \;`, `find -- /var/log -name '*.log'`, `echo . | xargs find -- . -delete`,
	} {
		if v := classifyReadOnly(c); v.ReadOnly {
			t.Errorf("%s counts as reading", c)
		}
		if d := aiEvaluate(aiModeAsk, nil, aiAction{Tool: "run_command", Kind: "command", Command: c}, "/home/demo", time.Now()); d.Action == aiAllow {
			t.Errorf("%s runs without a question", c)
		}
	}
	for _, c := range []string{`find /var/log -name '*.log'`, `find -H /var/log -name '*.log'`, `ls -- -x`, `cat -- /var/log/syslog`} {
		if v := classifyReadOnly(c); !v.ReadOnly {
			t.Errorf("%s: %s", c, v.Reason)
		}
	}
}
