grep -iE "tls|cert|portal|domain|listen|comm" /opt/cdn-go-s8/cdn-s8-master-api.env | grep -viE "password|secret|dsn|key=|token" | cut -c1-200
echo ---; grep -iE "key" /opt/cdn-go-s8/cdn-s8-master-api.env | sed 's/=.*/=<redacted>/' | head
