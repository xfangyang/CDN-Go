#!/bin/sh
# rehearsal (owner approved 2026-12-23): one activation code for license 2, which has no store order.
# Job output is public: the code goes only into a root-only file; only its hash reaches the database.
set -eu
f=/root/rehearsal-activation.txt
[ ! -e $f ] || { echo "file already exists; nothing done"; exit 1; }
umask 077
code=$(openssl rand 15 | base32 | tr -d '=\n')
[ ${#code} -eq 24 ] || { echo "unexpected code length"; exit 1; }
printf '%s\n' "$code" > $f
hash=$(printf '%s' "$code" | sha256sum | cut -d ' ' -f1)
unset code
out=$(docker exec -i cdn-s8-postgres psql -U cdn -d cdn_license -v ON_ERROR_STOP=1 -v hash="$hash" <<'SQL'
INSERT INTO lic_activation_codes(code_hash,purpose,generation,expires_at,license_id,created_at,updated_at)
SELECT :'hash','INITIAL',l.binding_generation+1,now()+interval '24 hours',l.id,now(),now()
FROM lic_licenses l
WHERE l.id=2 AND l.customer_id=2 AND l.status='ACTIVE'
  AND NOT EXISTS (SELECT 1 FROM lic_activation_codes a WHERE a.license_id=l.id AND a.consumed_at IS NULL AND a.revoked_at IS NULL);
SQL
)
echo "$out"
[ "$out" = "INSERT 0 1" ] || { rm -f $f; echo "no code issued"; exit 1; }
ls -l $f | awk '{print $1, $5, $NF}'
echo CODE_DONE
