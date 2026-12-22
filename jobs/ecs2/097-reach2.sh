# quick check of our own master: which of the ports we already listen on are reachable from outside
for p in 8081 18443; do
  if timeout 6 bash -c "exec 3<>/dev/tcp/47.236.66.47/$p" 2>/dev/null; then echo "$p open"; else echo "$p blocked"; fi
done
