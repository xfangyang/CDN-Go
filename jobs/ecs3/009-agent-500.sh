#!/bin/sh
# read-only: which agent request the new master answers with 500
mask() { sed -E 's/service\.id=.*ts=[^ ]* //; s/[A-Za-z0-9_+=-]{32,}/<masked>/g' | cut -c1-700; }
for u in cdn-s8-master-api cdn-s8-master-task; do
  echo "== $u"
  journalctl -u $u --since '8 min ago' --no-pager -o cat | grep -iE 'code=5[0-9][0-9]|" 500|status=500|level=(ERROR|error)|ERROR' | grep -v -i 'captcha' | mask | sed -E 's/trace_id=[^ ]*//; s/span_id=[^ ]*//' | tail -n 12
done
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
$P -c "select 'node '||id||' status='||status||' type='||coalesce(node_type::text,'')||' hb='||coalesce(last_heartbeat_at::text,'') from cdn_node order by id" 2>&1 | cut -c1-200
$P -c "select 'task '||id||' '||type||' '||status||' '||coalesce(left(last_error,100),'') from cdn_system_task where status not in ('SUCCESS','SUCCEEDED') order by id desc limit 8" 2>&1 | cut -c1-200
echo WHY_DONE
