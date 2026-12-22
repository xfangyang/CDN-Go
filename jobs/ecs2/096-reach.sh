# does the master's security group let 8443 through? (a listener is running there for a few minutes)
curl -s -m 8 -o /dev/null -w "8443 http=%{http_code} connect=%{time_connect}\n" http://47.236.66.47:8443/ || echo "8443 unreachable (exit $?)"
