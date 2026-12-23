#!/bin/sh
# read-only: tool versions on the current master, to reproduce them on the rehearsal servers
cat /etc/profile.d/cdn-go.sh 2>/dev/null | grep -vi -E 'token|key|secret|password'
. /etc/profile.d/cdn-go.sh 2>/dev/null
which go node pnpm docker corepack; go version; node -v; pnpm -v; docker version --format '{{.Server.Version}}'
docker info 2>/dev/null | grep -A3 'Registry Mirrors'; cat /etc/docker/daemon.json 2>/dev/null
dpkg -l | awk '$2 ~ /^(docker|docker.io|docker-ce|containerd|certbot|build-essential|git)$/ {print $2, $3}'
ls /opt/cdn-go-src/dist/edge; swapon --show
echo TOOLCHAIN_END
