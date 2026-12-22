# read only: which ports do the two test sites listen on, before (bundle 37) and after (38) the upgrade
for b in 37 38; do for f in 1 2; do echo "== bundle $b site $f"; grep -E "^\s*(listen|server_name)" /opt/cdn-go/agent/bundles/$b/runtime/conf/sites/$f.conf 2>&1 | sort | uniq -c; done; done
echo END
