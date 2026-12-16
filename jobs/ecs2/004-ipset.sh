export DEBIAN_FRONTEND=noninteractive
apt-get update -qq && apt-get install -y -qq ipset
ipset --version
ls /root/cdn-bootstrap
