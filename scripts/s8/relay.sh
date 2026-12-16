#!/bin/sh
# S8 test servers only: run job scripts pushed to the repository's `ops` branch
# and push their output back. The owner chose this (2026-12-16) because the
# development environment cannot reach SSH. Anyone who can push to the
# repository can run root commands on the host: remove it after S8/S9 with
#   sh /opt/cdn-relay/relay.sh uninstall
# Layout on `ops`: jobs/<host>/<id>.sh -> results/<host>/<id>.log and <id>.exit
# Job output is pushed to GitHub: jobs must never print secrets.
set -eu

repo=xfangyang/CDN-Go
base=${CDN_RELAY_BASE:-/opt/cdn-relay}
token_file=${CDN_RELAY_TOKEN_FILE:-/root/.config/cdn-relay/token}
work=$base/repo

git_auth() {
  git -c credential.helper= \
    -c credential.helper='!f() { echo username=x-access-token; printf "password=%s\n" "$(cat '"$token_file"')"; }; f' "$@"
}

push() {
  i=0
  while :; do
    if git_auth -C "$work" push -q origin HEAD:ops 2>/dev/null; then return 0; fi
    i=$((i + 1)); [ "$i" -lt 6 ] || return 1
    sleep 3
    git_auth -C "$work" pull -q --rebase origin ops || git -C "$work" rebase --abort 2>/dev/null || true
  done
}

publish() { # host id final
  dir=$work/results/$1
  mkdir -p "$dir"
  tail -n 3000 "$base/run/$2.log" > "$dir/$2.log" 2>/dev/null || true
  [ "$3" = final ] && cp "$base/run/$2.exit" "$dir/$2.exit"
  git -C "$work" add "results/$1"
  git -C "$work" -c user.name="relay-$1" -c user.email="relay@invalid" commit -qm "$1: $2 $3" || true
  push || echo "push failed for $2" >&2
}

loop() {
  host=$(cat "$base/host")
  mkdir -p "$base/run"
  while :; do
    git_auth -C "$work" fetch -q origin ops && git -C "$work" reset -q --hard origin/ops || { sleep 20; continue; }
    for job in "$work/jobs/$host"/*.sh; do
      [ -f "$job" ] || continue
      id=$(basename "$job" .sh)
      [ -f "$work/results/$host/$id.exit" ] && continue
      [ -f "$base/run/$id.exit" ] && { publish "$host" "$id" final; continue; }
      cp "$job" "$base/run/$id.sh"
      (rc=0; export HOME=/root; [ -f /etc/profile.d/cdn-go.sh ] && . /etc/profile.d/cdn-go.sh; cd /root && timeout 4h sh "$base/run/$id.sh" > "$base/run/$id.log" 2>&1 || rc=$?; echo "$rc" > "$base/run/$id.exit.tmp"; mv "$base/run/$id.exit.tmp" "$base/run/$id.exit") &
      pid=$!
      n=0
      while kill -0 "$pid" 2>/dev/null; do
        sleep 5; n=$((n + 1))
        [ $((n % 12)) -eq 0 ] && publish "$host" "$id" running
      done
      wait "$pid" || true
      publish "$host" "$id" final
    done
    sleep 15
  done
}

case "${1:-}" in
  install)
    [ "$(id -u)" -eq 0 ] || { echo "run as root" >&2; exit 1; }
    host=${2:?usage: relay.sh install <host-name>}
    [ -s "$token_file" ] || { echo "token file $token_file missing" >&2; exit 1; }
    command -v git >/dev/null || { apt-get update -qq && apt-get install -y -qq git; }
    umask 077
    mkdir -p "$base"
    printf '%s\n' "$host" > "$base/host"
    cp "$0" "$base/relay.sh"
    rm -rf "$work"
    git_auth clone -q --branch ops --single-branch "${CDN_RELAY_URL:-https://github.com/$repo.git}" "$work"
    cat > /etc/systemd/system/cdn-relay.service <<EOF
[Unit]
Description=CDN-Go S8 test job relay (remove after S8/S9)
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/bin/sh $base/relay.sh loop
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable --now cdn-relay
    echo "relay installed as $host; status: systemctl status cdn-relay"
    ;;
  loop) loop ;;
  uninstall)
    systemctl disable --now cdn-relay 2>/dev/null || true
    rm -f /etc/systemd/system/cdn-relay.service
    systemctl daemon-reload
    rm -rf "$base" /root/.config/cdn-relay
    echo "relay removed; also revoke the GitHub token"
    ;;
  *) echo "usage: relay.sh install <host>|loop|uninstall" >&2; exit 2 ;;
esac
