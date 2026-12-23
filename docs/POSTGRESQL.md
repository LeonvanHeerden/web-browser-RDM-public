# WRM on PostgreSQL

WRM PRO keeps its data in one SQLite file next to the program. That needs no setup and is the right choice for most installations. From v14.56.0 WRM can use a **PostgreSQL** database instead, for example a managed one of your cloud provider. Without `DB_URL` nothing changes.

The same steps, shorter, are in the app: **?** → *WRM on a PostgreSQL database*.

## When it makes sense

| You want | SQLite | PostgreSQL |
|---|---|---|
| One server, no extra parts to run | **yes** | |
| Point-in-time recovery and a replica run by your provider or database team | | **yes** |
| The database on another machine than WRM | | **yes** |
| [Several WRM servers](NODES.md) that work together | | **yes** |

PostgreSQL does not make WRM faster. It also does not protect the stored passwords by itself: they are encrypted with WRM's own [encryption key](../remote-manager/help/en/key-store.md) in both cases, and that key stays outside the database.

## 1. Prepare the database

PostgreSQL **14 or newer**, encoding `UTF8`. Give WRM an account of its own that owns one database and has no other rights:

```sql
CREATE ROLE wrm LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE PASSWORD '…';
CREATE DATABASE wrm OWNER wrm ENCODING 'UTF8' TEMPLATE template0;
REVOKE ALL ON DATABASE wrm FROM PUBLIC;
```

- **Network:** the database must only be reachable from the WRM server (with several, from each of them): a private network (VPC) and a firewall rule for that address. Never give it a public address.
- **Distance:** put it in the same region as WRM. Every click needs several queries, so a database 30 ms away makes the whole interface slow.
- **Connections:** WRM uses up to 10 connections and one more that marks the running server. Change the number with `pool_max_conns` in `DB_URL` (at least 4). With several servers each one has its own.
- **PgBouncer** and similar: use the direct port or a pool in *session* mode. *Transaction* mode does not work, because WRM holds a lock for as long as it runs; WRM recognises such a pool and does not start.
- **Several servers** in `DB_URL` (`db1.example.com,db2.example.com`) are allowed: WRM uses the one that can be written. An address that leads only to a replica is refused.
- **Extensions** are not needed. WRM creates its tables, a few functions named `wrm_…` and the triggers that keep the audit log append-only in the first schema of the account's `search_path`.

## 2. Tell WRM about it

| Variable | Meaning |
|---|---|
| `DB_URL` | `postgres://wrm@db.example.com:5432/wrm`. With it WRM uses PostgreSQL. |
| `DB_PASSWORD_FILE` | File with the password (mode `0600`, readable by the WRM account). Better than a password inside `DB_URL`. WRM reads it for each new connection, so a changed password needs no restart. |
| `WRM_DB_INSECURE` | `1` accepts a connection without a checked certificate. The Security page then shows a serious finding. |

`DB_PATH` stays important: the encryption key, addons, recordings and other files are kept next to that path, also with PostgreSQL.

**TLS is required.** WRM connects only with `sslmode=verify-full`, which is also what it uses when `DB_URL` says nothing: encrypted, with a certificate of a known authority for exactly that name. For a private authority add its certificate: `?sslrootcert=/etc/wrm/db-ca.pem`. Managed databases often have one to download. Client certificates work with `sslcert` and `sslkey`.

Write a space in a parameter as `%20`, for example `?options=-c%20statement_timeout%3D30s`.

A database on the same machine can be used through its Unix socket, without TLS: `postgres://wrm@localhost/wrm?host=/var/run/postgresql`.

Check it with `wrm doctor` in the environment of the service (`sudo wrm -env-file /var/lib/wrm/wrm.env -doctor`).

**The commands on this page** call the program `wrm` and use the paths of a Linux service (`/var/lib/wrm`). `-install-service` does not make a command of that name. Give it one once: `sudo ln -sfn /path/to/wrm-pro-vX.Y.Z-linux-amd64 /usr/local/bin/wrm`. The installer prints this line with the right path, and the account the service runs as; `wrm -service-status` shows the service. In Docker Compose use `docker compose run --rm wrm …`.

## 3. Move an existing installation

1. Update WRM to this version and let it start once on SQLite.
2. Make a backup (*Admin → Backups*, or copy the file while WRM is stopped).
3. **Stop WRM.** On a system service: `sudo systemctl stop wrm`.
4. Copy the data into the **empty** database:

   ```
   sudo -u ACCOUNT env DB_URL='postgres://wrm@db.example.com:5432/wrm' DB_PASSWORD_FILE=/var/lib/wrm/db-password \
     wrm -env-file /var/lib/wrm/wrm.env -migrate-to-postgres
   ```

   `ACCOUNT` is the account the service runs as: `systemctl show -p User --value wrm` (nothing or `root`: leave `-u ACCOUNT` out).

   Everything is copied in one transaction. WRM compares the number of rows and a checksum of every table, and checks the audit log on both sides. If anything differs, nothing is copied. The SQLite file is not changed.
5. Read the notes it prints. SQLite accepts things PostgreSQL does not, so WRM names what it adjusted: an empty text in a number column, bytes that are not text, rows whose parent no longer exists. Texts of more than about 2700 bytes in a column with an index (names, addresses) do not fit into PostgreSQL: WRM names those rows before it copies anything.
6. Add `DB_URL` and `DB_PASSWORD_FILE` to the environment file of the service, leave `DB_PATH` as it is, and start WRM.
7. Look at *Admin → Security*: *Connection to the PostgreSQL database*, *Rights of WRM's database account* and *Audit log integrity* must be green.
8. Keep the old file until you trust the new database, then delete it: it holds the same secrets.

A new installation needs only steps 1 and 2 of this page: set `DB_URL` before the first start.

## 4. Backups

Use both, because they protect against different things:

- **Point-in-time recovery of the provider** for mistakes and broken hardware. Whoever takes over the provider account can usually delete it.
- **[Protected backups](DISASTER-RECOVERY.md) of WRM** for a takeover. They work as with SQLite: WRM writes a consistent copy of the database **into a SQLite file**, encrypts it and stores it with Object Lock. So a restore test needs no PostgreSQL.

`wrm -export-db FILE` writes the same kind of copy, not encrypted as a whole, for your own use. It only reads the PostgreSQL database, so WRM may keep running. The stored secrets in it are encrypted with WRM's key.

**Restore into PostgreSQL:** restore the backup into a file, then move that file into an empty database.

```
sudo wrm -restore wrm-….wrmbak.age -age-identity identity.txt -data-dir /var/lib/wrm
sudo wrm -env-file /var/lib/wrm/wrm.env -migrate-to-postgres -db /var/lib/wrm/remote_manager.db
```

Or run WRM on the restored file for the time being: remove `DB_URL` and start it.

## 5. Going back to SQLite

Stop WRM, run `wrm -export-db /var/lib/wrm/back.db`, set `DB_PATH` to that file, remove `DB_URL`, and **move the files that belong to the old path** to the new name (`remote_manager.db.key` to `back.db.key`, the same for `.addons`, `.bitwarden` and `.medium`). It is simpler to give the exported file the old name after you put the old one away.

A version before v14.56.0 does not know `DB_URL`: it would silently start on the old SQLite file. Go back to SQLite first.

## Good to know

- **When the database does not answer,** WRM answers `503` and tries again; nobody is signed out, and open terminals and desktops go on. A statement without an answer ends after a minute, for example when a firewall drops the connection without a word; a broken connection is usually noticed within 30 seconds.
- **Start and backups:** a start or a `wrm` command that has nothing to change in the schema does not wait for a running `pg_dump` and does not block it. When an update needs a new column while another program holds the table, WRM stops with *Schema error … Another program uses this table*: start it again when the backup has finished.
- **One writer at a time.** WRM was written for SQLite, where only one change happens at a time, and it keeps that rule on PostgreSQL with a lock. Do not change WRM's tables with other programs while it runs; reading is fine.
- **One server at a time,** unless every one of them is a [node](NODES.md). The running server holds a lock in the database. A second one waits a minute for the first to stop and then ends with a message, before it has read or changed anything. When the running server loses its connection, it takes the lock again; it stops only when another server has it by then.
- **Rotating the encryption key** (`wrm -rotate-encryption-key`) works the same way. PostgreSQL keeps the old encrypted values in its files until `VACUUM` ran, in its write-ahead log, and in backups. If the old key is known to somebody, change the stored passwords too, as after any leak.
- **New sessions during an outage** are refused, because WRM could not record them. Audit entries and the end of sessions stay in memory and are stored afterwards; they are also in the program log (`AUDIT` lines) at once. Do not kill WRM while the database is away: what waits would only be in that log.
- **A superuser of the database** can switch off the append-only triggers of the audit log. The signatures still show a change (*Verify integrity*), and entries sent to a SIEM cannot be taken back.
- `NUL` characters cannot be stored in PostgreSQL. WRM writes `␀` instead.
- **Tested with** PostgreSQL 16 on the same network. The whole Go test suite also runs on PostgreSQL in CI.
