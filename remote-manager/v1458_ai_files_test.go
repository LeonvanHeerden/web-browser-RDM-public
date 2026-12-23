package main

import (
	"strings"
	"testing"
)

// Files that hold passwords by design are on the built-in list, however they are named in a
// command. Ordinary neighbours and logs stay readable.
func TestV1458AIFilesWithSecrets(t *testing.T) {
	newTestServer(t)
	for _, p := range []string{
		"/etc/samba/smbpasswd", "/var/lib/samba/private/passdb.tdb", "/etc/dovecot/passwd", "/etc/dovecot/passwd.db", "/etc/dovecot/users",
		"/etc/mysql/debian.cnf", "/etc/postfix/sasl_passwd", "/etc/postfix/sasl_passwd.db", "/etc/exim4/passwd.client", "/etc/cifs-credentials", "~/.smbcredentials",
		"/srv/demo/.htpasswd", "/etc/libnss-ldap.secret", "/srv/x/terraform.tfstate", "/srv/x/terraform.tfstate.backup", "/srv/x/demo.tfstate", "/srv/x/prod.auto.tfvars",
		"~/.config/gh/hosts.yml", "/root/.config/glab-cli/config.yml", "~/.config/rclone/rclone.conf", "~/.s3cfg", "/run/user/1000/containers/auth.json",
		"/var/lib/docker/containers/0123abcd/config.v2.json", "/var/lib/docker/containers/*/*", "/var/lib/containers/storage/overlay-containers/0123/userdata/config.json",
		"/var/lib/cloud/instance/user-data.txt", "/var/lib/cloud/instances/i-1/user-data.txt.i", "/var/lib/cloud/instance/user-data.*", "/var/lib/cloud/instance/scripts/part-001", "/var/lib/cloud/instance/cloud-config.txt",
		"~/.bash_history", "/root/.zsh_history", "/home/demo/.mysql_history", "~/.local/share/fish/fish_history", "/home/*/.bash_h*",
	} {
		if aiReadDenied(p) == "" {
			t.Errorf("read without asking: %s", p)
		}
		if classifyReadOnly("cat " + p).ReadOnly {
			t.Errorf("read-only: cat %s", p)
		}
	}
	for _, p := range []string{
		"/var/log/demo*.log*", "/var/log/dovecot.log", "/var/lib/docker/containers/0123abcd/0123abcd-json.log",
		"/etc/dovecot/dovecot.conf", "/etc/postfix/main.cf", "/etc/samba/smb.conf", "/etc/mysql/my.cnf", "/srv/x/main.tf", "/var/lib/cloud/data/status.json", "/var/log/cloud-init.log",
		"/etc/passwd", "/srv/demo/history.log", "/srv/demo/follower.log.*", "/etc/nginx/*.conf", "/srv/demo/*.txt", "/var/log/u*",
	} {
		if why := aiReadDenied(p); why != "" {
			t.Errorf("%s: refused as %s", p, why)
		}
		if !classifyReadOnly("cat " + p).ReadOnly {
			t.Errorf("not read-only: cat %s (%s)", p, classifyReadOnly("cat "+p).Reason)
		}
	}
}

// A search through a whole folder does not print those files either; settings of the system stay
// searchable.
func TestV1458AIFilesWithSecretsInSearches(t *testing.T) {
	newTestServer(t)
	for _, c := range []string{
		"grep -rn --include=*.conf '' ~", "grep -rn --include=*.conf '' /home", "grep -rn --include=*.conf '' /", "cd /root && grep -rn --include=*.conf '' .",
		"grep -rn --include=*.tfvars '' /srv", "grep -rn --include=*.conf '' /etc ~", "grep -rn --include=*.conf '' /etc/../root",
	} {
		if classifyReadOnly(c).ReadOnly {
			t.Errorf("read-only: %s", c)
		}
	}
	for _, c := range []string{
		"grep -rn --include=*.conf listen /etc", "cd /etc && grep -rn --include=*.conf listen .", "grep -rn --include=*.conf listen /usr/local/etc",
		"grep -rn --include=*.conf --exclude=rclone.conf listen /home/demo", "grep -rn --include=*.log error /srv",
	} {
		if v := classifyReadOnly(c); !v.ReadOnly {
			t.Errorf("not read-only: %s (%s)", c, v.Reason)
		}
	}
}

// C:name is a file of the folder that is open on C:, not a drive with a strange name.
func TestV1458AIWindowsDriveRelativeNames(t *testing.T) {
	newTestServer(t)
	for _, c := range []string{`Get-Content C:.env`, `Get-Content c:web.config`, `Get-Content C:.aws\credentials`, `Get-Content D:.\id_rsa`, `Select-String -Path C:.env -Pattern x`, `Get-Content C:\srv\x.log,C:.env`} {
		if psClassify(c).ReadOnly {
			t.Errorf("read-only: %s", c)
		}
	}
	for _, c := range []string{`Get-Content C:app.log`, `Get-Content C:\srv\app.log`, `Get-Content app.log`} {
		if v := psClassify(c); !v.ReadOnly {
			t.Errorf("not read-only: %s (%s)", c, v.Reason)
		}
	}
}

// config.yml and hosts.yml are secrets in ~/.config only. A search can leave out that folder and
// still read the config.yml of an application.
func TestV1458AIGrepLeavesOutConfigFolder(t *testing.T) {
	newTestServer(t)
	const grep = "grep -rn --include=*.yml --exclude=database.yml "
	if v := classifyReadOnly(grep + "image: /srv"); v.ReadOnly || !strings.Contains(v.Reason, "--exclude-dir=.config") || strings.Contains(v.Reason, "--exclude='config.yml'") {
		t.Errorf("no advice to leave out .config: %+v", v)
	}
	for _, c := range []string{"--exclude-dir=.config image: /srv", "--exclude-dir=.config image: /home", "--exclude-dir .config image: ~", "image: /etc/app"} {
		if v := classifyReadOnly(grep + c); !v.ReadOnly {
			t.Errorf("should run without a question: %s (%s)", c, v.Reason)
		}
	}
	// grep reads the folder it is told to start in, whatever is above it
	for _, c := range []string{"--exclude-dir=.config x ~/.config/gh", "--exclude-dir=.config x ~/.Config/gh/", "--exclude-dir=.config x /home/*/.c*/gh", "--exclude-dir=.cache x ~", "-e --exclude-dir=.config ~"} {
		if classifyReadOnly(grep + c).ReadOnly {
			t.Errorf("read-only: %s", c)
		}
	}
	if classifyReadOnly("cd ~/.config && " + grep + "--exclude-dir=.config x gh").ReadOnly {
		t.Error("read-only from inside .config")
	}
}
