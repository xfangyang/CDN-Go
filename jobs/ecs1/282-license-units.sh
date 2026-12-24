# read-only: which licence processes run here and how the api unit is written (no secrets printed)
systemctl list-units --no-legend --all 'cdn-s8-*' | awk '{print $1, $3, $4}'
f=$(systemctl show cdn-s8-license-api -p FragmentPath --value); echo "unit: $f"
[ -f "$f" ] && sed -E 's/^(Environment=[A-Za-z0-9_]+=).*/\1<hidden>/' "$f"
ls /run/systemd/transient/ 2>/dev/null | grep -i cdn-s8
ls /opt/cdn-go-s8 | tr '\n' ' '; echo
ls /opt/cdn-go-s8/license-configs 2>/dev/null | tr '\n' ' '; echo
echo DONE
