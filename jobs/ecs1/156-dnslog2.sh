journalctl -u cdn-s8-master-task --since '-20 min' --no-pager | grep -i -E 'dns|aliyun' | grep -v 'weight switch not on: want=.*rows=0' | sed -E 's/(AccessKey[A-Za-z]*|Signature|secret|token)=[^& "]+/\1=<hidden>/Ig' | cut -c1-420 | tail -n 10
echo "--- weight lines"
journalctl -u cdn-s8-master-task --since '-20 min' --no-pager | grep -E 'weight switch not on' | tail -n 2 | cut -c1-420
echo done
