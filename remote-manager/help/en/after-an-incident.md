---
id: after-an-incident
title: After an incident
section: Administration
order: 172
summary: What to do when an account or the whole WRM server may be compromised, the rotation list of every stored secret, and a standby server.
keywords: incident, compromise, compromised, hacked, breach, stolen password, stolen laptop, attacker, takeover, lockdown, rotation list, rotate, replace secrets, leaked, disaster recovery, warm standby, second server, failover, forensics, runbook, emergency
ui: #modal-admin
open: admin:security
admin: true
---
Stay calm and go in order. The complete guide, with commands and policies, is docs/DISASTER-RECOVERY.md on GitHub. Print it or save it outside WRM **now**, because you will need it when WRM is off.

## How far did it go?
- **One account** (stolen password, laptop or session): **Admin → Users → ⋯ → Stop user**. It ends everything of that account, pauses its shares (guest links too) and disables it. If WRM says that the database did not store it, stop the user again: they are disconnected, but can still sign in. Then replace the passwords and keys that account could use. Before you enable it again, use **Reset two-factor**: it also removes passkeys that somebody else may have added. That is all.
- **The WRM server itself** (somebody was administrator or root there, or you cannot rule it out): treat **every secret in WRM as known** and follow all the steps below. That the secrets are encrypted in the database does not help, because the server also had the key.

## 1. Contain it
1. **Admin → Security → Lock down WRM**, or on the server `wrm -lockdown on -lockdown-reason "incident"`. Only break-glass administrators can stay. It does not stop somebody who controls the server.
2. Block the address of the WRM server on your firewalls, above all towards the servers it manages.
3. Take a snapshot of the machine as evidence, then stop WRM. Do not clean the machine and do not use it again.
4. From another computer withdraw its access: the login of the **key store**, the storage key of the **backups**, the client secret at the **identity provider**. With the **SSH CA**, remove its public key from the servers: whoever has the CA key can log in to all of them.

## 2. Build a clean server
1. Find out when it began. Trust the **SIEM** copy of the audit log and the log of the key store, not the log on the old server.
2. Install WRM on a fresh machine, stop it, and restore the newest backup from **before** that time (see *Protected backups and restore*). The date in its path proves nothing, because the attacker could write a backup under any date: go by the time at which the **storage** wrote the object, take the oldest version of its path, and compare its `manifest_sha256` with the entry `backup.run` in the SIEM.
3. Before the first start, in this order (as a service with `-env-file /var/lib/wrm/wrm.env`):
```
wrm -lockdown on -lockdown-reason "rebuilt after an incident"
wrm -reset-password ADMIN -reset-2fa
wrm -rotate-encryption-key
wrm -rotation-list -format csv > rotation-list.csv
```
`ADMIN` is a break-glass administrator. Without one the lockdown keeps you out too; then leave it off and let only your own address reach the server.
4. Start WRM, sign in, and check **Admin → Security**, the users and the administrators.

## 3. Replace every secret
**The rotation list** names every secret that WRM stores: what it is, who owns it, where it is valid, which connections use it, and how to replace it. **It never contains a value.** It is under **Admin → Security → Lockdown** (CSV or JSON), and on the server with `wrm -rotation-list`, also while WRM is stopped. Keep it confidential, because it is a map of your systems.

- Work from top to bottom: the secrets that reach furthest come first.
- Change a secret **where it is valid** (server, provider), then in WRM. Changing it only in WRM does not lock anybody out.
- `auto_rotate` = `true`: WRM can change the password on the servers itself (**Credentials → Rotate…**).
- An SSH key is replaced only when the old public key is gone from `authorized_keys` everywhere.
- `other` counts encrypted values the list has no name for.
- Not on the list: secrets in notes, snippets, recordings and on the servers themselves, and those you deleted from WRM earlier.

Check the servers too: logins from the address of WRM that are not in its audit log, new accounts, new keys and scheduled tasks.

## 4. Open again
1. Give the backups a new storage key, make a backup, and test a restore.
2. **Admin → Security → End lockdown.** Everybody signs in again and connects AI apps again.
3. **Verify integrity** of the old audit log finds changes made without the encryption key. Somebody with full control of the server had that key, so compare with the SIEM and with the last hash in your locked backups.

## A standby server
A second server with WRM installed but **stopped** shortens an outage to minutes: restore the newest backup there, start it, and point the DNS name to it.
- **Never let both run at the same time.** Turn the first one off before you start the second.
- A backup does not hold the environment file, the TLS certificate, recordings and addon files. Copy them in advance, or keep recordings and addons in a *File storage*, which the standby then uses too. While it is only being tested, start it with `WRM_FILE_STORAGE=local`.
- You lose the changes since the last backup, at most one interval.
- Update the standby first: an older version cannot restore a newer backup.
- Practise the switch once and note how long it took.
