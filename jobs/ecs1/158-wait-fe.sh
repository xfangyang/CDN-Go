for i in $(seq 1 100); do grep -q DEPLOYFE_DONE /root/deploy-fe.out && break; pgrep -f deploy-fe.sh >/dev/null || break; sleep 15; done
tail -n 8 /root/deploy-fe.out | cut -c1-200
