NG=/opt/cdn-go/edge/runtime/nginx/sbin/nginx
for v in 10 11; do B=/opt/cdn-go/agent/bundles/$v/runtime; s=$(date +%s.%N); $NG -t -p $B -c $B/conf/nginx.conf >/dev/null 2>&1; e=$(date +%s.%N); echo "bundle $v nginx -t: $(echo "$e - $s" | bc) s"; done
nproc; uptime
grep -n 'init_by_lua\|init_worker\|lua_shared_dict' /opt/cdn-go/agent/bundles/11/runtime/conf/nginx.conf | head -20
du -sh /opt/cdn-go/agent/bundles/11/runtime/lua /opt/cdn-go/agent/bundles/11/runtime/policy 2>&1
