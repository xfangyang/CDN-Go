#!/bin/sh
# read-only: host firewall on the node, and whether outside packets reach port 20001
iptables -S 2>/dev/null | head -20
command -v ufw >/dev/null && ufw status | head -3
nft list ruleset 2>/dev/null | grep -cE 'drop|reject' | sed 's/^/nft drop or reject rules: /'
grep -c '"server_port":20001' /var/log/cdn-go/stream.json | sed 's/^/sessions logged on 20001: /'
grep '"server_port":20001' /var/log/cdn-go/stream.json | sed -E 's/.*"client_ip":"([^"]*)".*/\1/' | sort | uniq -c
echo FW_DONE
