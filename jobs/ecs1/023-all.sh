journalctl -u cdn-s8-master-api -u cdn-s8-master-task --since "4 min ago" --no-pager -o cat | grep -v "GenerateCaptcha\|TLS handshake" | sed 's/service.id=.*ts=[^ ]* //' | cut -c1-500 | tail -n 15
