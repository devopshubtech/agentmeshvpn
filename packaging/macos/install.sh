#!/usr/bin/env bash
# shellcheck disable=SC2016  # service command strings are expanded later, by sh under launchd
# AgentMesh server, native macOS install (no Docker) - any Mac (MacBook, Mac mini, ...).
#
#   ./install.sh                                   install or update (asks for the database URL, the
#                                                  admin login and your public address; this Mac
#                                                  becomes the exit node)
#   ./install.sh --prefix /full/path               install folder (no default; asked if left out).
#                                                  Use the same folder again to upgrade that install.
#   ./install.sh --public-url https://vpn.example.com
#                                                  your own domain. You manage it: point it (DNS, port
#                                                  forward or your own reverse proxy) at this Mac's
#                                                  port 13443. Without it the server is LAN only.
#   ./install.sh --no-exit-node                    do not make this Mac the exit node
#   ./install.sh --exit-nodes N                    number of exit nodes on this Mac (minimum 4: <name>-exit-1..N);
#                                                  asked on the first install, then remembered
#   ./install.sh --reset-exit-nodes                register the exit nodes again (new identities)
#   ./install.sh --rendezvous-token <github-token> publish the public URL to the app's rendezvous gist
#                [--rendezvous-gist <id>]           (for 6-digit codes; token needs only the "gist" scope)
#   ./install.sh --database-url 'postgresql://...' external Postgres (Neon: direct/unpooled URL)
#   ./install.sh --set-admin                       set a new dashboard admin email / password
#   ./install.sh --uninstall [--purge]             stop and remove (--purge also deletes settings)
#
# First install asks for the dashboard admin email and password; a re-run offers
# to change them. A private
# agentmesh-db.env next to this script can hold AM_DATABASE_URL, AM_PUBLIC_URL
# and AM_RENDEZVOUS_GITHUB_TOKEN instead of passing them as options.
# Services run as launchd daemons under your user account and start at boot.
set -euo pipefail

PREFIX=${AM_PREFIX:-} # no default: you choose the install folder (--prefix, AM_PREFIX or the prompt)
LAUNCHD_DIR=${AM_LAUNCHD_DIR:-/Library/LaunchDaemons}
SERVICES="nats control-api agent-gateway worker web"
# Services of older versions (Cloudflare tunnel and its address watcher): removed on install.
OLD_SERVICES="tunnel publicurl"
# Rendezvous gist built into the Android app (mobile/android-control/gradle.properties).
DEFAULT_RENDEZVOUS_GIST=9b876c950f541c735c8a817c96362ca9

die() { echo "error: $*" >&2; exit 1; }
say() { printf '\n>> %s\n' "$*"; }

PUBLIC_URL="" AGENT_TOKEN="" DATABASE_URL="" UNINSTALL="" PURGE="" RDV_TOKEN="" RDV_GIST="" SET_ADMIN="" NO_EXIT="" RESET_EXIT="" EXIT_NODES=${AM_EXIT_NODES:-}
ARGS=("$@")
while [ $# -gt 0 ]; do
  case "$1" in
    --prefix)       PREFIX=${2:?--prefix needs a folder}; shift 2 ;;
    --public-url)   PUBLIC_URL=${2:?--public-url needs a value}; shift 2 ;;
    --tunnel-token|--quick-tunnel|--no-tunnel|--telegram-token|--telegram-chat|--dashboard-url)
      die "$1 was removed (no Cloudflare tunnel any more): point your own domain at this Mac's port 13443 and pass --public-url https://your.domain" ;;
    --no-exit-node) NO_EXIT=1; shift ;;
    --exit-nodes)   EXIT_NODES=${2:?--exit-nodes needs a number}; shift 2 ;;
    --reset-exit-nodes) RESET_EXIT=1; shift ;;
    --agent-token)  AGENT_TOKEN=${2:?--agent-token needs a value}; shift 2 ;;
    --database-url) DATABASE_URL=${2:?--database-url needs a value}; shift 2 ;;
    --rendezvous-token) RDV_TOKEN=${2:?--rendezvous-token needs a value}; shift 2 ;;
    --rendezvous-gist)  RDV_GIST=${2:?--rendezvous-gist needs a value}; shift 2 ;;
    --uninstall)    UNINSTALL=1; shift ;;
    --purge)        PURGE=1; shift ;;
    --set-admin)    SET_ADMIN=1; shift ;;
    -h|--help)      sed -n '3,31p' "$0"; exit 0 ;;
    *) die "unknown option: $1 (see --help)" ;;
  esac
done
if [ -z "$PREFIX" ]; then
  [ -t 0 ] || die "choose the install folder: --prefix /full/path (use the same folder again to upgrade that install)"
  read -r -p "Install folder (full path; use the same one again to upgrade): " PREFIX
  ARGS+=(--prefix "$PREFIX") # kept when the script re-runs itself under sudo
fi
case "$PREFIX" in /*) ;; *) die "the install folder must be a full path starting with /" ;; esac
check_url() { case "$1" in ""|https://*) ;; *) die "the public URL must start with https://" ;; esac; }
check_url "$PUBLIC_URL"

# Needs root for /usr/local and /Library/LaunchDaemons; services run as the invoking user.
if [ "$(id -u)" -ne 0 ]; then
  echo "Administrator rights are needed; macOS will ask for your password."
  exec sudo "$0" "${ARGS[@]+"${ARGS[@]}"}"
fi
RUN_USER=${SUDO_USER:-}
[ -n "$RUN_USER" ] && [ "$RUN_USER" != root ] || die "run as your normal user (it asks for sudo itself), not as root"
RUN_GROUP=$(id -gn "$RUN_USER")
ROOT_GROUP=$(id -gn root) # wheel on macOS

HERE=$(cd "$(dirname "$0")" && pwd)
ETC="$PREFIX/etc" ENVF="$PREFIX/etc/agentmesh.env" LOG="$PREFIX/log"

label() { echo "com.agentmesh.$1"; }
plist() { echo "$LAUNCHD_DIR/$(label "$1").plist"; }
svc_stop() { launchctl bootout "system/$(label "$1")" 2>/dev/null || true; }
svc_start() { launchctl bootstrap system "$(plist "$1")" 2>/dev/null || launchctl kickstart -k "system/$(label "$1")"; }

# ---- Uninstall
if [ -n "$UNINSTALL" ]; then
  for s in $SERVICES $OLD_SERVICES; do svc_stop "$s"; rm -f "$(plist "$s")"; done
  for f in "$LAUNCHD_DIR"/com.agentmesh.exit*.plist; do [ -f "$f" ] || continue; b=$(basename "$f" .plist); launchctl bootout "system/$b" 2>/dev/null || true; rm -f "$f"; done
  if [ -n "$PURGE" ]; then rm -rf "${PREFIX:?}"; echo "AgentMesh server removed (settings, keys and certificates deleted)."
  else rm -rf "${PREFIX:?}/bin" "${PREFIX:?}/web"; echo "AgentMesh server removed. Settings kept in $ETC (use --purge to delete)."; fi
  echo "The database itself is not touched."
  exit 0
fi

[ "$(uname -s)" = Darwin ] || [ -n "${AM_LAUNCHD_DIR:-}" ] || die "this installer is for macOS"
[ -x "$HERE/bin/agentmesh-server" ] || die "bin/agentmesh-server not found next to install.sh; extract the whole package first"

# ---- Files
say "installing to $PREFIX"
for s in $SERVICES; do svc_stop "$s"; done
for s in $OLD_SERVICES; do svc_stop "$s"; rm -f "$(plist "$s")"; done
mkdir -p "$PREFIX" "$ETC/certs" "$LOG" "$PREFIX/var/caddy"
rm -rf "${PREFIX:?}/bin" "${PREFIX:?}/web"
cp -R "$HERE/bin" "$HERE/web" "$PREFIX/"
[ -x "$HERE/agent/agentmesh-agent" ] && cp "$HERE/agent/agentmesh-agent" "$PREFIX/bin/agentmesh-agent"
for c in control-api agent-gateway worker amctl; do ln -sf agentmesh-server "$PREFIX/bin/$c"; done
xattr -dr com.apple.quarantine "$PREFIX/bin" 2>/dev/null || true
chown -R "root:$ROOT_GROUP" "$PREFIX/bin" "$PREFIX/web"
chmod -R a+rX "$PREFIX/bin" "$PREFIX/web"
chown -R "$RUN_USER:$RUN_GROUP" "$ETC" "$LOG" "$PREFIX/var"
chmod 700 "$ETC"
as_user() { sudo -u "$RUN_USER" "$@"; }

# ---- Settings (agentmesh.env, sh syntax, single-quoted values; created once and kept)
q() { printf "'%s'" "$1"; }
set_env() { # key value
  local tmp; tmp=$(mktemp)
  grep -v "^$1=" "$ENVF" > "$tmp" 2>/dev/null || true
  printf '%s=%s\n' "$1" "$(q "$2")" >> "$tmp"
  cat "$tmp" > "$ENVF" && rm -f "$tmp"
}
get_env() { grep "^$1=" "$ENVF" 2>/dev/null | tail -n1 | cut -d= -f2- | sed -e "s/^'//" -e "s/'\$//"; }
secret() { openssl rand -base64 24 | tr -d '+/=\n'; }

# Private settings file next to this script (never published): command-line
# options win; otherwise these keys are read from it.
PRIVATE=""
for f in "$HERE/agentmesh-db.env" "$HERE/../agentmesh-db.env"; do [ -f "$f" ] && PRIVATE=$f && break; done
priv() { grep "^$1=" "$PRIVATE" | tail -n1 | cut -d= -f2- | sed -e "s/^['\"]//" -e "s/['\"]\$//"; }
if [ -n "$PRIVATE" ]; then
  echo "using private settings from $PRIVATE"
  DATABASE_URL=${DATABASE_URL:-$(priv AM_DATABASE_URL)}
  PUBLIC_URL=${PUBLIC_URL:-$(priv AM_PUBLIC_URL)}
  RDV_TOKEN=${RDV_TOKEN:-$(priv AM_RENDEZVOUS_GITHUB_TOKEN)}
fi
check_url "$PUBLIC_URL"

NEW_ADMIN_EMAIL="" NEW_ADMIN_PW="" ADMIN_PW_GENERATED="" APPLY_ADMIN=""
# Asks for the dashboard admin login. $1 = what Enter on the password does
# ("generate" or "required"). A typed login is applied with amctl set-admin once
# the API is up, so it also works when the database already has users.
prompt_admin() {
  read -r -p "  Admin email (username) [$NEW_ADMIN_EMAIL]: " ans
  [ -n "$ans" ] && NEW_ADMIN_EMAIL=$ans
  case "$NEW_ADMIN_EMAIL" in *@*.*) ;; *) die "admin email must look like name@example.com" ;; esac
  local hint="12+ characters, Enter = generate one"; [ "$1" = required ] && hint="12+ characters"
  while :; do
    read -r -s -p "  Admin password ($hint): " NEW_ADMIN_PW; echo
    if [ -z "$NEW_ADMIN_PW" ]; then [ "$1" = generate ] && return 0; echo "  a password is required"; continue; fi
    case "$NEW_ADMIN_PW" in *"'"*) echo "  the password cannot contain a single quote ('), try again"; continue ;; esac
    [ ${#NEW_ADMIN_PW} -ge 12 ] || { echo "  too short (${#NEW_ADMIN_PW} characters), try again"; continue; }
    read -r -s -p "  Repeat the password: " again; echo
    [ "$again" = "$NEW_ADMIN_PW" ] && break
    echo "  passwords do not match, try again"
  done
  APPLY_ADMIN=1
}
if [ ! -f "$ENVF" ]; then
  NEW_ADMIN_EMAIL=admin@agentmesh.local
  if [ -t 0 ]; then
    say "first install: set the dashboard admin account"
    prompt_admin generate
    if [ -z "$DATABASE_URL" ]; then
      read -r -p "  Postgres URL (e.g. Neon direct/unpooled connection string): " DATABASE_URL
    fi
    if [ -z "$EXIT_NODES" ] && [ -z "$NO_EXIT" ]; then
      read -r -p "  Number of exit nodes on this Mac (phones fail over between them; minimum 4) [4]: " EXIT_NODES
    fi
    if [ -z "$PUBLIC_URL" ]; then
      echo "  Public address: your own domain, pointed at this Mac's port 13443 (you manage the DNS / proxy)."
      read -r -p "  Public URL, e.g. https://vpn.example.com (Enter = LAN only, set it later with --public-url): " PUBLIC_URL
      check_url "$PUBLIC_URL"
    fi
  fi
  [ -n "$DATABASE_URL" ] || die "a database is required: pass --database-url, put agentmesh-db.env next to install.sh, or answer the prompt"
  [ -n "$NEW_ADMIN_PW" ] || { NEW_ADMIN_PW=$(secret); ADMIN_PW_GENERATED=1; }
  install -m 600 -o "$RUN_USER" -g "$RUN_GROUP" /dev/null "$ENVF"
  {
    echo "# AgentMesh server settings (read by the launchd services). Keep private."
    echo "AGENTMESH_ENV='production'"
    echo "AGENTMESH_LOG_LEVEL='info'"
    echo "AGENTMESH_NATS_URL='nats://127.0.0.1:14222'"
    echo "AGENTMESH_API_LISTEN='127.0.0.1:18080'"
    echo "AGENTMESH_GATEWAY_LISTEN=':18443'"
    echo "AGENTMESH_GATEWAY_ID='gw-1'"
    echo "AGENTMESH_GATEWAY_TLS_CERT=$(q "$ETC/certs/gateway.pem")"
    echo "AGENTMESH_GATEWAY_TLS_KEY=$(q "$ETC/certs/gateway-key.pem")"
    echo "AGENTMESH_GATEWAY_METRICS_LISTEN='127.0.0.1:19090'"
    echo "AGENTMESH_WORKER_METRICS_LISTEN='127.0.0.1:19091'"
    echo "AGENTMESH_PUBLIC_GATEWAY_URL='https://localhost:13443'"
    echo "AGENTMESH_AUTO_MIGRATE='true'"
    echo "AGENTMESH_COOKIE_SECURE='true'"
    echo "AGENTMESH_TRUST_PROXY_HEADERS='true'"
  } > "$ENVF"
  set_env AGENTMESH_BOOTSTRAP_ADMIN_EMAIL "$NEW_ADMIN_EMAIL"
  set_env AGENTMESH_BOOTSTRAP_ADMIN_PASSWORD "$NEW_ADMIN_PW"
  say "created $ENVF"
else
  # Re-run: offer to change the dashboard admin login (or --set-admin).
  NEW_ADMIN_EMAIL=$(get_env AGENTMESH_BOOTSTRAP_ADMIN_EMAIL); NEW_ADMIN_EMAIL=${NEW_ADMIN_EMAIL:-admin@agentmesh.local}
  ans=n
  if [ -n "$SET_ADMIN" ]; then ans=y
  elif [ -t 0 ]; then read -r -p "Change the dashboard admin login (email / password)? [y/N]: " ans; fi
  case "$ans" in
    [yY]*)
      [ -t 0 ] || die "--set-admin needs a terminal to ask for the new login"
      say "new dashboard admin login (an existing email gets the new password)"
      prompt_admin required ;;
    *) NEW_ADMIN_PW="" ;;
  esac
fi
if [ -n "$APPLY_ADMIN" ]; then
  set_env AGENTMESH_BOOTSTRAP_ADMIN_EMAIL "$NEW_ADMIN_EMAIL"
  set_env AGENTMESH_BOOTSTRAP_ADMIN_PASSWORD "$NEW_ADMIN_PW"
fi
case "$DATABASE_URL" in ""|postgres://*|postgresql://*) ;; *) die "database URL must start with postgres:// or postgresql://" ;; esac
case "$DATABASE_URL" in *-pooler.*) die "use the direct (unpooled) connection string, not the -pooler one" ;; esac
[ -n "$DATABASE_URL" ] && set_env AGENTMESH_DATABASE_URL "$DATABASE_URL"
unset_env() { local tmp; tmp=$(mktemp); grep -v "^$1=" "$ENVF" > "$tmp" 2>/dev/null || true; cat "$tmp" > "$ENVF" && rm -f "$tmp"; }
# Settings of the removed Cloudflare tunnel and Telegram notices.
for k in AM_TUNNEL_TOKEN AM_QUICK_TUNNEL AM_TELEGRAM_BOT_TOKEN AM_TELEGRAM_CHAT_ID AM_DASHBOARD_URL; do unset_env "$k"; done
rm -f "$PREFIX/var/telegram-notified"
LAN_IP=$(ipconfig getifaddr en0 2>/dev/null || ipconfig getifaddr en1 2>/dev/null || true)
if [ -n "$PUBLIC_URL" ]; then
  set_env AGENTMESH_PUBLIC_GATEWAY_URL "${PUBLIC_URL%/}"
else
  case "$(get_env AGENTMESH_PUBLIC_GATEWAY_URL)" in
    ""|*.trycloudflare.com*|https://localhost:*)
      # No domain yet: QR codes point at this Mac on the LAN.
      set_env AGENTMESH_PUBLIC_GATEWAY_URL "https://${LAN_IP:-localhost}:13443"
      echo "note: no public URL set; phones can connect on this network only (add one with --public-url)" ;;
  esac
fi
PUBLIC_HOST=$(get_env AGENTMESH_PUBLIC_GATEWAY_URL | sed -E 's|^https://([^/:]+).*|\1|')
HAS_DOMAIN=1 # a public address of yours, not this Mac's LAN address
case "$PUBLIC_HOST" in ""|localhost|127.0.0.1|"$LAN_IP") HAS_DOMAIN="" ;; esac
if [ -n "$RDV_TOKEN" ]; then
  RDV_GIST=${RDV_GIST:-$DEFAULT_RENDEZVOUS_GIST}
  set_env AM_RENDEZVOUS_GITHUB_TOKEN "$RDV_TOKEN"
  set_env AM_RENDEZVOUS_GIST_ID "$RDV_GIST"
  # The API always returns the latest content (the raw gist URL is cached ~5 min).
  set_env AGENTMESH_RENDEZVOUS_URL "https://api.github.com/gists/$RDV_GIST"
  rm -f "$PREFIX/var/rendezvous-published"
fi
if ! grep -q '^AGENTMESH_USER_TOKEN_KEY=' "$ENVF"; then
  as_user "$PREFIX/bin/amctl" keygen | grep '^AGENTMESH_' >> "$ENVF"
  say "generated signing keys"
fi
# Number of exit nodes: --exit-nodes, else the remembered one, else the ones
# an older install created, else 4. Never fewer than 4 (failover).
if [ -z "$EXIT_NODES" ]; then EXIT_NODES=$(get_env AM_EXIT_NODES); fi
if [ -z "$EXIT_NODES" ]; then EXIT_NODES=$(find "$LAUNCHD_DIR" -maxdepth 1 -name 'com.agentmesh.exit[0-9]*.plist' 2>/dev/null | wc -l | tr -d ' '); fi
case "$EXIT_NODES" in ""|*[!0-9]*) EXIT_NODES=4 ;; esac
[ "$EXIT_NODES" -ge 4 ] || EXIT_NODES=4
set_env AM_EXIT_NODES "$EXIT_NODES"
chown "$RUN_USER:$RUN_GROUP" "$ENVF"; chmod 600 "$ENVF"

# ---- TLS certificate (AgentMesh CA; re-issued when the LAN IP or the public
# host changes, CA kept). It also covers your domain, so a domain pointed
# straight at port 13443 works; a proxy of yours in front may use its own cert.
missing_host() { [ -n "$1" ] && ! grep -qx "$1" "$ETC/certs/.hosts" 2>/dev/null; }
if [ ! -f "$ETC/certs/gateway.pem" ] || missing_host "$LAN_IP" || missing_host "$PUBLIC_HOST"; then
  HOSTS="localhost,127.0.0.1,::1,agent-gateway,$(hostname -s).local${LAN_IP:+,$LAN_IP}"
  case ",$HOSTS," in *",$PUBLIC_HOST,"*) ;; *) [ -n "$PUBLIC_HOST" ] && HOSTS="$HOSTS,$PUBLIC_HOST" ;; esac
  as_user "$PREFIX/bin/amctl" dev-certs -out "$ETC/certs" -hosts "$HOSTS" >/dev/null
  echo "$HOSTS" | tr ',' '\n' > "$ETC/certs/.hosts"
  chown "$RUN_USER:$RUN_GROUP" "$ETC/certs/.hosts"
  say "issued TLS certificate for: $HOSTS"
fi

# ---- Web front config
sed "s|@PREFIX@|$PREFIX|g" "$HERE/Caddyfile" > "$ETC/Caddyfile"
chown "$RUN_USER:$RUN_GROUP" "$ETC/Caddyfile"

# ---- launchd services
cmd_for() {
  case "$1" in
    nats)          echo 'exec "$P/bin/nats-server" -a 127.0.0.1 -p 14222 -m 18222' ;;
    control-api)   echo 'exec "$P/bin/control-api"' ;;
    agent-gateway) echo 'exec "$P/bin/agent-gateway"' ;;
    worker)        echo 'exec "$P/bin/worker"' ;;
    web)           echo 'exec "$P/bin/caddy" run --config "$P/etc/Caddyfile" --adapter caddyfile' ;;
  esac
}
xml() { sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g'; }
write_plist() { # service command (runs as the installing user)
  local who="  <key>UserName</key><string>$RUN_USER</string>
  <key>GroupName</key><string>$RUN_GROUP</string>"
  cat > "$(plist "$1")" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>$(label "$1")</string>
$who
  <key>ProgramArguments</key>
  <array>
    <string>/bin/sh</string><string>-c</string>
    <string>$(printf 'P=%s; AM_PREFIX="$P"; HOME="$P/var"; export HOME AM_PREFIX; set -a; . "$P/etc/agentmesh.env"; set +a; %s' "$PREFIX" "$2" | xml)</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>ThrottleInterval</key><integer>5</integer>
  <key>StandardOutPath</key><string>$LOG/$1.log</string>
  <key>StandardErrorPath</key><string>$LOG/$1.log</string>
</dict>
</plist>
EOF
  chown "root:$ROOT_GROUP" "$(plist "$1")"; chmod 644 "$(plist "$1")"
}
say "starting services"
for s in $SERVICES; do
  c=$(cmd_for "$s")
  write_plist "$s" "$c"
  # The worker starts once the API has created the tables (see below).
  [ "$s" = worker ] || svc_start "$s"
done

say "waiting for the API (first start creates the database tables)"
ok=""
for _ in $(seq 1 90); do
  curl -fsS -o /dev/null http://127.0.0.1:18080/readyz 2>/dev/null && ok=1 && break
  sleep 2
done
[ -n "$ok" ] || die "control-api is not ready; see $LOG/control-api.log"
svc_start worker
if [ -n "$APPLY_ADMIN" ]; then
  # Credentials go through the environment, not argv (process list).
  as_user env AGENTMESH_ADMIN_EMAIL="$NEW_ADMIN_EMAIL" AGENTMESH_ADMIN_PASSWORD="$NEW_ADMIN_PW" \
    AGENTMESH_DATABASE_URL="$(get_env AGENTMESH_DATABASE_URL)" "$PREFIX/bin/amctl" set-admin \
    || die "could not set the admin login; see the message above"
fi
curl -fsSk -o /dev/null https://127.0.0.1:13443/ || echo "warning: web front not answering yet; see $LOG/web.log"

# ---- Rendezvous gist: lets typed 6-digit codes and older QR codes find this
# server. Published once per address (your domain does not change by itself).
PUB=$(get_env AGENTMESH_PUBLIC_GATEWAY_URL)
RDV_TOKEN=$(get_env AM_RENDEZVOUS_GITHUB_TOKEN) RDV_GIST=$(get_env AM_RENDEZVOUS_GIST_ID)
if [ -n "$RDV_TOKEN" ] && [ -n "$RDV_GIST" ] && [ -n "$HAS_DOMAIN" ] && [ "$(cat "$PREFIX/var/rendezvous-published" 2>/dev/null)" != "$PUB" ]; then
  body=$(printf '{"files":{"agentmesh-endpoint.json":{"content":"{\\"url\\":\\"%s\\",\\"updated\\":\\"%s\\"}"}}}' "$PUB" "$(date -u +%Y-%m-%dT%H:%M:%SZ)")
  if curl -fsS -o /dev/null -m 20 -X PATCH -H "Authorization: Bearer $RDV_TOKEN" \
       -H "Accept: application/vnd.github+json" -d "$body" "https://api.github.com/gists/$RDV_GIST"; then
    as_user sh -c 'echo "$1" > "$2"' _ "$PUB" "$PREFIX/var/rendezvous-published"; say "rendezvous gist now points at $PUB"
  else
    echo "warning: could not update the rendezvous gist (check AM_RENDEZVOUS_GITHUB_TOKEN)"
  fi
fi

# ---- This Mac as the exit node (what phones connect to), like the Windows setup's
# exit agent. Enrolled automatically with a single-use token from this server.
AGENT_PLIST=${AM_AGENT_PLIST:-/Library/LaunchDaemons/io.agentmesh.agent.plist}
AGENT_CONF="${AM_AGENT_STATE:-/Library/Application Support/AgentMesh}/agent.json"
exit_nodes() { # N exit agents on this Mac, each its own launchd service and its own name
  local n=1 host name S names tok cmd
  # Failover needs several nodes, so there are always at least 4.
  host=$(hostname -s)
  names=$(as_user env AGENTMESH_DATABASE_URL="$(get_env AGENTMESH_DATABASE_URL)" "$PREFIX/bin/amctl" device-names 2>/dev/null || true)
  while [ "$n" -le "$EXIT_NODES" ]; do
    name="$host-exit-$n"; S="$PREFIX/var/exit$n"
    svc_stop "exit$n"
    if [ -n "$RESET_EXIT" ] || [ ! -f "$S/agent.json" ] || ! printf '%s\n' "$names" | grep -qxF "$name"; then
      say "registering exit node $name"
      rm -rf "$S"; as_user mkdir -p "$S"
      tok=$(as_user env AGENTMESH_DATABASE_URL="$(get_env AGENTMESH_DATABASE_URL)" "$PREFIX/bin/amctl" local-enroll-token "$name") \
        || die "could not create an enrollment token for $name"
      as_user env AGENTMESH_DEVICE_NAME="$name" "$PREFIX/bin/agentmesh-agent" enroll --server https://127.0.0.1:18443 --token "$tok" \
        --ca-file "$ETC/certs/ca.pem" --enable-exit-node --force --state-dir "$S" </dev/null \
        || die "could not register $name; see the message above (is the gateway on port 18443 up? see $LOG/agent-gateway.log)"
    fi
    cmd='export AGENTMESH_DEVICE_NAME="'$name'"; exec "$P/bin/agentmesh-agent" run --state-dir "$P/var/exit'$n'"'
    write_plist "exit$n" "$cmd"
    svc_start "exit$n"
    n=$((n+1))
  done
  # Fewer than before: stop the extra ones (they show offline in the dashboard; delete them there).
  for f in "$LAUNCHD_DIR"/com.agentmesh.exit[0-9]*.plist; do
    [ -f "$f" ] || continue
    n=${f##*com.agentmesh.exit}; n=${n%.plist}
    case "$n" in *[!0-9]*) continue ;; esac
    if [ "$n" -gt "$EXIT_NODES" ]; then say "removing exit node $host-exit-$n"; svc_stop "exit$n"; rm -f "$f"; fi
  done
}

if [ -n "$NO_EXIT" ]; then
  : # --no-exit-node
elif [ -n "$AGENT_TOKEN" ]; then
  say "installing this Mac's agent with the token you gave"
  sh "$HERE/agent/install.sh" --server https://127.0.0.1:18443 --token "$AGENT_TOKEN" \
    --ca-file "$ETC/certs/ca.pem" --enable-exit-node --force \
    || die "could not install this Mac's agent; see the message above"
else
  [ -x "$PREFIX/bin/agentmesh-agent" ] || die "agent/agentmesh-agent not found in the package; extract the whole package first"
  exit_nodes
fi

DB=$(get_env AGENTMESH_DATABASE_URL)
echo
echo "=============================================================="
echo " AgentMesh server is running (native, no Docker)"
echo "   Dashboard (this Mac):  https://localhost:13443"
[ -n "$LAN_IP" ] && echo "   Dashboard (your LAN):  https://$LAN_IP:13443"
echo "   Agents connect to:     https://${LAN_IP:-<this-mac>}:18443  (LAN)  or the public URL"
echo "   Public URL:            $PUB"
if [ -n "$HAS_DOMAIN" ]; then echo "                          (your domain → this Mac's port 13443; you manage DNS / proxy)"
else echo "                          (LAN only; for other networks: --public-url https://your.domain)"; fi
echo "   Database:              $(echo "$DB" | sed -E 's|^[a-z]+://[^@]*@([^/:?]+).*|\1|')"
if [ -n "$ADMIN_PW_GENERATED" ]; then
  echo "   Admin login:           $NEW_ADMIN_EMAIL / $NEW_ADMIN_PW   (generated; save it)"
elif [ -n "$NEW_ADMIN_PW" ]; then
  echo "   Admin login:           $NEW_ADMIN_EMAIL / the password you just set"
fi
[ -n "$ADMIN_PW_GENERATED" ] && echo "   (A generated admin is created only if the database has no users yet; use --set-admin to choose one.)"
echo
echo "   Settings: $ENVF     Logs: $LOG/"
echo "   Restart one service:  sudo launchctl kickstart -k system/com.agentmesh.control-api"
echo "   Keep the Mac awake:   System Settings → Energy → Prevent automatic sleeping"
echo "=============================================================="
