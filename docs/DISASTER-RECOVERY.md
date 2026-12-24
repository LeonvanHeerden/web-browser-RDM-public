# Disaster recovery

How to keep copies of WRM PRO that survive a broken disk, ransomware or a complete takeover of the WRM server, how to get back from one of them, how to keep a second server ready, and what to do after a compromise. The same subjects, shorter, are in the app: **?** → *Protected backups and restore* and *After an incident*.

**Something happened just now?** Go straight to [8. After a compromise](#8-after-a-compromise).

**The commands on this page** call the program `wrm` and use the paths of a Linux service (`/var/lib/wrm`). `-install-service` does not make a command of that name. Give it one once: `sudo ln -sfn /path/to/wrm-pro-vX.Y.Z-linux-amd64 /usr/local/bin/wrm`. The installer prints this line with the right path, and the account the service runs as; `wrm -service-status` shows the service. In Docker Compose use `docker compose run --rm wrm …`.

## What protects what

| Situation | What helps |
|---|---|
| Disk or server lost | Any recent backup outside the server, or a [recovery file](#without-a-bucket-the-recovery-file) |
| An upgrade goes wrong | The copy WRM makes before every upgrade, in `<database>.copies/` |
| Ransomware, or somebody with root on the WRM server | Backups that the server can neither delete nor overwrite (Object Lock, write-only key) |
| Backup storage or its account read by a stranger | Backups encrypted with [age](https://github.com/FiloSottile/age) for a private key that is stored nowhere online |
| Backups turn out to be unusable on the day they are needed | A regular restore test on another computer |
| The server is gone and people need WRM within the hour | A [warm standby](#7-warm-standby) |
| Somebody may know the passwords and keys stored in WRM | The [rotation list](#the-rotation-list): every stored secret, where it is used and how to replace it |

A backup holds the WRM **database**: connections, users, settings, stored secrets (still encrypted with WRM's encryption key), the audit log and history. It does not hold session recordings, addon files, TLS certificates or the service's environment file. Copy those separately when you need them, or keep recordings and addon files in an S3 storage ([File storage](FILE-STORAGE.md)); the backup then holds the keys that open them, up to the time of the backup.

## Without a bucket: the recovery file

*Admin → Backups → Save the recovery file…* downloads the database **and** the encryption key in one file. WRM makes a random password for it, shows it once and does not keep it. Put the password into a password manager and the file on another computer, a USB stick or a cloud drive. Save a new one after you added servers or passwords: the file is as old as its download.

Restore it like a backup, on a computer with the same or a newer WRM version, with WRM stopped. The command asks for the password:

```
wrm -restore wrm-recovery-DATE.wrmbak.age -data-dir /var/lib/wrm
```

A folder from `<database>.copies/` works the same way, without a password. Whoever has a recovery file and its password can read every stored secret. For regular copies that a taken-over server cannot delete, go on below.

## 1. Make the age key pair

On a computer that is not the WRM server:

```
age-keygen -o identity.txt
```

It prints the public key (`age1…`). Only that goes into WRM.

- Keep `identity.txt` offline in at least two places, for example an encrypted USB stick and a printed copy in a safe. **Without it no backup can be opened, by anyone.**
- WRM accepts up to ten public keys, one per line. Each matching private key alone opens every backup made for it. A key you add later does not open the older backups.
- WRM refuses a private key in that field, and it never offers to create one, because the private key must never have been on the server.
- Newer versions of age make a post-quantum pair by default. Its public key starts with `age1pq1` and is about 2,000 characters long; copy all of it. Older versions, and `age-keygen -pq=false`, make a classic pair with a short `age1…` key. WRM accepts both kinds, but not mixed. Prefer the post-quantum pair: backups may lie with a provider for years.
- `age-keygen -y identity.txt` prints the public key again.

## 2. Make the bucket

The bucket needs **versioning** and **Object Lock**. Most providers allow Object Lock only while the bucket is created. With the AWS command line (other S3-compatible providers: add `--endpoint-url https://s3.example.com`):

```
aws s3api create-bucket --bucket example-wrm-backups --object-lock-enabled-for-bucket \
  --region eu-central-1 --create-bucket-configuration LocationConstraint=eu-central-1
```

Creating it with Object Lock turns versioning on too. A default retention on the bucket is not needed: WRM sends the mode (`COMPLIANCE`) and the date with every backup.

> **Compliance mode is final.** Until the date nobody can delete a locked version, not the account owner and not the provider's support. Start with a few days in *Locked for (days)*, and raise it once you know the size.

**Lifecycle rule.** WRM never deletes a backup, so let the bucket remove what is no longer locked. This rule hides objects after 31 days and removes the hidden versions one day later; choose a number of days above *Locked for (days)*. A rule can never remove a version that is still locked.

```json
{
  "Rules": [
    {
      "ID": "expire-wrm-backups",
      "Status": "Enabled",
      "Filter": { "Prefix": "wrm-backups/" },
      "Expiration": { "Days": 31 },
      "NoncurrentVersionExpiration": { "NoncurrentDays": 1 },
      "AbortIncompleteMultipartUpload": { "DaysAfterInitiation": 1 }
    }
  ]
}
```

```
aws s3api put-bucket-lifecycle-configuration --bucket example-wrm-backups --lifecycle-configuration file://lifecycle.json
```

If the storage in WRM has a prefix of its own, put it in front of `wrm-backups/` in `Prefix`.

**How much space.** Every backup is a complete copy, compressed and encrypted. Stored at a time: size of one backup × backups per day × days locked. With the default 15 minutes and 30 days that is 2,880 copies, so a 20 MB backup needs about 58 GB. An hourly interval needs a quarter of it. *Admin → Backups* shows the estimate for your database.

## 3. Give WRM a key that may only write

Use a separate account, user or access key for this and nothing else. WRM needs:

| Permission | Why |
|---|---|
| `s3:PutObject` | store the backup |
| `s3:PutObjectRetention` | set the lock date while storing it |
| `s3:GetBucketObjectLockConfiguration` | check that the bucket has Object Lock |

IAM policy of that user:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "WriteBackups",
      "Effect": "Allow",
      "Action": ["s3:PutObject", "s3:PutObjectRetention"],
      "Resource": "arn:aws:s3:::example-wrm-backups/wrm-backups/*"
    },
    {
      "Sid": "OnlyNewObjects",
      "Effect": "Deny",
      "Action": "s3:PutObject",
      "Resource": "arn:aws:s3:::example-wrm-backups/wrm-backups/*",
      "Condition": { "Null": { "s3:if-none-match": "true" } }
    },
    {
      "Sid": "ReadLockConfiguration",
      "Effect": "Allow",
      "Action": "s3:GetBucketObjectLockConfiguration",
      "Resource": "arn:aws:s3:::example-wrm-backups"
    }
  ]
}
```

**`OnlyNewObjects`** refuses every write that does not carry the header `If-None-Match`. WRM sends it with every backup, and the storage then refuses to write to a path that exists. Without this statement whoever takes the key could put a file of their own on the path of a backup from last week. Object Lock keeps the real one, but only as an older version behind the new one. If your provider does not know this condition, leave the statement out. When it does not take the header either, WRM stores its backups without it and says so in the log. *Admin → Security* shows both under *Old backups cannot get a newer version*. MinIO, for example, refuses the policy (*invalid condition key*); it does honour the header itself, so WRM still never writes to a path that exists. [Choosing a backup by its versions](#which-backup) protects you in both cases.

**Providers whose access keys can do everything by default** need a bucket policy that denies the rest to WRM's key. How the key is named in `Principal` differs, so look it up in your provider's documentation:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "WrmMayNotDeleteOrReconfigure",
      "Effect": "Deny",
      "Principal": { "AWS": "PRINCIPAL-OF-THE-WRM-KEY" },
      "Action": [
        "s3:DeleteObject",
        "s3:DeleteObjectVersion",
        "s3:BypassGovernanceRetention",
        "s3:PutLifecycleConfiguration",
        "s3:PutBucketVersioning",
        "s3:PutBucketObjectLockConfiguration",
        "s3:PutBucketPolicy",
        "s3:DeleteBucketPolicy",
        "s3:DeleteBucket"
      ],
      "Resource": ["arn:aws:s3:::example-wrm-backups", "arn:aws:s3:::example-wrm-backups/*"]
    }
  ]
}
```

Keep another key, outside WRM, that can still change the policy. If your provider cannot limit a key at all, Object Lock still keeps every backup until its date, but *Backups cannot be deleted from here* stays red, because that key can hide backups behind delete markers. They are still there: list the object **versions**.

Notes:
- A write-only key cannot list the bucket. WRM accepts it when it may read the Object Lock configuration, and says so when you test the connection, but the *Storages* window cannot show the files. Add `s3:ListBucket` for the bucket if you want to see them there; it reveals only names, sizes and dates.
- To stop a stolen key from locking objects for years at your cost, limit `s3:PutObjectRetention` with the condition key `s3:object-lock-remaining-retention-days`, where the provider supports it.

## 4. Turn it on

1. **Storages** → add the bucket, signed in as an administrator. The target must belong to an administrator, because the owner of a storage decides where it points.
2. **Admin → Backups** → choose the storage, paste the public key, turn on *Protected backups*, **Save and check the storage**. WRM asks for a fresh confirmation that it is you.
3. Look at the checks. All of them should be green, except *Restore test*, which comes next. *Old backups cannot get a newer version* is green only with the statement `OnlyNewObjects` from section 3, and is not a warning without it.

If somebody later changes the storage's address, bucket or prefix, backups stop with an error until an administrator saves the target again. An edited storage can therefore not redirect them silently.

The settings can also come from the environment, which locks them on the page: `WRM_BACKUP_ENABLED`, `WRM_BACKUP_STORAGE_ID` (the number an administrator sees in the *Storages* window, for example `#3`), `WRM_BACKUP_PREFIX`, `WRM_BACKUP_INTERVAL_MINUTES`, `WRM_BACKUP_LOCK_DAYS`, `WRM_BACKUP_RECIPIENTS` (comma-separated) and `WRM_BACKUP_INCLUDE_KEY`.

### Include the encryption key?

Stored passwords and private keys in the database are encrypted with WRM's encryption key (`remote_manager.db.key`, `<data dir>/keys/wrm.key`, `ENCRYPTION_KEY_FILE` or `ENCRYPTION_KEY`).

- **Off (default).** Two things are needed for a full restore: the age private key **and** your own copy of the encryption key. Make that copy now and keep it apart from the backups. Without it everything comes back except the stored secrets, and WRM only starts after `wrm -new-encryption-key` (see [Without the key](#without-the-key)).
- **On.** The age private key alone restores everything. That is simpler, and it makes `identity.txt` as valuable as every password in WRM.

**With a key store** (`WRM_KEYSTORE`, see the help article *Key store and encryption key*) every backup carries the **wrapped** key in its manifest. Only the key store can open it, so with the setting off a restore needs `identity.txt` **and** the key store. A key that is deleted in the key store takes the stored secrets of every backup with it: turn on deletion protection there, and either keep an offline copy of the plain key or turn this setting on.

**After a key rotation** (`wrm -rotate-encryption-key`) older backups still need the key of their time. Backups made with the key or the wrapped key inside have it. For the others keep the file `….old-<id>` that the rotation left, away from the server. When that file is still in the data directory, `-restore` finds it by itself.

## 5. Test a restore regularly

A backup that nobody has restored is only a hope. Once a month, on a separate computer that has `identity.txt`, the `wrm` program and a key that can read the bucket:

```
aws s3 cp s3://example-wrm-backups/wrm-backups/<installation>/2026/12/22/20261222T000012Z-daily.wrmbak.age .
wrm -restore-test 20261222T000012Z-daily.wrmbak.age -age-identity identity.txt > report.json
```

The command restores into a private temporary directory, checks everything, deletes the copy again and prints a JSON report. Exit code 0 means that every check it could make passed. Set `ENCRYPTION_KEY_FILE` to your copy of the encryption key to prove that it belongs to the backup.

| Check | What it proves |
|---|---|
| `decrypt` | the private key opens the file, and the file is complete and unchanged |
| `manifest`, `sha256` | the database is the one WRM wrote |
| `integrity` | SQLite finds no damage |
| `audit_head` | the audit log has as many entries, and the same last hash, as at the time of the backup |
| `audit_links` | every audit entry points to the one before it; entries with older, unkeyed hashes are recomputed |
| `audit_entries` | the content of every audit entry matches its hash. Newer hashes are keyed with the encryption key, so without that key this is `not_checked`, and `note` says so |

**What these checks do not prove** is when the backup was made. `created_at` is what the file says about itself. Somebody who took over WRM has the public age key, a copy of the database and the key of the storage, so they can make a complete backup that names any date. After an incident choose the backup as in [Which backup](#which-backup).

**Send the report to WRM** (optional). *Admin → Backups → Create a report token* gives a token that is good for this one thing:

```
curl -fsS -H "Authorization: Bearer $WRM_REPORT_TOKEN" --data-binary @report.json https://wrm.example.com/api/admin/backups/restore-report
```

WRM accepts a success only for a backup it made itself in the last 90 days, and only within 7 days of the test. It warns on the Security page when no successful test of a recent backup arrived for 35 days, and notifies administrators at once when a test failed. The report is a reminder and a record, not proof against an attacker: whoever holds the token, or the WRM server, could send or store a false one. Keep the original `report.json`.

## 6. Restore

1. **Choose the backup.** After a lost disk or server take the newest one. The path contains the date: `<prefix>/<installation>/yyyy/mm/dd/<time>.wrmbak.age`. After a takeover take one from *before* it, and do not trust the date in the path: see [Which backup](#which-backup).
2. **Prepare a clean server** with the same WRM version as the backup or a newer one, and make sure WRM is **stopped** (`systemctl stop …`, or stop the Windows service).
3. **Restore:**

   ```
   wrm -restore 20261222T000012Z-daily.wrmbak.age -age-identity identity.txt -data-dir /var/lib/wrm
   ```

   `-data-dir` is the directory with `remote_manager.db`. The command runs all the checks above first. It refuses when a WRM is using the database, or when a database is already there and `-force` is missing. With `-force` the old database is renamed to `….before-restore-<time>`, not deleted. The same happens to a key file that does not belong to the backup, for example the one that a freshly installed service made for itself (`keys/wrm.key`).
   **With a PostgreSQL database** the result is still a SQLite file: move it into an empty database with `wrm -migrate-to-postgres`, see [WRM on PostgreSQL](POSTGRESQL.md#4-backups).
   With a key store, set the `WRM_KEYSTORE…` variables of the installation for this command. It lets the key store open the wrapped key from the backup, checks that it belongs to the database, and puts the wrapped file in place; the plain key never reaches the disk. If the key store is gone and the key is in the backup, the command writes a plain key file and says so.
4. **Put the encryption key in place** if it was not in the backup. The command prints the exact path, and on Linux, BSD and macOS a command that copies it there with the right owner: a file that you copy with `sudo cp` belongs to root, and the service cannot read it. WRM remembers which key the backup needs and does not start with a missing or another one, so a mistake here does no harm.
5. **Remove `identity.txt`** from the server again.
6. **Start WRM**, sign in and look at *Admin → Security* and *Admin → Audit log → Verify integrity*.

The restored WRM keeps the settings of the old one, so it goes on writing backups to the same place, and with an S3 [file storage](FILE-STORAGE.md) it goes on storing and deleting files there. To only try a restore out, start that copy with `WRM_FILE_STORAGE=local` and `WRM_BACKUP_ENABLED=0`. After a takeover do not start it yet: follow [8. After a compromise](#8-after-a-compromise), where the restore is one of the steps.

### Without the key

If no copy of the encryption key exists any more, the stored passwords, private keys, tokens and 2FA secrets in the backup are lost; users, connections, settings and history are not. With WRM stopped, `wrm -env-file FILE -new-encryption-key` goes on with a new key and says what is lost. Then give an administrator a way in with `wrm -reset-password USER -reset-2fa`, and enter the secrets again. *Verify integrity* reports the audit log as changed from that point on, because its older entries were signed with the lost key; the SIEM has their copy.

### Which backup

After a takeover the date in the path, and the one inside the file, prove nothing: whoever had the key of the storage could write a backup of their own under any date, also on the path of a real one. What they could not choose is the time at which the **storage** wrote an object, and they could not remove the version that was there first. So list the versions with the time of the storage:

```
aws s3api list-object-versions --bucket example-wrm-backups --prefix wrm-backups/<installation>/2026/12/22/ \
  --query 'Versions[].[LastModified,Key,VersionId,Size]' --output text | sort
```

- Take an object whose `LastModified` is **before** the takeover and fits the date in its path. The upload follows the start of the backup by seconds or minutes. A path of last week with a `LastModified` of today is false.
- When a path has **more than one version**, take the **oldest**. WRM never writes to the same path twice, so a second version is somebody else's work, and so is a delete marker. Fetch the version by its id, because a plain download gives the newest one:

  ```
  aws s3api get-object --bucket example-wrm-backups --key KEY --version-id VERSION BACKUP.wrmbak.age
  ```

- Compare with the **SIEM**: every scheduled and manual backup writes an entry `backup.run` with `object` and `manifest_sha256`. `wrm -restore-test` prints the `manifest_sha256` of the file you have. If the SIEM received an entry with the same value at that time, the file is the one WRM made then.

## 7. Warm standby

A second server on which WRM is installed but **stopped**. When the first one is lost, restore the newest backup there, start it and point the name to it. This is not the same as [several nodes](NODES.md), which work on one PostgreSQL database at the same time. A standby has a database of its own: **never let both run at once.** Each would work from its own database: a password rotated in one is wrong in the other, and both send notifications and write backups.

### Prepare it

1. Install the same WRM version as on the first server, as a service, then stop it and keep it from starting:

   ```
   sudo ./wrm-pro-linux-amd64 -install-service
   sudo systemctl disable --now wrm
   ```

   On updates, update the standby **first**. A backup can be restored by the same or a newer version, not by an older one.
2. Copy what a backup does not hold: the environment file (`/var/lib/wrm/wrm.env`), the TLS certificate and its key, and, if you need them, recordings and addon files. With an S3 [file storage](FILE-STORAGE.md) the standby reads them from there; set `WRM_FILE_STORAGE=local` while you only test it, and remove that line at the switch. Set up guacd too when you use RDP or VNC.
3. **The encryption key.** With a key store give the standby access of its own (its own AppRole, managed identity or IAM role), so that you can withdraw either server alone. Without one, keep the key where the person who does the switch can get it, not on the standby.
4. Allow the address of the standby in the firewalls of your servers, in `ssh_ca_source_address` when you use the SSH CA, and in the redirect addresses of your identity provider if its name differs. Passkeys only work under the name they were made for, so let the standby take over the **same** name.
5. Set the time to live of the DNS name to a few minutes, or put both servers behind a load balancer or a floating address with only the first one active.

### On demand or on a schedule

**On demand (recommended).** The age private key stays offline. For the switch a person brings `identity.txt`, downloads the newest backup and restores it. The standby holds nothing worth stealing until then.

**On a schedule.** The standby downloads and restores the newest backup, for example every hour, so a switch is only a start. The price: `identity.txt` is on an online server, and whoever takes that server can open **every** backup made for that key. If you choose this:

- make a **separate** age key pair for the standby and add its public key as another line in *Admin → Backups*, so that you can stop using it without touching your offline key;
- leave *Include the encryption key* off, or use a key store, so that the backups alone do not reveal stored passwords;
- use a storage key that may only list and read (`s3:ListBucket`, `s3:GetObject`), not the key of WRM.

```sh
#!/bin/sh
# /usr/local/sbin/wrm-standby-restore: run by root from a timer on the STANDBY only
set -eu
umask 077
systemctl is-active --quiet wrm && { echo "WRM runs here: this server is not the standby any more"; exit 0; }
BUCKET=example-wrm-backups
PREFIX=wrm-backups/INSTALLATION/          # see the path in Admin → Backups
DATA=/var/lib/wrm
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
KEY=$(aws s3api list-objects-v2 --bucket "$BUCKET" --prefix "$PREFIX" \
  --query "sort_by(Contents[?ends_with(Key, '.wrmbak.age')], &LastModified)[-1].Key" --output json | tr -d '"')
aws s3 cp --only-show-errors "s3://$BUCKET/$KEY" "$TMP/latest.wrmbak.age"
wrm -env-file "$DATA/wrm.env" -restore "$TMP/latest.wrmbak.age" -age-identity /etc/wrm-standby/identity.txt -data-dir "$DATA" -force
# -force keeps every database it replaced; here one day of them is enough
find "$DATA" -maxdepth 1 -name 'remote_manager.db*.before-restore-*' ! -name '*.key.*' -mtime +0 -delete
```

Watch that it runs: a standby whose last restore failed weeks ago is worse than none, because you count on it. Every successful run is also a restore test.

### Switch

1. **Make sure the first server is off** and stays off: stop and disable the service, or shut the machine down. If you cannot reach it, cut its network.
2. Restore the newest backup on the standby (above). When the backup is less than a minute old, the key commands ask you to wait a minute, because the backup says that WRM was running.
3. `systemctl enable --now wrm`, then `wrm -env-file /var/lib/wrm/wrm.env -doctor`.
4. Move the name: DNS record, load balancer or floating address.
5. Sign in, open a connection, and look at *Admin → Security* and *Admin → Audit log → Verify integrity*.

**What you lose:** the changes since the newest backup, at most one interval (15 minutes by default), and open sessions; everybody signs in again. Passwords rotated in WRM in that time are the case to plan for: the servers have the new ones, the backup has the old ones. The audit log in your SIEM shows which (`credential.rotated`).

**How long it takes:** the restore itself needs seconds for a small database and minutes for one of several gigabytes. Most of the time goes to noticing, deciding, finding `identity.txt` and DNS. Practise the switch once and write down the time; that is your real recovery time.

**Going back** is the same switch in the other direction. Before the old server starts again, restore the newest backup on it. Never start it with its old database.

## 8. After a compromise

First decide how far it went:

- **One account** (stolen password, laptop or session): *Admin → Users → ⋯ → Stop user* ends everything of that account and disables it. Then replace what that account could see. The rest of this section is not needed.
- **The WRM server** (somebody had root or administrator rights on it, could read its files or memory, or you cannot rule it out): **every secret stored in WRM is known to the attacker.** A database in which the secrets are encrypted does not help, because the server also had the key. Follow all the steps.

You need: `identity.txt`, a key that can read the backup bucket, a clean server, access to the key store if you use one, and one or two people who can log in to your servers without WRM.

### A. Contain it (minutes)

1. **Lock WRM down**: *Admin → Security → Lock down WRM*, or `wrm -env-file /var/lib/wrm/wrm.env -lockdown on -lockdown-reason "incident"` on the host. Everybody except break-glass administrators is out, AI stops, shares pause. This stops people and stolen sessions. It does not stop somebody who controls the server itself.
2. **Cut the server off**: block its address on your firewalls, above all towards the servers it manages (SSH, RDP, WinRM, management controllers).
3. **Keep the evidence**: take a snapshot of the machine, with memory if you can, *before* you stop it. Then stop WRM and leave the machine off the network. Do not clean it, and do not use it again.
4. **Withdraw what the server could use on its own**, from another computer:
   - its access in the **key store** (disable the AppRole, identity or role). A copied wrapped key cannot be opened from then on;
   - its key for the **backup bucket**. The locked copies are safe, but the key could still write;
   - the **SSH CA**: somebody with the CA key can sign a login for every server that trusts it. Remove `/etc/ssh/wrm_user_ca.pub` from `TrustedUserCAKeys` on the servers (the installer put it into `/etc/ssh/sshd_config.d/50-wrm-ca.conf`, or into a marked block at the top of `/etc/ssh/sshd_config`) and reload sshd;
   - its **client secret** at the identity provider, and the sessions it holds there.

### B. Find the time

5. Look for the first sign in places the attacker could not change: the **SIEM** copy of the audit log, the log of the key store (every use of the key outside a start of WRM needs an explanation), the access log of the bucket, the firewall.
6. Choose the newest backup that **the storage wrote** before that time, as described in [Which backup](#which-backup): by `LastModified` and not by the date in the path, the oldest version of its path, and with the `manifest_sha256` that the SIEM received. Locked backups cannot be changed later, but the attacker could write new ones with an old date. When in doubt, go back further.

### C. Build a clean server

7. Install a fresh operating system and WRM from a [release](https://github.com/vedranius/web-browser-RDM-public/releases) whose signature you checked. Do not copy programs, scripts or addon files from the old server. Install the service, then stop it, and keep the machine reachable only from your own address until step 13.
8. Give it **new** access in the key store, and put the new values into `/var/lib/wrm/wrm.env`. Restore the backup:

   ```
   sudo systemctl stop wrm
   sudo wrm -env-file /var/lib/wrm/wrm.env -restore BACKUP.wrmbak.age -age-identity identity.txt -data-dir /var/lib/wrm -force
   ```

   Put the encryption key in place when the command asks for it (at the path and with the owner it prints), and remove `identity.txt` again.
9. **Before the first start**, in this order:

   ```
   sudo wrm -env-file /var/lib/wrm/wrm.env -lockdown on -lockdown-reason "rebuilt after an incident"
   sudo wrm -env-file /var/lib/wrm/wrm.env -reset-password ADMIN -reset-2fa
   sudo wrm -env-file /var/lib/wrm/wrm.env -rotate-encryption-key
   sudo wrm -env-file /var/lib/wrm/wrm.env -rotation-list -format csv > rotation-list.csv
   ```

   - The **lockdown** makes sure that nobody signs in with a stolen password or an old session while you work.
   - **ADMIN** is a break-glass administrator: the backup holds the old password hash and old sessions, and this replaces both. If there is no break-glass administrator, the lockdown would keep you out too. Leave it off then, and rely on the firewall from step 7. Where the level asks for a confirmation of the reset, add `-reset-code` with the current 2FA code, or run the command again after an hour.
   - The **new encryption key** comes before new passwords, so that nothing new is ever stored with the key the attacker has. It also renews the secret that signs short-lived tokens. Move the `….old-…` file off the server.
   - The rotation list is your work list for part D.
10. Start WRM, sign in as that administrator, set the new password and 2FA, and look at *Admin → Security*: users and administrators you do not know, changed settings, addons, notification channels and webhooks you do not know, SIEM still on.

### D. Replace every secret

11. Work through the **rotation list** from top to bottom; it is sorted by how far each secret reaches. Change each secret **where it is valid** (on the server, at the provider) and then in WRM. Tick it off in the last column. Entries with `auto_rotate` can be changed by WRM: *Credentials → Rotate…*.
    - An SSH key is replaced only when its old public key is gone from `authorized_keys` on every server.
    - Secrets that were in WRM *earlier* are not on the list. If the attacker was there for long, think of those too.
12. Check the **servers** as well. The attacker could log in to all of them. Look for logins from the address of WRM that WRM did not make (compare with the audit log in the SIEM), new accounts, keys in `authorized_keys`, scheduled tasks and services.

### E. Open again and look back

13. Make a new storage key for the backups, a new report token, and start a backup by hand. Test its restore.
14. End the lockdown (*Admin → Security → End lockdown*, or `wrm -lockdown off`), then move the name to the new server. Everybody signs in again and connects AI apps again.
15. **Read the audit log of the old server.** *Verify integrity* finds entries that somebody changed or removed **without the encryption key**. An attacker with full control of the server had that key and could rewrite the log so that the check passes. What settles it is a copy outside the server: compare with the SIEM, and with the number of entries and the last hash that every locked backup records (`backup.audit` in the report of `wrm -restore-test`).
16. Write down what happened and when, what you replaced, and what would have made it shorter. Usual candidates: 2FA for everybody, an address allowlist, a key store, the SSH CA instead of stored keys, and fewer stored passwords.

### The rotation list

`wrm -rotation-list [-format csv|json]` on the host, or *Admin → Security → Lockdown → Rotation list*. It names every stored secret with its kind, owner, where it is valid, the connections that use it, when it was last changed and how to replace it. **It never contains a value**, and it needs no key: it also works on a stopped WRM and on a restored copy. Still treat it as confidential, because it is a map of your systems. In the app it asks for a fresh confirmation that it is you, and it is written to the audit log (`security.rotation_list`).

It covers WRM's own key, the login of the key store, the TLS key, secrets in WRM's environment (by variable name), SSH CA keys, SSH keys, credentials, connections and their management controllers, proxies, sign-in providers (OIDC, LDAP, SCIM), storages, Git, CI and inventory tokens, monitoring, AI providers and AI connections, SIEM, notifications and mail, addon secrets, Bitwarden and Medium profiles, passwords and 2FA of users, and share links. Encrypted values that it has no name for, for example from a newer version, are counted as `other`, so that nothing is left out silently.

It does not know secrets inside notes, snippets, recordings and terminal history, in the environment of other programs, or on the servers themselves.

## Limits

- One backup may have at most 5 GB (one S3 upload). WRM reports an error above that.
- Whoever controls the WRM server can stop new backups or write false ones, also with an old date in the path, and can read the live database. The protection is about the copies that already exist. That backups stopped shows on the Security page, and administrators are notified after a failure; an attacker with full control of the server can suppress both, so also watch the bucket from outside.
- Object Lock is enforced by the storage provider. WRM checks that the bucket reports it, not how the provider implements it.
