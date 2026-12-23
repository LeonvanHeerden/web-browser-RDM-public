---
id: file-storage
title: File storage for recordings and addons
section: Administration
order: 173
summary: Keep session recordings and addon files encrypted in an S3 storage instead of on the WRM server, move them there and back, and what to do when something is wrong.
keywords: file storage, shared storage, s3, object storage, recordings, session recording, addon files, disk full, disk space, encryption, encrypted, bucket, move files, migrate, several servers, cluster, node, high availability, backlog, upload, damaged file, retention
ui: #modal-admin
open: admin:filestorage
admin: true
---
**Admin panel → File storage**.

WRM keeps session recordings and addon files on the disk of its own server. That is the default and needs no setup. You can also let WRM keep them in an S3 storage:
- the disk of the server does not fill up with recordings,
- recordings survive when that server is lost (together with a backup of the database, see below),
- several WRM servers can work together, because all of them reach the same files, see *Several WRM servers*.

## What goes there
- **Session recordings**, terminal and desktop.
- **Addons**, those of the organisation and personal ones. A working copy stays on the server, because WRM runs addons from the disk. Before an addon is used, WRM compares the copy with what was installed and fetches it again when it differs.
- **Addon drafts** of the AI assistant.

Everything else stays on the server on purpose: the database, the encryption key, TLS certificates, Bitwarden and Medium profiles, tools WRM downloaded, logs and temporary files. They belong to that one server, or must never be in the same place as the data.

## How it is protected
- Every file is **encrypted before it leaves WRM**, each with its own key. The keys are in the database, encrypted like every other secret. The storage provider sees only random names, sizes and times.
- When a file comes back changed, shortened or exchanged for another one, WRM **refuses it**, writes it to the audit log and warns the administrators.
- When a recording is deleted or its time is up, its key is deleted at once. From then on nobody can open the copy in the storage, and WRM removes it as soon as the storage allows it.

**Without the database and the encryption key of WRM nobody can open these files, and WRM cannot either.** So set up *Protected backups* first, and keep a copy of the key. A recording made after the last backup cannot be opened after a restore.

## Set it up
1. Make a bucket for it, or use a folder of an existing one. Do **not** turn on *Object Lock* and do not add a lifecycle rule that deletes or archives objects: WRM must be able to delete what is past its retention, and to read everything else.
2. Make a storage key that may write, read, list and delete in it (`s3:PutObject`, `s3:GetObject`, `s3:ListBucket`, `s3:DeleteObject`, and `s3:DeleteObjectVersion` if the bucket keeps versions). Do not use the write-only key of the backups.
3. In WRM add the bucket under **Storages** as an administrator.
4. Open **Admin panel → File storage**, choose **In an S3 storage, encrypted**, pick the storage and press **Save**. WRM asks you to confirm it is you, then writes a small file, reads it back and deletes it. If that fails, nothing changes.

From then on every new recording goes there. A recording is always written to the server first and uploaded when the session ends. WRM reads the uploaded copy back, compares it, and only then deletes the local file.

## Move what is already there
- **Move to the storage** uploads the older recordings, and also brings files from an earlier storage to the current one.
- To go back, choose **On this server**, save, and press **Move back to this server**. Do this **before you install an older version of WRM**: it cannot read the storage.

You can keep working while files are moved. After a restart of WRM, or when the storage did not answer for a while, it goes on where it stopped. A file is deleted in the old place only after the new copy was checked.

## When something is wrong
- **The storage does not work:** sessions, signing in and starting WRM do not depend on it. New recordings wait on the server and are uploaded later; the page shows how many and since when. Only recordings that are already in the storage cannot be played meanwhile. After half an hour administrators get a notice.
- **The address was changed:** somebody edited the storage after it was confirmed here. WRM stops using it until an administrator confirms the new address. If you do not know who changed it, find out first.
- **The administrator who owns the storage left:** add the same storage again (same address, bucket and prefix) as another administrator, choose it here and save. WRM finds its files again.
- **Damaged files:** something in the bucket was changed or deleted. If the bucket keeps versions, bring the object back there.
- **The key may not delete:** deleted recordings are unreadable at once, but the objects stay and take up space. Give the key the right to delete.
- **Unknown objects:** after a restore from an older backup the bucket can hold objects the database does not know. **Look for them** shows how many; you can delete them. Do not do that from a test copy of WRM.

The Security page has the same check, *File storage*. While sessions are recorded, a storage that fails or lags behind is a serious finding at the Business and Enterprise levels.

## A test copy or a standby server
A second WRM started with a copy of the database would upload and delete in the same storage as the first one. Set `WRM_FILE_STORAGE=local` in its environment: it can then play what is in the storage, but changes nothing there. Remove it when the second server takes over for good.

## Good to know
- Changing the encryption key of WRM (`wrm -rotate-encryption-key`) does not touch the stored files: only their keys in the database are encrypted again. If you think the keys themselves are known to someone, move the files back and then to the storage again; every file gets a new key.
- One file can have at most 5 GB. A larger recording stays on the server and is listed on the page.
- The upload and the check need some free space in the data folder, about as much as the largest recording.
