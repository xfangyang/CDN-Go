grep -E 'emerg|alert|crit|\[error\]|\[warn\]' /var/log/cdn-go/error.log | tail -n 12 | cut -c1-420
