# add the missing licence task service on the TEST licence centre (mail queue and system jobs)
set -u
u=/etc/systemd/system/cdn-s8-license-task.service
[ -e "$u" ] && { echo "unit already exists"; } || sed -e 's/license api$/license task queue and system jobs/' -e 's#bin/cdn-license api #bin/cdn-license task #' /etc/systemd/system/cdn-s8-license-api.service > "$u"
chmod 0644 "$u"; grep -E "^(Description|ExecStart)=" "$u"
systemctl daemon-reload && systemctl enable --now cdn-s8-license-task 2>&1 | tail -2
sleep 20
echo "task=$(systemctl is-active cdn-s8-license-task) restarts=$(systemctl show cdn-s8-license-task -p NRestarts --value)"
journalctl -u cdn-s8-license-task --since "-1 min" --no-pager | grep -iE "error|fail|panic|smtp|mail" | tail -6 | sed -E 's/[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+/<mail>/g; s/[A-Za-z0-9_+=\/-]{40,}/<masked>/g' | cut -c1-260
echo DONE
