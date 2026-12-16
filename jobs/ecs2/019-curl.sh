curl -s -m 8 -o /dev/null -w "origin public 8081: %{http_code}\n" http://47.237.111.116:8081/ || echo "origin public 8081: unreachable"
