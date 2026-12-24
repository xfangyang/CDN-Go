# read-only: log lines of the two dropped probe requests (round2=42 and round2=159)
d=/var/log/cdn-go; ls $d | tr '\n' ' '; echo
for f in $d/*.log $d/*.json; do [ -f "$f" ] || continue; grep -E "round2=(42|159)[^0-9]" "$f" | sed -E 's/[A-Za-z0-9+\/=_-]{40,}/<masked>/g' | cut -c1-600 | head -4 | sed "s|^|$(basename $f): |"; done
grep -hE "round2=(42|159)[^0-9]" /opt/cdn-go/edge/logs/*.log 2>/dev/null | cut -c1-400 | head -4
grep -hE "2026/12/24 15:0[4-8]" /opt/cdn-go/edge/logs/error.log /var/log/cdn-go/error.log 2>/dev/null | cut -c1-260 | tail -4
echo DONE
