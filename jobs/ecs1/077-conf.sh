grep -nE "tls|cert|ca_file|key_file|_domain|http_address|address" /opt/cdn-go-s8/master-configs/fixture.yaml | grep -viE "password|secret|dsn|token" | cut -c1-200
