---
id: key-store
title: Key store and encryption key
section: Administration
order: 156
summary: Keep the key for stored passwords in HashiCorp Vault, Azure Key Vault or AWS KMS instead of on the server, and replace that key with one command.
keywords: encryption key, lost key, missing key, new-encryption-key, key store, kms, vault, transit, hashicorp, azure key vault, aws kms, envelope encryption, wrapped key, keystore-wrap, rotate, rotation, rotate-encryption-key, ENCRYPTION_KEY, WRM_KEYSTORE, managed identity, approle, secrets at rest
ui: #modal-admin
open: admin:security
admin: true
---
WRM encrypts stored passwords, private keys and tokens with one **data key**. Normally that key is a file on the server (`remote_manager.db.key` or `keys/wrm.key`) or the variable `ENCRYPTION_KEY`. Whoever copies the database **and** the key from the disk or from a backup can read every secret.

With a **key store** only a *wrapped* (encrypted) copy of the data key is on the server. WRM sends it to the key store when it starts and gets the data key back, in memory only. The key store decides who may do that, logs every use, and can refuse from one moment to the next.

**Admin panel → Security** shows where the key is now (**Key for stored secrets**). A plain key on the server is a warning at the Enterprise level.

## What it protects, and what it does not
- **Yes:** a stolen disk, virtual machine image, backup or copy of the data folder. Without access to the key store it is useless.
- **Yes:** you can lock everybody out of the secrets by withdrawing WRM's access and stopping WRM.
- **No:** a WRM that runs has the data key in its memory. Somebody who controls the running server, or its account in the key store, can still read the secrets. A key store does not replace updates, 2FA and an address allowlist.
- **No:** when the key store cannot be reached, WRM **does not start** (it tries for about half a minute). A WRM that already runs is not affected.

**Never delete the key in the key store** (or let it expire) while WRM uses it. Without it, and without an offline copy of the plain data key, the stored secrets are lost. Turn on deletion protection.

## Move an installation to a key store
1. Create the key and the access in the key store (next sections).
2. Add the `WRM_KEYSTORE…` variables to the environment of WRM. A system service has them in `wrm.env` in its data folder (`-install-service` copies them there from the environment it runs in); with Docker Compose they are under `environment:`. They are not on the Settings page, because WRM needs them before it can read its settings.
3. Wrap the key with `wrm -keystore-wrap` (below). WRM may keep running. The command wraps the present key, unwraps it again as a check, and writes `encryption.key.wrapped` into the data folder. When something fails, nothing changes.
4. Restart WRM. The log says `Encryption key for stored secrets: key store …`.
5. Copy the plain key to a safe place **outside this server** (it is your way back, and old backups need it). Then delete it from the server. WRM never deletes a key; the command, `wrm doctor` and the Security page show what is left. With `ENCRYPTION_KEY` remove the variable.
```
wrm -env-file /var/lib/wrm/wrm.env -keystore-wrap      # service (run as root / administrator)
docker compose run --rm wrm -keystore-wrap             # Docker Compose
```

`wrm` stands for the program you installed. Under Linux you can give it that name once: `sudo ln -sfn /path/to/wrm-pro-… /usr/local/bin/wrm`.

A **new** installation can run step 3 before the first start: the key is then created in memory and never exists on the disk. There is no plain copy in that case; see *Get the plain key back*.

Secrets are read from a **file** (`…_FILE`) or from the variable without `_FILE`; the file wins. Prefer files that only the WRM account can read. WRM does not write these values to its log. The address must be `https://`, and the certificate is always checked; for a private CA set `WRM_KEYSTORE_CA_FILE` to its PEM file. `HTTPS_PROXY` is used when it is set.

## HashiCorp Vault (transit)
Uses the *transit* engine: the key never leaves Vault.
```
vault secrets enable transit
vault write -f transit/keys/wrm

vault policy write wrm-data-key - <<'POLICY'
path "transit/encrypt/wrm" { capabilities = ["update"] }
path "transit/decrypt/wrm" { capabilities = ["update"] }
POLICY

vault auth enable approle
vault write auth/approle/role/wrm token_policies=wrm-data-key token_ttl=5m token_max_ttl=10m \
    secret_id_bound_cidrs=192.0.2.10/32 token_bound_cidrs=192.0.2.10/32
vault read -field=role_id auth/approle/role/wrm/role-id
vault write -f -field=secret_id auth/approle/role/wrm/secret-id > /etc/wrm/vault-secret-id
```
`192.0.2.10` is the address of the WRM server. Give only `update`: with `create`, a typing mistake in the key name creates a new key.
```
WRM_KEYSTORE=vault-transit
WRM_KEYSTORE_URL=https://vault.example.com:8200
WRM_KEYSTORE_KEY=wrm
WRM_KEYSTORE_ROLE_ID=<role_id>
WRM_KEYSTORE_SECRET_ID_FILE=/etc/wrm/vault-secret-id
```
- Instead of AppRole, a token: `WRM_KEYSTORE_TOKEN_FILE` (for example the file that Vault Agent keeps fresh) or `WRM_KEYSTORE_TOKEN`.
- `WRM_KEYSTORE_MOUNT` when the engine is not at `transit`; `WRM_KEYSTORE_NAMESPACE` for a Vault namespace.
- Give WRM the address of Vault itself: WRM does not follow redirects.

## Azure Key Vault
Use an RSA key. `<principal>` is the object ID of the managed identity of the machine, or of an app registration.
```
az keyvault create --name <vault> --resource-group <group> --enable-rbac-authorization true --enable-purge-protection true
az keyvault key create --vault-name <vault> --name wrm --kty RSA --size 3072 --ops wrapKey unwrapKey
az role assignment create --assignee <principal> --role "Key Vault Crypto Service Encryption User" \
    --scope $(az keyvault show --name <vault> --query id -o tsv)
```
The role may read the public part of keys, wrap and unwrap, nothing else. Give WRM a vault of its own, or put `/keys/wrm` at the end of the scope. In a vault with *access policies* allow the key permissions **Get**, **Wrap Key** and **Unwrap Key**.
```
WRM_KEYSTORE=azure-keyvault
WRM_KEYSTORE_URL=https://<vault>.vault.azure.net
WRM_KEYSTORE_KEY=wrm
```
- **Managed identity** (Azure VM, App Service, Container Apps): nothing more is needed. `WRM_KEYSTORE_CLIENT_ID` chooses a user-assigned identity.
- **App registration** (WRM outside Azure): `WRM_KEYSTORE_TENANT_ID`, `WRM_KEYSTORE_CLIENT_ID` and `WRM_KEYSTORE_CLIENT_SECRET_FILE` (or `WRM_KEYSTORE_CLIENT_SECRET`). Note when the client secret expires: WRM does not start with an expired one.
- `WRM_KEYSTORE_KEY=wrm/<version>` pins a version. Without it WRM wraps with the newest one and remembers which it was. Keep old versions enabled until you have run `-keystore-wrap` again.
- National clouds: set `WRM_KEYSTORE_AUTHORITY` (for example `https://login.microsoftonline.us`).

## AWS KMS
Use a symmetric key (the default).
```
aws kms create-key --description "WRM data key"
aws kms create-alias --alias-name alias/wrm --target-key-id <key-id>
aws kms enable-key-rotation --key-id <key-id>
```
Policy for the role or user of WRM. `Resource` must be the ARN of the key, not of the alias:
```
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Action": ["kms:Encrypt", "kms:Decrypt"],
    "Resource": "arn:aws:kms:eu-central-1:111122223333:key/<key-id>",
    "Condition": {"StringEquals": {"kms:EncryptionContext:wrm": "data-key"}}
  }]
}
```
```
WRM_KEYSTORE=aws-kms
WRM_KEYSTORE_KEY=arn:aws:kms:eu-central-1:111122223333:key/<key-id>
```
- `WRM_KEYSTORE_KEY` can also be a key ID or `alias/wrm`; then set `WRM_KEYSTORE_REGION`.
- Credentials, first one found: `AWS_ACCESS_KEY_ID` + `AWS_SECRET_ACCESS_KEY` (+ `AWS_SESSION_TOKEN`); a file in `AWS_SHARED_CREDENTIALS_FILE` (profile `AWS_PROFILE`); the role of the ECS task or EKS Pod Identity; the role of the EC2 instance (IMDSv2). Prefer a role: then no secret is stored at all.
- WRM in a container on EC2 reaches the instance role only when the *hop limit* of the metadata service is 2.
- `WRM_KEYSTORE_URL` for a private (VPC) endpoint. EKS *IRSA* (web identity) is not supported; use Pod Identity.

## Replace the data key (rotation)
Rotation makes a **new** data key and encrypts every stored secret with it. Do it after a leak of the key or of an unprotected backup, when an administrator with access to the key leaves, or on a schedule. It works with and without a key store. **WRM must be stopped**; the command refuses while WRM uses the database, and for one minute after a crash.
```
systemctl stop wrm
wrm -env-file /var/lib/wrm/wrm.env -rotate-encryption-key
systemctl start wrm

docker compose stop wrm
docker compose run --rm wrm -rotate-encryption-key
docker compose up -d
```
- The new key replaces the key file (or the wrapped file). The previous one stays next to it as `….old-<id>`; only backups from before the rotation need it. Move it off the server.
- With `ENCRYPTION_KEY` the new key goes into a file in the data folder, because WRM cannot change its own environment. Remove the variable afterwards.
- **Interrupted** (power loss, killed process)? Start WRM or run the command again. The new key is on the disk before the database changes, and the database changes completely or not at all; WRM finds out which of the two keys is right.
- The audit log stays verifiable: entries from before the rotation are checked with the key of their time, and that key is accepted for those entries only.
- Values that the old key does not open either are listed and left unchanged.
- **Several WRM servers:** stop all of them, run the command on one, and copy the new key file (or wrapped file) to the others before you start them.
- Make a new backup afterwards. A backup from before the rotation needs its old key.

A leaked data key also means leaked passwords for everybody who has a copy of the database. **Rotation does not call them back:** change the passwords and keys on the servers too.

**A new version of the key in the key store** (for example the yearly rotation in KMS) does not change the data key. Run `wrm -keystore-wrap` once more to wrap it with the newest version.

## Get the plain key back
To leave the key store, or before you close its account, unwrap the key yourself and save the 64 characters in the file that `ENCRYPTION_KEY_FILE` names. The value is `ciphertext` in `encryption.key.wrapped`.
```
vault write -field=plaintext transit/decrypt/wrm ciphertext=vault:v1:… | base64 -d | xxd -p -c 64

base64 -d <<< '<ciphertext>' > wrapped.bin
aws kms decrypt --ciphertext-blob fileb://wrapped.bin --encryption-context wrm=data-key --query Plaintext --output text | base64 -d | xxd -p -c 64
```
With Azure use the REST operation *unwrapkey* with `RSA-OAEP-256`. Then remove the `WRM_KEYSTORE…` variables and restart WRM.

## If the server is compromised
1. Withdraw WRM's access in the key store (disable the role, the AppRole or the identity) and stop WRM. A running WRM keeps the key until it ends.
2. Read the log of the key store: every use of the key outside a start of WRM needs an explanation.
3. Build a clean server, give it new access, rotate the data key, and change the passwords that WRM stored. All the steps are in the article *After an incident*.

## When WRM does not start
The log and `wrm doctor` give the reason, never the secrets.
- **no wrapped key**: `-keystore-wrap` was not run with this data folder, or `WRM_KEYSTORE_WRAPPED_FILE` points elsewhere.
- **WRM_KEYSTORE is not set**: a wrapped key exists, but the variables are missing in this environment. WRM does not create a new key then, because it could not read the stored secrets.
- **permission denied**, **HTTP 403**: the policy or the credentials. **certificate**: `WRM_KEYSTORE_CA_FILE`.
- **is not the key this database is encrypted with**: the database and the key are from different times, usually after restoring a backup. Use the key that belongs to that backup.
- **the key … was not found**: the key file is missing or empty. The message names the file. Put your copy there; it must belong to the account WRM runs as. WRM never makes a new key for a database that already holds encrypted values, and it never overwrites a key file.
- **permission denied** for a key file: it was copied as root. Give it to the account of the service.

**The key is lost for good?** With WRM stopped, run `wrm -env-file /var/lib/wrm/wrm.env -new-encryption-key`. WRM goes on with a new key (or with the one `ENCRYPTION_KEY` or `ENCRYPTION_KEY_FILE` names) and lists what is lost: every stored password, private key, token and 2FA secret. Enter them again; `wrm -reset-password USER -reset-2fa` lets an administrator in. The check of the audit log fails from that point on, because its older entries were signed with the lost key.

Do not start a WRM version older than this feature with a key store configured: it does not know the variables and would create a new key.
