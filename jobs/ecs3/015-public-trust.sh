#!/bin/sh
# print the two PUBLIC trust files (CA certificate and release public key)
cat /opt/cdn-go-s8/node-bootstrap/communication-ca.pem
cat /opt/cdn-go-s8/node-bootstrap/release-public.pem
echo TRUST_DONE
