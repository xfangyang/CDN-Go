B=/opt/cdn-go/agent/bundles/$(readlink /opt/cdn-go/edge/current | sed 's#.*/bundles/##; s#/runtime##')/runtime
echo "bundle $B"; ls $B | head; ls $B/conf/sites | head
grep -n -i 'waf' $B/conf/sites/1.conf | head -8 | cut -c1-200
ls $B/lua/cdn 2>/dev/null | head -30
echo done
