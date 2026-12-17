#!/bin/sh
# read-only: names of ES env vars (not values) and ES state over https
echo "== es.env var names"; sed -E 's/=.*//' /opt/cdn-go-s8/es.env
ls /opt/cdn-go-s8 | grep -iE 'es' 
set -a; . /opt/cdn-go-s8/es.env; set +a
env | grep -iE '^CDN_MASTER_ES' | sed -E 's/=.*//'
user=$(env | grep -iE '^CDN_MASTER_ES_(USER|USERNAME)=' | head -1 | cut -d= -f2-)
pass=$(env | grep -iE '^CDN_MASTER_ES_PASS' | head -1 | cut -d= -f2-)
echo "user set: $([ -n "$user" ] && echo yes || echo no)  pass set: $([ -n "$pass" ] && echo yes || echo no)"
echo "== health"; curl -s -m 8 --cacert /opt/cdn-go-s8/es-ca.pem -u "$user:$pass" https://172.31.192.1:9200/_cluster/health | head -c 300; echo
echo "== data streams"; curl -s -m 8 --cacert /opt/cdn-go-s8/es-ca.pem -u "$user:$pass" 'https://172.31.192.1:9200/_cat/indices/*cdn*?v&h=index,docs.count,store.size' | head -20
echo "== access doc count"; curl -s -m 8 --cacert /opt/cdn-go-s8/es-ca.pem -u "$user:$pass" 'https://172.31.192.1:9200/cdn-access*/_count' | head -c 200; echo
