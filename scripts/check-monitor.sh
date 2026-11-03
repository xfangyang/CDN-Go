#!/bin/sh
set -eu
task_repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$task_repo"
go -C backend test -race -count=1 ./pkg/monitorproto ./pkg/agentproto
go -C backend vet ./pkg/monitorproto ./pkg/agentproto
go -C monitor test -race -count=1 ./...
go -C monitor vet ./...
python3 -m unittest discover -s deploy/monitor -p 'test_*.py' -v
sh -n deploy/monitor/install.sh deploy/monitor/uninstall.sh
task_monitor_tmp=$(mktemp -d)
trap 'rm -rf "$task_monitor_tmp"' EXIT HUP INT TERM
python3 deploy/monitor/generate.py --output "$task_monitor_tmp/install.sh"
cmp deploy/monitor/install.sh "$task_monitor_tmp/install.sh"
python3 deploy/monitor/generate.py --output "$task_monitor_tmp/uninstall.sh" --uninstall
cmp deploy/monitor/uninstall.sh "$task_monitor_tmp/uninstall.sh"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go -C monitor build -trimpath -o ../dist/cdn-monitor ./cmd/cdn-monitor
