awk '{print $2}' /root/s9-poll.log | uniq -c | head
echo "-- transitions"; awk 'NR==1{p=$2;print "first",$0;next} $2!=p{print "change:",$0; p=$2}' /root/s9-poll.log | head -5
echo "-- last"; tail -2 /root/s9-poll.log
