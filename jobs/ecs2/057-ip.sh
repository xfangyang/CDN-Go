echo "eip(metadata): $(curl -s -m 5 http://100.100.100.200/latest/meta-data/eipv4 2>/dev/null)"
echo "private: $(hostname -I)"
echo "outbound: $(curl -s -m 6 https://api.ipify.org 2>/dev/null)"
echo done
