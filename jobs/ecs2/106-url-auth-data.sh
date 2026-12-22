# policy data file (name only) and the age of the TLS-stage error seen in the log
grep -rlI --devices=skip -e URL_AUTH /opt/cdn-go --exclude='*.lua' 2>/dev/null | head -8
L=/var/log/cdn-go/error.log
echo "--- now $(date '+%Y/%m/%d %H:%M:%S')"
echo "module-load errors in ssl stage: total $(grep -c "ssl_client_hello_by_lua" $L)"
grep -E "ssl_client_hello_by_lua|module 'ngx\.|failed to load|lua entry thread aborted" $L | grep -E "^20" | tail -n 4 | cut -c1-230
echo "--- errors since 11:00 by first words:"
awk '$1=="2026/12/22" && $2>="11:00:00"' $L | sed -E 's/^.{20}//; s/#[0-9]+: \*?[0-9]* ?//' | cut -c1-90 | sort | uniq -c | sort -rn | head -6
