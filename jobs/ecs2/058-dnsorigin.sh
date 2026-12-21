curl -sS -m 6 -o /dev/null -w "origin new public 47.236.66.47:8081 code=%{http_code}\n" http://47.236.66.47:8081/ 2>&1 | tail -1
curl -sS -m 6 -o /dev/null -w "origin private 172.31.192.1:8081 code=%{http_code}\n" http://172.31.192.1:8081/ 2>&1 | tail -1
for n in awm.pulsescdn.com 84a82q70l2qf.pulsehighspeedcdn.com 0wqt0dgqosq6.pulsehighspeedcdn.com; do echo "$n -> $(getent hosts $n | head -1)"; done
which dig >/dev/null 2>&1 && { dig +short awm.pulsescdn.com @8.8.8.8 | tr '\n' ' '; echo; }
echo done
