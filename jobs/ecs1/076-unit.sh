grep ExecStart /etc/systemd/system/cdn-s8-master-api.service
ls /opt/cdn-go-s8 | tr '\n' ' '; echo
C=$(grep ExecStart /etc/systemd/system/cdn-s8-master-api.service | sed 's/.*--conf //')
echo "conf dir: $C"; ls $C; grep -rn "tls_cert_file\|tls_key_file\|admin_domain\|user_domain\|cert_file\|key_file\|ca_file" $C/portal.yaml 2>/dev/null | cut -c1-200
