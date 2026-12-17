awk 'NR==1{p=$3;print "first:",$0;next} $3!=p{print "change:",$0; p=$3}' /root/s9-poll.log | head -5
echo "-- around the change"; grep -n "ORIGIN B" /root/s9-poll.log | head -1
L=$(grep -n "ORIGIN B" /root/s9-poll.log | head -1 | cut -d: -f1); [ -n "$L" ] && sed -n "$((L-3)),$((L+1))p" /root/s9-poll.log
