# 开发环境：节点公网 IP 变更（产品暂无"改主 IP"入口，U-109）。只改节点主 IP 与线路成员快照，DNS 由主控自己重写。
P="docker exec cdn-s8-postgres psql -U cdn -d cdn_master -At"
OLD=47.236.205.175; NEW=47.84.77.145
$P -c "begin;
update cdn_node set main_ip='$NEW' where main_ip='$OLD';
update cdn_line_member set ip_snapshot='$NEW' where ip_snapshot='$OLD';
commit;"
$P -c "select id,main_ip from cdn_node"
$P -c "select id,ip_snapshot from cdn_line_member"
echo done
