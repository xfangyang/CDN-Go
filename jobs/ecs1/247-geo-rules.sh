# read only: rules that use country, province, ISP or TLS fingerprint (they start matching once nodes are upgraded)
P='"(country|province|isp|tls_fingerprint|geo\.[a-z_]+)"'
for spec in cdn_waf_rule:matcher_groups cdn_cc_matcher:conditions cdn_acl_rule:conditions; do
  t=${spec%%:*}; c=${spec#*:}
  echo "== $t total / with such a condition"
  docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select count(*), count(*) filter (where $c::text ~ '$P') from $t" 2>&1 | head -5
  docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select id, left($c::text, 200) from $t where $c::text ~ '$P' limit 10" 2>&1 | head -12
done
echo "== geo wording inside waf rules (any field)"
docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At -F ' | ' -c "select library_id, count(*) from cdn_waf_rule r where r::text ~* 'country|province|fingerprint|\misp\M' group by 1 order by 1" 2>&1 | head -10
