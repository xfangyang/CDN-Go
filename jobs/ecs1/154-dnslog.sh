journalctl -u cdn-s8-master-task --since '-12 min' --no-pager | grep -i -E 'dns|aliyun|alidns|provider|reject' | sed -E 's/(AccessKey[A-Za-z]*|Signature|secret|token)=[^& "]+/\1=<hidden>/Ig' | tail -n 12 | cut -c1-400
echo done
