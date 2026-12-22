ss -ltnp 2>/dev/null | awk '{print $4, $6}' | grep -E ':(80|443|8443|8080|18443|8[0-9]{3}|9[0-9]{3}) ' | sed 's/users:(("//; s/".*//' | sort -u
echo ---
systemctl cat cdn-s8-license-api 2>/dev/null | grep -iE "LISTEN|DOMAIN|HOST|ExecStart" | sed -E 's/(PASSWORD|SECRET|TOKEN|DSN)=[^ ]*/\1=***/g'
echo ---
grep -rhE "server_name|reverse_proxy|proxy_pass" /etc/nginx /etc/caddy /opt/cdn-go-s8 2>/dev/null | head -20
