#!/bin/sh
# remove the file job 262 created; confirm the code was consumed (counts only)
rm -f /root/rehearsal-activation.txt && echo "file removed"
docker exec cdn-s8-postgres psql -U cdn -d cdn_license -Atc "select 'consumed='||count(*) filter (where consumed_at is not null)||' open='||count(*) filter (where consumed_at is null and revoked_at is null) from lic_activation_codes where license_id=2"
echo CLEAN_DONE
