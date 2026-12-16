which dig >/dev/null 2>&1 || apt-get install -y -q dnsutils >/dev/null 2>&1
N=84a82q70l2qf.pulsehighspeedcdn.com
for s in 8.8.8.8 vip7.alidns.com; do echo "== @$s"; dig +short +time=5 +tries=1 @$s $N A; dig +short +time=5 +tries=1 @$s $N CNAME; done
