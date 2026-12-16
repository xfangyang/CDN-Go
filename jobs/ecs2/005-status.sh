systemctl is-active cdn-agent cdn-edge cdn-filebeat
systemctl list-units 'cdn-*' --no-legend | cut -c1-120
journalctl -u cdn-agent --no-pager -n 12 -o cat | cut -c1-240
