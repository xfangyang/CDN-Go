ss -ltnp 2>/dev/null | grep -E "cdn-license" | awk '{print $4, $6}'
echo ---
grep -rhiE "listen|addr|bind|domain|host" /opt/cdn-go-s8/license-configs 2>/dev/null | grep -viE "password|secret|token|dsn|key" | head -15
