#!/usr/bin/env bash
# Starts the real servers for remote-manager/real_storage_test.go: MinIO (http and https), Vault,
# moto_server (AWS KMS) and syslog-ng. Everything listens on 127.0.0.1 and lives in one directory;
# keys and passwords are made at run time.
#
#   eval "$(tools/real-systems/storage.sh start)"   start and set the variables of the tests
#   cd remote-manager && go test -run TestReal -v .
#   tools/real-systems/storage.sh stop              stop and delete the directory
#
# The programs come from MINIO, MC, VAULT, MOTO_SERVER and SYSLOG_NG, or from the PATH. A missing
# one is only named: its variables are not set, and the tests that need it are skipped.
# REAL_DIR (default /tmp/wrm-real-storage) and REAL_PORT (default 22000, seven ports are used).
set -euo pipefail

DIR=${REAL_DIR:-/tmp/wrm-real-storage}
PORT=${REAL_PORT:-22000}
MINIO=${MINIO:-minio} MC=${MC:-mc} VAULT=${VAULT:-vault} MOTO_SERVER=${MOTO_SERVER:-moto_server} SYSLOG_NG=${SYSLOG_NG:-syslog-ng}

say() { echo "storage.sh: $*" >&2; }
have() { command -v "$1" >/dev/null || { say "$1 not found, skipped"; return 1; }; }
random() { openssl rand -hex 16; }
print_env() { echo "export $1='$2'" | tee -a "$DIR/env"; }

# run NAME COMMAND...: in the background, with the output in NAME.log and the process in NAME.pid
run() {
  local name=$1
  shift
  "$@" >>"$DIR/$name.log" 2>&1 </dev/null &
  echo $! >"$DIR/$name.pid"
}

wait_for() { # NAME PORT
  for _ in $(seq 150); do
    sleep 0.2
    kill -0 "$(cat "$DIR/$1.pid")" 2>/dev/null || break
    (exec 3<>"/dev/tcp/127.0.0.1/$2") 2>/dev/null && return
  done
  say "$1 does not answer on port $2: $(tail -n 3 "$DIR/$1.log")"
  exit 1
}

make_certificates() {
  cd "$DIR"
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj "/CN=WRM test CA" -keyout ca.key -out ca.pem 2>/dev/null
  local name
  for name in server client; do
    openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=$name.example.com" -keyout $name.key -out $name.csr 2>/dev/null
    openssl x509 -req -in $name.csr -CA ca.pem -CAkey ca.key -CAcreateserial -days 30 -out $name.pem \
      -extfile <(echo "subjectAltName=IP:127.0.0.1,DNS:localhost") 2>/dev/null
  done
}

# minio_ready ALIAS URL USER SECRET: MinIO listens before it knows its users ("Server not
# initialized yet"), so the port alone does not say that it is ready.
minio_ready() {
  local out=""
  for _ in $(seq 150); do
    out=$("$MC" --config-dir "$DIR/mc" --insecure alias set "$1" "$2" "$3" "$4" 2>&1) && return
    sleep 0.2
  done
  say "MinIO at $2 is not ready: $out"
  exit 1
}

start_minio() {
  have "$MINIO" && have "$MC" || return 0
  local user secret
  user=wrm-$(openssl rand -hex 4) secret=$(random)
  mkdir -p certs data-http data-https
  cp server.pem certs/public.crt
  cp server.key certs/private.key
  export MINIO_ROOT_USER=$user MINIO_ROOT_PASSWORD=$secret MINIO_BROWSER=off MINIO_UPDATE=off
  MINIO_KMS_SECRET_KEY="wrm:$(openssl rand -base64 32)" # for server-side encryption
  export MINIO_KMS_SECRET_KEY MINIO_DOMAIN=localhost    # for http://bucket.localhost
  run minio-http "$MINIO" server --quiet --address "127.0.0.1:$PORT" --certs-dir "$DIR/no-certs" "$DIR/data-http"
  run minio-https "$MINIO" server --quiet --address "127.0.0.1:$((PORT + 1))" --certs-dir "$DIR/certs" "$DIR/data-https"
  wait_for minio-http "$PORT"
  wait_for minio-https $((PORT + 1))

  # The key of docs/DISASTER-RECOVERY.md (without OnlyNewObjects, whose condition s3:if-none-match
  # MinIO does not know), one that may also add delete markers, and one that may not list.
  cat >writer.json <<'JSON'
{"Version": "2012-10-17", "Statement": [
  {"Effect": "Allow", "Action": ["s3:PutObject", "s3:PutObjectRetention"], "Resource": "arn:aws:s3:::wrm-real-*/wrm-backups/*"},
  {"Effect": "Allow", "Action": "s3:GetBucketObjectLockConfiguration", "Resource": "arn:aws:s3:::wrm-real-*"}]}
JSON
  cat >marker.json <<'JSON'
{"Version": "2012-10-17", "Statement": [
  {"Effect": "Allow", "Action": ["s3:PutObject", "s3:PutObjectRetention", "s3:DeleteObject"], "Resource": "arn:aws:s3:::wrm-real-*/*"},
  {"Effect": "Deny", "Action": "s3:DeleteObjectVersion", "Resource": "arn:aws:s3:::wrm-real-*/*"},
  {"Effect": "Allow", "Action": "s3:GetBucketObjectLockConfiguration", "Resource": "arn:aws:s3:::wrm-real-*"}]}
JSON
  cat >nolist.json <<'JSON'
{"Version": "2012-10-17", "Statement": [
  {"Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"], "Resource": "arn:aws:s3:::wrm-real-*/*"}]}
JSON
  local who
  minio_ready real "http://127.0.0.1:$PORT" "$user" "$secret"
  minio_ready real-tls "https://127.0.0.1:$((PORT + 1))" "$user" "$secret"
  for who in writer marker nolist; do
    "$MC" --config-dir "$DIR/mc" admin user add real "$who" "$secret" >/dev/null
    "$MC" --config-dir "$DIR/mc" admin policy create real "$who" "$who.json" >/dev/null
    "$MC" --config-dir "$DIR/mc" admin policy attach real "$who" --user "$who" >/dev/null
  done
  print_env WRM_REAL_S3 "http://127.0.0.1:$PORT"
  print_env WRM_REAL_S3_TLS "https://127.0.0.1:$((PORT + 1))"
  print_env WRM_REAL_S3_USER "$user"
  print_env WRM_REAL_S3_SECRET "$secret" # also the one of writer, marker and nolist
}

start_vault() {
  have "$VAULT" || return 0
  mkdir -p vault-data
  cat >vault.hcl <<EOT
storage "file" { path = "$DIR/vault-data" }
listener "tcp" {
  address       = "127.0.0.1:$((PORT + 2))"
  tls_cert_file = "$DIR/server.pem"
  tls_key_file  = "$DIR/server.key"
}
disable_mlock = true
api_addr      = "https://127.0.0.1:$((PORT + 2))"
EOT
  run vault "$VAULT" server -config="$DIR/vault.hcl"
  wait_for vault $((PORT + 2)) # and PORT + 3 for its cluster
  export VAULT_ADDR="https://127.0.0.1:$((PORT + 2))" VAULT_CACERT="$DIR/ca.pem"
  "$VAULT" operator init -key-shares=1 -key-threshold=1 >vault.init
  local unseal
  unseal=$(sed -n 's/^Unseal Key 1: //p' vault.init)
  "$VAULT" operator unseal "$unseal" >/dev/null
  print_env WRM_REAL_VAULT "$VAULT_ADDR"
  print_env WRM_REAL_VAULT_TOKEN "$(sed -n 's/^Initial Root Token: //p' vault.init)"
  print_env WRM_REAL_VAULT_UNSEAL "$unseal"
}

start_kms() {
  have "$MOTO_SERVER" || return 0
  run kms "$MOTO_SERVER" -H 127.0.0.1 -p $((PORT + 6)) -s -c "$DIR/server.pem" -k "$DIR/server.key"
  wait_for kms $((PORT + 6))
  print_env WRM_REAL_KMS "https://127.0.0.1:$((PORT + 6))"
}

# syslog-ng writes what it understood as one JSON line for each message.
start_syslog() {
  have "$SYSLOG_NG" || return 0
  cat >syslog.conf <<EOT
@version: 4.2
options { keep-hostname(yes); use-dns(no); stats(freq(0)); };
template t_json { template("\$(format-json --scope rfc5424 --key .SDATA.* --key .RAWLEN raw=\$(length \"\$MSG\"))\n"); };
destination d_file { file("$DIR/syslog.jsonl" template(t_json) flush-lines(1)); };
source s_tls { syslog(ip(127.0.0.1) port($((PORT + 4))) transport("tls")
  tls(key-file("$DIR/server.key") cert-file("$DIR/server.pem") peer-verify(optional-untrusted))); };
# asks for a client certificate and takes only short messages
source s_mutual { syslog(ip(127.0.0.1) port($((PORT + 5))) transport("tls") log-msg-size(1500)
  tls(key-file("$DIR/server.key") cert-file("$DIR/server.pem") ca-file("$DIR/ca.pem") peer-verify(required-trusted))); };
log { source(s_tls); source(s_mutual); destination(d_file); };
EOT
  cat >syslog-start <<EOT
#!/bin/sh
exec "$(command -v "$SYSLOG_NG")" -F --no-caps -f "$DIR/syslog.conf" -R "$DIR/syslog.persist" -p "$DIR/syslog.ngpid" -c "$DIR/syslog.ctl"
EOT
  chmod +x syslog-start
  touch syslog.jsonl
  run syslog ./syslog-start
  wait_for syslog $((PORT + 4))
  print_env WRM_REAL_SYSLOG "127.0.0.1:$((PORT + 4))"
  print_env WRM_REAL_SYSLOG_MUTUAL "127.0.0.1:$((PORT + 5))"
}

start() {
  [ ! -e "$DIR/env" ] || { say "$DIR is in use; run stop first"; exit 1; }
  mkdir -p "$DIR"
  chmod 700 "$DIR"
  umask 077
  unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN AWS_CA_BUNDLE
  : >"$DIR/env"
  make_certificates
  print_env WRM_REAL_DIR "$DIR"
  start_minio
  start_vault
  start_kms
  start_syslog
}

stop() {
  local f
  for f in "$DIR"/*.pid; do
    [ -e "$f" ] && kill "$(cat "$f")" 2>/dev/null
  done
  rm -rf "$DIR"
}

case ${1:-} in
  start) start ;;
  env) cat "$DIR/env" ;;
  stop) stop || true ;;
  *) say "use start, env or stop"; exit 2 ;;
esac
