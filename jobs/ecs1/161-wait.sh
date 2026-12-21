for i in $(seq 1 120); do grep -q DEPLOYFE_DONE /root/deploy-fe.out && break; pgrep -f deploy-fe.sh >/dev/null || break; sleep 10; done
tail -n 6 /root/deploy-fe.out | cut -c1-200
