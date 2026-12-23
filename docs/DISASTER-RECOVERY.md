# Disaster recovery

How to keep copies of WRM PRO that survive a broken disk, ransomware or a complete takeover of the WRM server, and how to get back from one of them. The same subject, shorter, is in the app: **?** → *Protected backups and restore*.

## What protects what

| Situation | What helps |
|---|---|
| Disk or server lost | Any recent backup outside the server |
| Ransomware, or somebody with root on the WRM server | Backups that the server can neither delete nor overwrite (Object Lock, write-only key) |
| Backup storage or its account read by a stranger | Backups encrypted with [age](https://github.com/FiloSottile/age) for a private key that is stored nowhere online |
| Backups turn out to be unusable on the day they are needed | A regular restore test on another computer |

A backup holds the WRM **database**: connections, users, settings, stored secrets (still encrypted with WRM's encryption key), the audit log and history. It does not hold session recordings, addon files, TLS certificates or the service's environment file. Copy those separately when you need them.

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
      "Sid": "ReadLockConfiguration",
      "Effect": "Allow",
      "Action": "s3:GetBucketObjectLockConfiguration",
      "Resource": "arn:aws:s3:::example-wrm-backups"
    }
  ]
}
```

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
3. Look at the four checks. All of them should be green, except *Restore test*, which comes next.

If somebody later changes the storage's address, bucket or prefix, backups stop with an error until an administrator saves the target again. An edited storage can therefore not redirect them silently.

The settings can also come from the environment, which locks them on the page: `WRM_BACKUP_ENABLED`, `WRM_BACKUP_STORAGE_ID`, `WRM_BACKUP_PREFIX`, `WRM_BACKUP_INTERVAL_MINUTES`, `WRM_BACKUP_LOCK_DAYS`, `WRM_BACKUP_RECIPIENTS` (comma-separated) and `WRM_BACKUP_INCLUDE_KEY`.

### Include the encryption key?

Stored passwords and private keys in the database are encrypted with WRM's encryption key (`remote_manager.db.key`, `<data dir>/keys/wrm.key`, `ENCRYPTION_KEY_FILE` or `ENCRYPTION_KEY`).

- **Off (default).** Two things are needed for a full restore: the age private key **and** your own copy of the encryption key. Make that copy now and keep it apart from the backups. Without it everything comes back except the stored secrets.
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

**Send the report to WRM** (optional). *Admin → Backups → Create a report token* gives a token that is good for this one thing:

```
curl -fsS -H "Authorization: Bearer $WRM_REPORT_TOKEN" --data-binary @report.json https://wrm.example.com/api/admin/backups/restore-report
```

WRM accepts a success only for a backup it made itself in the last 90 days, and only within 7 days of the test. It warns on the Security page when no successful test of a recent backup arrived for 35 days, and notifies administrators at once when a test failed. The report is a reminder and a record, not proof against an attacker: whoever holds the token, or the WRM server, could send or store a false one. Keep the original `report.json`.

## 6. Restore

1. **Choose the backup.** After a takeover take one from *before* it. The attacker could still write new backups, but could not change the old ones. The path contains the date: `<prefix>/<installation>/yyyy/mm/dd/<time>.wrmbak.age`. If objects seem to be missing, list the versions: `aws s3api list-object-versions --bucket example-wrm-backups --prefix wrm-backups/`.
2. **Prepare a clean server** with the same WRM version as the backup or a newer one, and make sure WRM is **stopped** (`systemctl stop …`, or stop the Windows service).
3. **Restore:**

   ```
   wrm -restore 20261222T000012Z-daily.wrmbak.age -age-identity identity.txt -data-dir /var/lib/wrm
   ```

   `-data-dir` is the directory with `remote_manager.db`. The command runs all the checks above first. It refuses when a WRM is using the database, or when a database is already there and `-force` is missing. With `-force` the old database is renamed to `….before-restore-<time>`, not deleted.
   With a key store, set the `WRM_KEYSTORE…` variables of the installation for this command. It lets the key store open the wrapped key from the backup, checks that it belongs to the database, and puts the wrapped file in place; the plain key never reaches the disk. If the key store is gone and the key is in the backup, the command writes a plain key file and says so.
4. **Put the encryption key in place** if it was not in the backup. The command prints where.
5. **Remove `identity.txt`** from the server again.
6. **Start WRM**, sign in and look at *Admin → Security* and *Admin → Audit log → Verify integrity*.

After a takeover, also treat every secret in WRM as known to the attacker: rotate the stored passwords and SSH keys, revoke API tokens and AI connections, sign everybody out, and give WRM a new storage key. The restored WRM keeps the settings of the old one, so it goes on writing backups to the same place.

## Limits

- One backup may have at most 5 GB (one S3 upload). WRM reports an error above that.
- Whoever controls the WRM server can stop new backups or write false ones, and can read the live database. The protection is about the copies that already exist. That backups stopped shows on the Security page, and administrators are notified after a failure; an attacker with full control of the server can suppress both, so also watch the bucket from outside.
- Object Lock is enforced by the storage provider. WRM checks that the bucket reports it, not how the provider implements it.
