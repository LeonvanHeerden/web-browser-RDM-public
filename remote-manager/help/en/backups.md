---
id: backups
title: Protected backups and restore
section: Administration
order: 171
summary: Encrypted copies of the WRM database that a taken-over server can neither read nor delete, and how to restore them.
keywords: recovery file, password, copy before upgrade, backup, restore, restore test, disaster recovery, ransomware, s3, object lock, immutable, compliance, age, age-keygen, encryption, private key, retention, schedule, database, snapshot, write-only
ui: #modal-admin
open: admin:backups
admin: true
---
**Admin panel → Backups**.

## The simple way: a recovery file
**Save the recovery file…** downloads one file with the whole database and the encryption key, locked with a password.
1. Copy the password into your password manager. WRM shows it only once and does not keep it: **without it nobody can open the file**.
2. Tick **I have saved the password** and press **Download the file**.
3. Keep the file outside this computer: on another one, a USB stick or a cloud drive.

Save a new one after you added servers or passwords. To bring it back, stop WRM and run `wrm -restore FILE -data-dir DIR`; it asks for the password. The file is not offered when the policy *Allow export of passwords & keys* is off or the key is in a key store.

## Before every upgrade
WRM copies its database and key by itself before a new version changes anything. The page shows the folder; the last three copies stay. Restore one with `wrm -restore FOLDER -data-dir DIR -force`. These copies are on the same computer, so they do not replace the recovery file. A key that you keep elsewhere is not in them.

## Protected backups in a storage

WRM can copy its own database to an S3 storage every few minutes. The copies survive even when someone takes over the WRM server:
- they are **encrypted** for a key that WRM does not have, so WRM can write backups but cannot read old ones,
- they are **locked** with S3 Object Lock in compliance mode, so nobody can delete them before their date.

It is off until you set it up.

## Set it up
1. **Make a key pair on another computer** (not on the WRM server) with [age](https://github.com/FiloSottile/age): `age-keygen -o identity.txt`. It prints the public key, `age1…` (about 2,000 characters with newer versions of age; copy all of it). Keep `identity.txt` offline in two places. **Without it no backup can ever be opened.** For a second person, make a second pair; any one of the keys can restore.
2. **Make a bucket** with *versioning* and *Object Lock* turned on. Most providers allow Object Lock only when the bucket is created. Add a lifecycle rule that removes old versions after the lock ends, because WRM never deletes a backup.
3. **Make a storage key that may only write** to that bucket: `s3:PutObject`, `s3:PutObjectRetention` and `s3:GetBucketObjectLockConfiguration`, nothing that deletes. Where the provider supports it, also refuse every write without the header `If-None-Match`; WRM always sends it, and then nobody can put a second version on the path of an old backup.
4. In WRM add the bucket under **Storages** as an administrator.
5. Open **Admin panel → Backups**, choose the storage, paste the public key, turn on **Protected backups** and press **Save and check the storage**. WRM asks you to confirm it is you, checks the bucket and starts the first backup.

docs/DISASTER-RECOVERY.md on GitHub has ready-made policies for the bucket and the key.

## What the checks mean
The same checks are on the Security page:
- **Backup of WRM:** when the last copy was stored. It warns when the last one is older than two intervals.
- **Backups cannot be deleted from here:** WRM writes a small probe object and tries to delete it, when you save and once a day. The good answer is a refusal. *Can hide backups* means the key can put a delete marker over a backup: the locked version is still there, but looks deleted.
- **Backups are immutable:** the bucket has Object Lock.
- **Old backups cannot get a newer version:** Object Lock keeps an old version, but a newer one on the same path hides it. WRM never writes to a path twice. The check is green when the storage refuses it to everybody who has the key; otherwise it is a note, not a warning.
- **Restore test:** the last successful test that was reported here.

When two backups in a row fail, administrators get a security alert.

## The encryption key
Stored passwords and keys in the database are encrypted with WRM's own key (`remote_manager.db.key`, `keys/wrm.key` or `ENCRYPTION_KEY`). **Include the encryption key** decides who can read them after a restore:
- **Off (default):** the backup does not contain it. Keep a copy of the key somewhere else; a restore needs both.
- **On:** the age private key alone restores everything, so whoever gets it can read every stored password.

With a **key store** (see *Key store and encryption key*) the backup always carries the *wrapped* key. When it is off, a restore needs the age private key **and** the key store: if the key in the key store is deleted, the stored passwords are lost, in every backup too. Turn it on, or keep an offline copy of the plain key, when that risk is too big.

## Test a restore
On a separate computer that has `identity.txt` and a downloaded backup:
`wrm -restore-test BACKUP.wrmbak.age -age-identity identity.txt > report.json`

It restores into a temporary folder, checks the SHA-256, the SQLite file and the audit log, deletes the copy and writes a report. To check the content of the newer audit entries too, it needs the encryption key (in the backup, or `ENCRYPTION_KEY_FILE`). Without it the report says that they were **not checked**.

The test does not prove **when** the backup was made: the file says that itself. The report has a `manifest_sha256`; the audit log in your SIEM has the same value in the entry `backup.run` of a real backup.

**Create a report token** lets that computer send its report to WRM. The token is shown once and can do nothing else.

## Restore
1. Install the same or a newer WRM version and **stop it**.
2. Download the backup you want. Use an account of your own for that, not WRM's write-only key.
3. `wrm -restore BACKUP.wrmbak.age -age-identity identity.txt -data-dir DIR`, where `DIR` is the data directory of WRM. If a database is already there, add `-force`; the old one is kept next to it.
4. If the encryption key was not in the backup, put your copy where the command says, with the owner it names. WRM does not start with a missing or another key. With a key store set the `WRM_KEYSTORE…` variables before step 3; the key store then opens the wrapped key from the backup.
5. Start WRM, sign in, and check the Security page.

The command refuses to work while WRM is running, and changes nothing when a check fails.

## Good to know
- Every copy is a full one, so the space used is about: size × copies per day × days locked. The page shows an estimate. A longer interval makes the biggest difference.
- Recordings and addon files are not in the backup, only the database. When they are kept in a *File storage*, the backup holds the keys that open them, so they come back with it.
- After a takeover, trust only copies from before it: the attacker can still write new ones, also **with an old date in the path**, but cannot touch the old ones. Choose by the time at which the **storage** wrote the object (*LastModified*), take the **oldest version** of its path, and compare `manifest_sha256` with the SIEM. All the steps are in *After an incident*.
