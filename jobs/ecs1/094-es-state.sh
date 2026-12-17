#!/bin/sh
# read-only: ES / master log settings state (no secrets printed)
echo "== docker"; docker ps --format '{{.Names}} {{.Status}}' 2>&1 | head
echo "== es health"; curl -s -m 5 http://127.0.0.1:9200/_cluster/health 2>&1 | head -c 400; echo
echo "== es indices"; curl -s -m 5 'http://127.0.0.1:9200/_cat/indices?v' 2>&1 | head -20
echo "== listen 9200"; ss -ltnp 2>/dev/null | grep -E ':9200|:9300' | head
echo "== es_project / log config keys in fixture (names only)"; grep -n -iE 'elastic|es_|filebeat|log' /opt/cdn-go-s8/master-configs/fixture.yaml | sed -E 's/(password|secret|token|key)[^:]*:.*/\1: <redacted>/I' | head -30
echo "== master log es errors (last)"; journalctl -u cdn-s8-master-task --no-pager -n 400 2>/dev/null | grep -iE 'es_project|elasticsearch|ES_' | tail -5 | cut -c1-240
