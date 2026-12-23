#!/bin/sh
# read-only: why the master does not start after the certificate change
journalctl -u cdn-s8-master-api -n 25 --no-pager -o cat | sed -E 's/service\.id=.*ts=[^ ]* //; s/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-600 | tail -n 20
ls -l /opt/cdn-go-s8/portal-tls; grep -nE '^  tls_(cert|key)_file:' /opt/cdn-go-s8/master-configs/fixture.yaml
systemctl is-active cdn-s8-master-api cdn-s8-master-task
echo WHY_DONE
