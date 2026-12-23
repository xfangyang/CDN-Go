#!/bin/sh
# system packages the node installer checks for (it never installs them itself)
set -eu
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get -o DPkg::Lock::Timeout=1200 install -y -qq openssl logrotate ipset iptables >/dev/null
for c in openssl logrotate ipset iptables ip6tables python3 systemctl; do command -v $c >/dev/null && echo "$c ok" || echo "$c MISSING"; done
echo PACKAGES_DONE
