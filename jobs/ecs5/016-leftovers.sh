#!/bin/sh
# read-only: what the purge left behind and why
ls -ld / /var /var/log /var/cache /var/log/cdn-go /var/cache/cdn-go /var/cache/cdn-go-data 2>&1
ls -l /var/log/cdn-go 2>&1
for d in /var/cache/cdn-go /var/cache/cdn-go-data; do echo "$d entries=$(find $d -mindepth 1 2>/dev/null | wc -l) files=$(find $d -type f 2>/dev/null | wc -l)"; find $d -mindepth 1 -maxdepth 2 2>/dev/null | head -4 | xargs -r ls -ld | awk '{print $1,$3,$4,$NF}'; done
python3 -I - <<'PY'
import json, os
j = json.load(open("/opt/cdn-go/agent/install/ownership.json"))
print("phase", j.get("phase"), "files", len(j["files"]), "dirs", len(j["directories"]))
for p, r in sorted(j["files"].items()):
    s = os.lstat(p) if os.path.lexists(p) else None
    print("journal", p, "exists" if s else "gone", "" if not s else "inode=%s uid=%d mode=%o" % ("same" if s.st_ino == r.get("inode") else "changed", s.st_uid, s.st_mode & 0o7777))
PY
echo DONE
