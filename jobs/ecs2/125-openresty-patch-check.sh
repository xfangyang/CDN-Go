#!/bin/sh
# read-only: does the installed OpenResty carry the ClientHello patch; resources
pid=$(pgrep -f 'nginx: master' | head -1)
bin=$(readlink -f /proc/$pid/exe 2>/dev/null)
echo "nginx=$bin"
[ -n "$bin" ] && { "$bin" -V 2>&1 | head -2; echo "ffi_symbol_hits=$(grep -c ngx_http_cdn_ffi_client_hello "$bin" 2>/dev/null)"; echo "raw_ext_in_bin=$(grep -c cdn_SSL_client_hello_get0_raw_extensions "$bin" 2>/dev/null)"; }
lib=$(ldd "$bin" 2>/dev/null | awk '/libssl/{print $3}' | head -1)
echo "libssl=$lib"; [ -n "$lib" ] && echo "raw_ext_hits=$(grep -c cdn_SSL_client_hello_get0_raw_extensions "$lib" 2>/dev/null)"
echo "== agent"; ps -o args= -C cdn-agent 2>/dev/null | head -2
free -m | head -2; df -h / | tail -1
echo END
