---
id: postgresql
title: WRM on a PostgreSQL database
section: Administration
order: 174
summary: Keep the data of WRM in a PostgreSQL database instead of a SQLite file, move an existing installation there and back, and what changes for backups.
keywords: postgresql, postgres, database, sqlite, managed database, db_url, db_password_file, move database, migrate, export, sslmode, verify-full, certificate, tls, superuser, digitalocean, rds, azure database, point-in-time recovery, high availability
ui: #modal-admin
open: admin:security
admin: true
---
WRM keeps its data in one SQLite file. That is the default, needs no setup and is right for most installations. If your company already runs PostgreSQL, or you want the recovery and replicas of a managed database, WRM can use that instead.

It does not make WRM faster. It is what several WRM servers need to work together, see *Several WRM servers*. Stored passwords are encrypted with WRM's own key in both cases, and that key is never in the database.

## Before you start
- PostgreSQL **14 or newer**, in the same region as WRM and reachable only from the WRM server (private network, firewall).
- An account of its own for WRM that owns one empty database and is **not** a superuser.
- A backup of WRM, see *Protected backups and restore*.

## Move an existing installation
1. Update WRM and start it once.
2. **Stop WRM.**
3. Run `wrm -migrate-to-postgres` with the environment of the service and two more variables:
   - `DB_URL=postgres://wrm@db.example.com:5432/wrm`
   - `DB_PASSWORD_FILE=` a file with the password.
4. WRM copies everything in one step, compares every table and the audit log, and prints what it did. If something differs, nothing is copied. The old file is not changed.
5. Put both variables into the environment file of the service, **leave `DB_PATH` as it is**, and start WRM.
6. Open **Admin panel → Security** and look at *Connection to the PostgreSQL database* and *Rights of WRM's database account*.
7. When you trust the new database, delete the old file. It holds the same secrets.

A new installation only needs `DB_URL` before its first start.

## The connection must be encrypted
WRM connects only when the certificate of the database is valid for its name. If your provider uses its own authority, download its certificate and add it: `…/wrm?sslrootcert=/etc/wrm/db-ca.pem`. `WRM_DB_INSECURE=1` turns this check off; the Security page then shows a serious finding.

## Backups
Keep the recovery of your provider **and** turn on *Protected backups*: they also survive somebody who takes over the provider account. WRM writes a copy of the PostgreSQL database into a SQLite file and encrypts it, so a restore test works without PostgreSQL. To restore into PostgreSQL, restore the file first and then move it with `wrm -migrate-to-postgres -db FILE`.

`wrm -export-db FILE` writes such a copy for you, for example to go back to SQLite. It only reads the database.

## When something is wrong
- **"WRM cannot reach its database":** nobody is signed out and open terminals go on. WRM tries again by itself. `wrm doctor` shows the reason.
- **"Another program uses this table":** an update needs a new column while a backup such as `pg_dump` reads the table. Start WRM again when it has finished.
- **"too long for an index of PostgreSQL":** the message names the rows. Shorten or delete them in the old installation and run the command again.
- **"connection pool in transaction mode":** use the direct port of the database, or a pool in session mode.
- **"names only a replica":** put the address of the primary server into `DB_URL`.
- **"another WRM server uses this database":** an older WRM process, or a WRM on another server, is still running. Stop it. If several servers should work together, each one needs `WRM_NODE`, see *Several WRM servers*.
- **"would not be encrypted with a checked certificate":** see above.
- **"already holds data of WRM":** the target of a move must be empty.
- **Before you install a version older than v14.56.0,** go back to SQLite. An older version does not know `DB_URL` and would start on the old file.

The commands, the rights of the account and the limits are in *docs/POSTGRESQL.md* in the project.
