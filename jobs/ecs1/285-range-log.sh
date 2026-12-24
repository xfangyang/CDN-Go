# read-only: which byte ranges the nodes asked the test origin for
journalctl -u cdn-s9-origin-b --since "-10 min" --no-pager | grep -o "REQ big.bin range=.*" | sort | uniq -c
echo DONE
