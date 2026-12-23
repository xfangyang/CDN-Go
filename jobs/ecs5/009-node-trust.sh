#!/bin/sh
# owner approved: switch this rehearsal node to the new PUBLIC release key (in place, backups kept)
set -eu
umask 077
a=/opt/cdn-go/agent
key=$a/conf/release-public.pem
rows=$a/install/components.json
cp -p "$key" /root/release-public.pem.prev
cp -p "$rows" /root/components.json.prev
before="$(stat -c %i "$key") $(stat -c %i "$rows")"
cat > "$key" <<'PEM'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAOtrd63GS79ulsyWuxSsiAsBuBDFtAu0MeAKuM85fD8M=
-----END PUBLIC KEY-----
PEM
python3 -I - "$rows" "$key" <<'PY'
import base64, json, subprocess, sys, tempfile, os
rows_path, key = sys.argv[1], sys.argv[2]
sig = "J-4PQitCckCNCM4X3ERx9hFZOwUomxJLMld41f0jhdCHhcxW_XQIWrJk6jr3aL99NXZXuI6ekKKxUk8bVgZHDA"
rows = json.load(open(rows_path))
for r in rows:
    r["signature"] = sig
    with tempfile.TemporaryDirectory() as d:
        open(d + "/sig", "wb").write(base64.urlsafe_b64decode(sig + "=="))
        open(d + "/data", "wb").write(b"cdn-go-release-manifest-v1\n" + base64.b64decode(r["manifest"]))
        p = subprocess.run(["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", key, "-rawin", "-sigfile", d + "/sig", "-in", d + "/data"], capture_output=True)
        if p.returncode:
            sys.exit("signature check failed for " + r["component"])
open(rows_path, "w").write(json.dumps(rows))
print("verified", sorted((r["component"], r["version"]) for r in rows))
PY
[ "$before" = "$(stat -c %i "$key") $(stat -c %i "$rows")" ] && echo "same files (inodes unchanged)"
stat -c '%a %n' "$key" "$rows"
for u in cdn-agent cdn-edge cdn-filebeat; do printf '%s=%s ' "$u" "$(systemctl is-active $u)"; done; echo
"$a/bin/cdn-agent" --version 2>&1 | head -1 || true
echo TRUST_DONE
