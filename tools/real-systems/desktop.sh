#!/bin/bash
# Real servers for the tests of the remote desktop, server management (BMC), nodes and Git
# deployment: guacd, xrdp, a VNC server, OpenSSH, PostgreSQL, a Redfish and an IPMI simulator.
#
#   sudo tools/real-systems/desktop.sh start    installs (Ubuntu 24.04), starts, prints the variables
#   sudo tools/real-systems/desktop.sh stop     stops everything and removes the account
#
#   eval "$(sudo tools/real-systems/desktop.sh start)"
#   cd remote-manager && go test -run 'TestReal' -count=1 .
#   node tools/test-real-desktop.js             needs a running WRM in WRM_URL, see tools/browser.js
#
# Everything listens on 127.0.0.1. The passwords are new at every start.
set -euo pipefail

DIR=${WRM_REAL_DIR:-/tmp/wrm-real-desktop}
BASE=${WRM_REAL_PORT:-23500}
RUN_AS=wrm-real # the account on the RDP, VNC and SSH server
GUACD=$BASE RDP=$((BASE + 1)) VNC=$((BASE + 2)) SSH=$((BASE + 3)) PG=$((BASE + 4)) REDFISH=$((BASE + 5)) IPMI=$((BASE + 6))
IMAGE=guacamole/guacd:1.6.0@sha256:8974eaa9ba32f713daf311e7cc8cd7e4cdfba1edea39eed75524e78ef4b08f4f # the one WRM installs

# run NAME COMMAND… starts a server in the background, without the pipe that reads the variables.
run() {
  local name=$1
  shift
  setsid nohup "$@" >"$DIR/$name.log" 2>&1 </dev/null 3>&- &
  echo $! >"$DIR/$name.pid"
}

wait_port() {
  for _ in $(seq 100); do
    if (exec 3<>"/dev/tcp/127.0.0.1/$2") 2>/dev/null; then return; fi
    sleep 0.2
  done
  echo "$1 does not listen on port $2:" >&2
  tail -20 "$DIR/$1.log" >&2
  exit 1
}

install_packages() {
  export DEBIAN_FRONTEND=noninteractive
  apt-get update -q
  apt-get install -qy --no-install-recommends xrdp xorgxrdp openbox xterm xclip fuse3 tigervnc-standalone-server tigervnc-tools \
    openssh-server ipmitool openipmi postgresql apache2-utils python3-venv openssl
  if ! docker info; then
    apt-get install -qy --no-install-recommends guacd libguac-client-rdp0t64 libguac-client-vnc0t64
  fi
  # the packages start their services by themselves
  if [ -d /run/systemd/system ]; then
    local unit
    for unit in xrdp xrdp-sesman guacd openipmi; do # one by one: a unit that is not there stops the rest
      systemctl stop $unit || true
    done
  fi
}

start() {
  install_packages
  mkdir -p "$DIR"
  chmod 755 "$DIR"
  local pw vnc_pw
  pw=$(openssl rand -hex 8) # 16 characters: the most that IPMI 1.5 and 2.0 both take
  vnc_pw=${pw:0:8}          # VNC reads eight
  useradd -m -s /bin/bash $RUN_AS
  echo "$RUN_AS:$pw" | chpasswd
  openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=demo.example.com -keyout "$DIR/key.pem" -out "$DIR/cert.pem"

  if docker info; then
    docker run -d --rm --name wrm-real-guacd --network host --entrypoint /opt/guacamole/sbin/guacd $IMAGE -f -b 127.0.0.1 -l "$GUACD" -L info
  else
    run guacd guacd -f -b 127.0.0.1 -l "$GUACD" -L info
  fi

  # the session is one terminal, in which the test types
  printf 'openbox &\nexec xterm -maximized -fa Monospace -fs 11\n' >/home/$RUN_AS/.xsession
  chown $RUN_AS: /home/$RUN_AS/.xsession
  sed "s|^certificate=.*|certificate=$DIR/cert.pem|; s|^key_file=.*|key_file=$DIR/key.pem|" /etc/xrdp/xrdp.ini >"$DIR/xrdp.ini"
  run sesman xrdp-sesman --nodaemon
  run xrdp xrdp --nodaemon --port "$RDP" --config "$DIR/xrdp.ini"

  vncpasswd -f <<<"$vnc_pw" >"$DIR/vnc.passwd"
  chown $RUN_AS "$DIR/vnc.passwd"
  run vnc runuser -u $RUN_AS -- env HOME=/home/$RUN_AS Xvnc :77 -rfbport "$VNC" -localhost=1 -PasswordFile "$DIR/vnc.passwd" -geometry 1024x700 -depth 24
  wait_port vnc "$VNC"
  run vncdesk runuser -u $RUN_AS -- env HOME=/home/$RUN_AS DISPLAY=:77 LANG=C.UTF-8 sh "/home/$RUN_AS/.xsession"

  mkdir -p /run/sshd
  ssh-keygen -q -t ed25519 -N '' -f "$DIR/host_key"
  printf 'Port %s\nListenAddress 127.0.0.1\nHostKey %s\nPidFile none\nUsePAM yes\nPasswordAuthentication yes\nSubsystem sftp internal-sftp\nMaxStartups 100\n' \
    "$SSH" "$DIR/host_key" >"$DIR/sshd_config"
  run sshd /usr/sbin/sshd -D -e -f "$DIR/sshd_config"

  local pg_bin
  for pg_bin in /usr/lib/postgresql/*/bin; do :; done # the newest one
  mkdir -p "$DIR/pg"
  echo "$pw" >"$DIR/pg/pw"
  chown -R postgres "$DIR/pg"
  runuser -u postgres -- "$pg_bin/initdb" -D "$DIR/pg/data" -U wrm -A scram-sha-256 --pwfile="$DIR/pg/pw" -E UTF8 --locale=C
  run postgres runuser -u postgres -- "$pg_bin/postgres" -D "$DIR/pg/data" -k "$DIR/pg" -p "$PG" -c listen_addresses=127.0.0.1 -c fsync=off

  if ! command -v sushy-emulator; then # no distribution package
    python3 -m venv "$DIR/py"
    "$DIR/py/bin/pip" install -q sushy-tools
    PATH=$PATH:$DIR/py/bin
  fi
  htpasswd -nbB wrm "$pw" >"$DIR/redfish.auth"
  echo "SUSHY_EMULATOR_AUTH_FILE = '$DIR/redfish.auth'" >"$DIR/redfish.conf"
  run redfish sushy-emulator --fake --config "$DIR/redfish.conf" -i 127.0.0.1 -p "$REDFISH" --ssl-certificate "$DIR/cert.pem" --ssl-key "$DIR/key.pem"

  # a machine that is on, with one management controller and two temperature sensors
  mkdir -p "$DIR/ipmi"
  echo 1 >"$DIR/ipmi/power"
  cat >"$DIR/ipmi/chassis" <<EOF
#!/bin/sh
# ipmi_sim asks: DEVICE get|set|check NAME [VALUE]
echo "\$*" >>"$DIR/ipmi/calls"
case "\$2 \$3" in
"get power") echo "power:\$(cat "$DIR/ipmi/power")" ;;
"set power") echo "\$4" >"$DIR/ipmi/power" ;;
esac
EOF
  chmod 755 "$DIR/ipmi/chassis"
  cat >"$DIR/ipmi/lan.conf" <<EOF
name "demo"
set_working_mc 0x20
startlan 1
  addr 127.0.0.1 $IPMI
  priv_limit admin
  allowed_auths_admin none md2 md5 straight
  guid a123456789abcdefa123456789abcdef
endlan
chassis_control "$DIR/ipmi/chassis 0x20"
user 2 true "wrm" "$pw" admin 10 none md2 md5 straight
EOF
  cat >"$DIR/ipmi/bmc.emu" <<EOF
mc_setbmc 0x20
mc_add 0x20 0 no-device-sdrs 0x23 9 8 0x9f 0x1291 0xf02 persist_sdr
sel_enable 0x20 1000 0x0a
mc_enable 0x20
EOF
  run ipmi ipmi_sim -n -c "$DIR/ipmi/lan.conf" -f "$DIR/ipmi/bmc.emu" -s "$DIR/ipmi"

  wait_port guacd "$GUACD"
  wait_port xrdp "$RDP"
  wait_port sshd "$SSH"
  wait_port postgres "$PG"
  wait_port redfish "$REDFISH"
  cat >&3 <<EOF
export WRM_GUACD_ADDRESS=127.0.0.1:$GUACD
export WRM_REAL_RDP=rdp://$RUN_AS:$pw@127.0.0.1:$RDP
export WRM_REAL_VNC=vnc://$RUN_AS:$vnc_pw@127.0.0.1:$VNC
export WRM_REAL_SSH=ssh://$RUN_AS:$pw@127.0.0.1:$SSH
export WRM_REAL_NODES=postgres://wrm:$pw@127.0.0.1:$PG
export WRM_REAL_BMC=https://wrm:$pw@127.0.0.1:$REDFISH
export WRM_REAL_IPMI=ipmi://wrm:$pw@127.0.0.1:$IPMI
EOF
}

stop() {
  if command -v docker && docker info; then docker rm -f wrm-real-guacd || true; fi
  local signal f
  for signal in TERM KILL; do
    for f in "$DIR"/*.pid; do
      if [ -e "$f" ]; then kill -$signal -- "-$(cat "$f")" || true; fi
    done
    sleep 1
  done
  if id $RUN_AS; then
    pkill -KILL -u $RUN_AS || true
    userdel -rf $RUN_AS || true
  fi
  rm -rf "$DIR"
}

if [ "$(id -u)" != 0 ]; then
  echo "run it as root (sudo)" >&2
  exit 1
fi
exec 3>&1 1>&2 # only the variables go to stdout
case ${1:-} in
start)
  stop 2>/dev/null
  start
  ;;
stop) stop ;;
*)
  echo "usage: $0 start|stop" >&2
  exit 2
  ;;
esac
