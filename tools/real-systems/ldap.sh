#!/bin/bash
# Real directory servers for remote-manager/real_ldap_test.go: OpenLDAP and a Samba Active
# Directory domain controller. Everything is invented and lives in one directory; the
# certificates and the password are made at every start. Ubuntu 24.04, as root:
#
#   apt-get install -y slapd ldap-utils samba samba-ad-dc samba-ad-provision openssl
#   eval "$(tools/real-systems/ldap.sh start [DIR])"     starts them and sets the variables
#   (cd remote-manager && go test -count=1 -run TestRealDirectory .)
#   tools/real-systems/ldap.sh stop [DIR]                stops them and removes DIR
#
# WRM_REAL_ONLY=ldap or WRM_REAL_ONLY=ad starts one of them. OpenLDAP uses the ports 21389,
# 21636 and 21637 (an expired certificate); Samba cannot leave 389, 636, 3268 and 3269.
set -euo pipefail
umask 077

action=${1:-}
dir=${2:-/tmp/wrm-real-ldap}
only=${WRM_REAL_ONLY:-}
base=dc=example,dc=com
log() { echo "ldap.sh: $*" >&2; }
# Samba's Python modules belong to the Python of the distribution, whatever python3 points to.
samba_tool() { /usr/bin/python3.12 /usr/bin/samba-tool "$@"; }

# stop ends what start left in $dir, and removes it; another directory stays as it is.
stop() {
  local f pid
  [ -e "$dir" ] || return 0
  [ -f "$dir/started-by-ldap.sh" ] || { log "$dir is not one of mine"; exit 1; }
  for f in "$dir"/*.pid; do
    [ -f "$f" ] || continue
    pid=$(cat "$f")
    grep -qaE 'slapd|samba' "/proc/$pid/cmdline" 2>/dev/null || continue
    kill -CONT "$pid" 2>/dev/null || true
    kill "$pid" 2>/dev/null || true
    for _ in $(seq 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
  done
  rm -rf "$dir"
}

# cert NAME DAYS HOST...: a server certificate signed by ca.pem.
cert() {
  local name=$1 days=$2 san
  shift 2
  san=$(printf ',DNS:%s' "$@")
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$1" -keyout "$name.key" -out "$name.csr" 2>/dev/null
  openssl x509 -req -in "$name.csr" -CA ca.pem -CAkey ca.key -CAcreateserial -days "$days" -out "$name.pem" \
    -extfile <(echo "subjectAltName=IP:127.0.0.1,DNS:localhost$san") 2>/dev/null
}

# wait_for URL PIDFILE LOG...: until the server answers over TLS.
wait_for() {
  local url=$1 pid
  pid=$(cat "$2")
  shift 2
  for _ in $(seq 60); do
    LDAPTLS_CACERT=ca.pem ldapsearch -x -H "$url" -s base -b "" >/dev/null 2>&1 && return 0
    kill -0 "$pid" 2>/dev/null || { log "the server of $url ended"; break; }
    sleep 1
  done
  log "$url does not answer:"
  tail -n 20 "$@" >&2 || true
  return 1
}

start_openldap() {
  local hash name
  hash=$(slappasswd -T secret)
  cert openldap 30 ldap.example.com
  cert expired -1 ldap.example.com
  # The packaged AppArmor profile keeps /usr/sbin/slapd out of $dir; it does not apply to a copy.
  cp /usr/sbin/slapd slapd
  for name in openldap expired; do
    mkdir -p "$name.db" "$name.plain"
    cat > "$name.conf" <<CONF
include /etc/ldap/schema/core.schema
include /etc/ldap/schema/cosine.schema
include /etc/ldap/schema/nis.schema
include /etc/ldap/schema/inetorgperson.schema
modulepath /usr/lib/ldap
moduleload back_mdb
moduleload memberof
moduleload refint
moduleload ppolicy
TLSCACertificateFile $dir/ca.pem
TLSCertificateFile $dir/$name.pem
TLSCertificateKeyFile $dir/$name.key
security simple_bind=128
access to attrs=userPassword by anonymous auth by * none
access to * by * read

# With memberOf and password policies.
database mdb
suffix "$base"
rootdn "cn=admin,$base"
rootpw $hash
directory $dir/$name.db
index objectClass,uid,mail,member,uniqueMember,memberUid,entryUUID eq
overlay memberof
memberof-refint true
overlay refint
refint_attributes member uniqueMember
overlay ppolicy
ppolicy_default "cn=policy,$base"

# Without memberOf, with a small size limit.
database mdb
suffix "dc=plain,dc=example,dc=org"
rootdn "cn=admin,$base"
directory $dir/$name.plain
sizelimit 50
CONF
  done
  { printf 'dn: %s\nobjectClass: domain\ndc: example\n\n' "$base"
    printf 'dn: cn=svc-wrm,%s\nobjectClass: person\nsn: svc\ncn: svc-wrm\nuserPassword: %s\n\n' "$base" "$hash"
    printf 'dn: cn=policy,%s\nobjectClass: device\nobjectClass: pwdPolicy\ncn: policy\npwdAttribute: userPassword\n' "$base"
    printf 'pwdMustChange: TRUE\npwdLockout: TRUE\npwdMaxFailure: 3\npwdLockoutDuration: 3\n'
  } | ./slapd -T add -q -f openldap.conf -b "$base"
  printf 'dn: dc=plain,dc=example,dc=org\nobjectClass: domain\ndc: plain\n' | ./slapd -T add -q -f openldap.conf -b dc=plain,dc=example,dc=org
  ./slapd -d 0 -f openldap.conf -h "ldap://127.0.0.1:21389 ldaps://127.0.0.1:21636" >openldap.log 2>&1 &
  echo $! >openldap.pid
  ./slapd -d 0 -f expired.conf -h "ldaps://127.0.0.1:21637" >expired.log 2>&1 &
  echo $! >expired.pid
  wait_for ldaps://127.0.0.1:21636 openldap.pid openldap.log
  echo "export WRM_REAL_LDAP=ldaps://ldap.example.com:21636"
}

start_samba() {
  [ -d /usr/share/samba/setup ] || { log "the package samba-ad-provision is missing"; return 1; }
  cert dc1 30 dc1.ad.example.com ad.example.com
  samba_tool domain provision --use-rfc2307 --targetdir="$dir/ad" --realm=AD.EXAMPLE.COM --domain=EXAMPLE --host-name=dc1 \
    --host-ip=127.0.0.1 --adminpass="$(cat secret)" --dns-backend=NONE --option="posix:eadb=$dir/eadb.tdb" >provision.log 2>&1 ||
    { log "samba-tool domain provision failed:"; tail -20 provision.log >&2; return 1; }
  # The later of two equal settings counts, so the provisioned ones go first.
  sed -i -e '/^\tserver services =/d; /^\tlog file =/d' -e "/^\[global\]/a \\
	interfaces = lo\\
	bind interfaces only = yes\\
	server services = ldap, cldap\\
	pid directory = $dir/ad\\
	log file = $dir/samba.log\\
	tls keyfile = $dir/dc1.key\\
	tls certfile = $dir/dc1.pem\\
	tls cafile = $dir/ca.pem" ad/etc/smb.conf
  samba_tool user create svc-wrm "$(cat secret)" -s ad/etc/smb.conf >/dev/null
  samba -F --no-process-group -s "$dir/ad/etc/smb.conf" >samba.out 2>&1 &
  echo $! >samba.pid
  wait_for ldaps://127.0.0.1:636 samba.pid samba.out samba.log
  echo "export WRM_REAL_AD=ldaps://dc1.ad.example.com:636"
}

case $action in
start)
  [ "$(id -u)" = 0 ] || { log "run it as root"; exit 1; }
  stop
  mkdir -p "$dir"
  dir=$(cd "$dir" && pwd)
  cd "$dir"
  touch started-by-ldap.sh
  trap 'log "failed; the logs are in $dir"' ERR
  # One password for the administrators and the service accounts; Aa1! satisfies the AD policy.
  printf 'Aa1!%s' "$(openssl rand -hex 16)" >secret
  openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj "/CN=Demo Test CA" -keyout ca.key -out ca.pem 2>/dev/null
  [ "$only" = ad ] || start_openldap
  [ "$only" = ldap ] || start_samba
  echo "export WRM_REAL_LDAP_DIR=$dir"
  ;;
stop) stop ;;
*) echo "usage: $0 start|stop [DIR]" >&2; exit 2 ;;
esac
