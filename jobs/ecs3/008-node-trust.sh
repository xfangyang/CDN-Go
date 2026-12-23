#!/bin/sh
# the two PUBLIC trust files a node needs before installing
B=/opt/cdn-go-s8/node-bootstrap
cat $B/communication-ca.pem; cat $B/release-public.pem; echo "ca_sha256=$(cat $B/communication-ca.sha256)"
echo TRUST_DONE
