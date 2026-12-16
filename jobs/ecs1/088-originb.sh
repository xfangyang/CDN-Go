# S9: second TEST origin on 8082 to measure how fast an origin change reaches the node.
mkdir -p /opt/s9-origin /opt/s9-origin-b
printf 'ORIGIN A\n' > /opt/s9-origin/b.html
printf 'ORIGIN B\n' > /opt/s9-origin-b/b.html
printf '<html>S9 origin B</html>\n' > /opt/s9-origin-b/index.html
grep -E "ExecStart|WorkingDirectory" /etc/systemd/system/cdn-s9-origin.service
