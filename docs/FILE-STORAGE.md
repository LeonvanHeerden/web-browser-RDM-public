# File storage

Session recordings and addon files can live in an S3-compatible storage instead of on the disk of the WRM server. Every file is encrypted before it is uploaded. It is off by default: without it WRM keeps everything on the local disk, as before.

How to set it up, move files and solve problems is in the help article [File storage for recordings and addons](../remote-manager/help/en/file-storage.md). This page is for whoever runs the server: what goes where and why, the rights the storage key needs, environment variables, restore and standby.

## Where WRM keeps its files

| Files | Where | Shared? | Why |
|---|---|---|---|
| Session recordings (terminal, desktop, AI) | `recordings/YYYY/MM/*.gz` or `WRM_RECORDINGS_DIR` | **yes** | Evidence; every node must be able to play them, and they are what fills a disk. |
| Addons, organisation and personal | `<database>.addons/` | **yes** | Every node must run the same version. The folder stays as a working copy, checked against the hash in the database before use. |
| Addon drafts of the AI assistant | `<database>.addons/.drafts/` | **yes** | Work a user continues on whichever node answers. |
| Database, its journal and copies | `DB_PATH` | no | Not a file to share: [several nodes](NODES.md) need a database server ([PostgreSQL](POSTGRESQL.md)). Copies outside the server are [protected backups](DISASTER-RECOVERY.md). |
| Encryption key, wrapped keys | `<database>.key`, `<data dir>/keys/` | no | Must never be in the same place as the encrypted data. A second node gets it from the key store or from the person who installs it. |
| TLS certificate and key, HTTPS configuration | next to the database, or your own path | no | Belong to the address of one server. |
| Setup code of the first start | next to the database | no | Proves access to this one server. |
| Bitwarden CLI profile and program | `<database>.bitwarden…` | no | A sign-in that lives in a process on this server; its values are encrypted with WRM's key. |
| Medium runtime | `<database>.medium/` | no | Tools, checkouts and keys of deployments that run on this server. |
| OpenCode program and sandbox | next to the database | no | A downloaded program and its processes. |
| Addon apps: containers, sockets | Docker, runtime folder | no | They run on this server. |
| Work folders of backup, restore and upload | `.wrm-…` next to the database | no | Temporary, removed at the end and after a crash at the next start. |
| Diagnostics, health probe files | data folder | no | Describe this server. |
| SIEM file destination | the path you chose | no | A log file on this server, read by an agent on it. |
| Service files, updates, the program | installation folder | no | Installed per server. |

Files uploaded to servers are streamed through WRM and files in the AI chat are kept in memory; neither is written to the disk of the WRM server. Settings, themes, logos and the history of file edits are in the database.

## Settings

Change them in *Admin panel → File storage*. Each change needs a fresh confirmation and is written to the audit log (`file_storage.config`). An environment variable fixes the value and locks it on the page.

| Setting | Variable | Default | |
|---|---|---|---|
| `file_storage` | `WRM_FILE_STORAGE` | `local` | `local` or `s3` |
| `file_storage_id` | `WRM_FILE_STORAGE_ID` | `0` | The storage: number of an entry under *Storages* (an administrator sees it there as `#3`) that belongs to an active administrator |
| `file_storage_prefix` | `WRM_FILE_STORAGE_PREFIX` | `wrm-files` | Folder in the bucket. WRM adds a folder of its own for this installation. |

`WRM_FILE_STORAGE=local` means more than the default: WRM then reads files that are already in a storage, but uploads and deletes nothing there. Use it for a test copy and for a standby.

The address, bucket and prefix of the storage are remembered when an administrator saves. If somebody edits the storage later, WRM stops reading and writing there until an administrator confirms the new address. When the storage is chosen with `WRM_FILE_STORAGE_ID`, its first use counts as the confirmation.

## Rights of the storage key

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {"Effect": "Allow", "Action": ["s3:PutObject", "s3:GetObject", "s3:DeleteObject", "s3:DeleteObjectVersion"],
     "Resource": "arn:aws:s3:::example-wrm-files/wrm-files/*"},
    {"Effect": "Allow", "Action": ["s3:ListBucket"], "Resource": "arn:aws:s3:::example-wrm-files"}
  ]
}
```

- Use another key than for the backups, and best another bucket. A backup key should only be able to write; this one has to read and delete.
- No Object Lock and no lifecycle rule that deletes or archives current objects.
- With versioning turned on, a changed or deleted object can be brought back. WRM deletes the version it wrote; add a lifecycle rule for *noncurrent* versions so that old ones do not pile up.

## How a file is protected

- Each file is encrypted with [age](https://github.com/FiloSottile/age) (ChaCha20-Poly1305 in 64 KB chunks) under a random key of its own. The key is in the database table `file_objects`, encrypted with WRM's encryption key; the object contains nothing that opens it. The number of the object is part of the encryption, so one object cannot take the place of another.
- Names in the bucket are random. The storage provider sees how many objects there are, their sizes and times.
- After an upload WRM reads the object back, decrypts it and compares size and SHA-256. Only then is the local file removed.
- On every read each chunk is checked before it is used, and size and SHA-256 at the end. An addon is unpacked only after the whole archive was checked, with the same rules as an installation, and replaces the old folder in one step.
- Deleting a recording erases its key in the database at once; the object is removed right after, and retried when the storage refuses.
- `wrm -rotate-encryption-key` encrypts the keys in the database again. The objects stay as they are.

What it does not protect from: whoever controls the running WRM server can read every recording, as with local files. Whoever controls the bucket cannot read or change a recording unnoticed, but can delete it.

## When the storage does not answer

Sessions, signing in and starting WRM do not need it. New recordings stay on the local disk and wait; WRM tries again after 30 seconds, then after longer and longer pauses of up to 30 minutes. After half an hour administrators get a notification (`file_storage.failed`), and *Admin → Security* shows the check *File storage*. Installed addons go on from their working copy. An addon whose working copy is missing or out of date is not started (`E_FILE_STORAGE`) until WRM can fetch it.

## Backup, restore and standby

- **The database is needed to read the files**, together with the encryption key. Turn on [protected backups](DISASTER-RECOVERY.md) before you turn this on.
- After a restore, recordings uploaded after that backup cannot be opened: their keys are not in it. They show up as *Unknown objects* on the page and can be deleted there.
- A restored WRM continues with the same storage. **A test copy must be started with `WRM_FILE_STORAGE=local`**, otherwise its retention and cleaning would delete files of the real installation. The same goes for a [warm standby](DISASTER-RECOVERY.md#7-warm-standby) while you only test it.
- **Before going back to an older version of WRM**, choose *On this server* and *Move back to this server*. An older version ignores the table and finds no file for recordings in the storage.

## Audit log

`file_storage.config`, `file_storage.address_confirmed`, `file_storage.checked` / `check_failed`, `file_storage.upload_failed` / `recovered` (once per outage), `file_storage.integrity_failed` (also raises a security alert), `file_storage.moved` / `move_failed` / `move_stopped` (one entry per move), `file_storage.leftovers_deleted` / `leftovers_failed`, `file_storage.deletes_given_up`.

## Limits

- One file can have at most 5 GB (one S3 upload). A larger recording stays on the local disk and is listed on the page.
- Encrypting a file for the upload needs free space next to the database, about the size of the file.
- Files wait on the disk of the node that wrote them until they are uploaded. With [several nodes](NODES.md) a recording can be played everywhere a moment after its session ended.
