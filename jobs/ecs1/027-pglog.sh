docker logs --since 10m cdn-s8-postgres 2>&1 | grep -E "ERROR|STATEMENT|DETAIL" | cut -c1-300 | tail -n 12
journalctl -u cdn-s8-master-api --since "10 min ago" --no-pager -o cat | grep -vi "captcha\|handshake\|MasterLicense" | sed 's/service.id=.*ts=[^ ]* //' | cut -c1-400 | tail -n 8
