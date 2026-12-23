#!/bin/sh
# the license center's PUBLIC verification key, needed to build the rehearsal master
openssl pkey -in /opt/cdn-go-s8/license-test-only-signing.pem -pubout -outform DER | tail -c 32 | base64 | tr '+/' '-_' | tr -d '=\n'; echo
echo KEY_DONE
