# M4-05 监控结果 ES 投影与主控权限

`cdn-monitor-result` 保存独立监控点结果的不可变投影。PG 先提交原始结果及可靠投影任务，执行时先将具体 backing index 固定到该结果的 `es_index`，重试一直使用同一索引和 PG 结果 ID；原索引不可用时明确失败，不改投新索引。严格模板以字符串 keyword 保存 ID/版本，日期保留纳秒，没有删除阶段或未经配置的保留初值。

## 固定索引的不可变写入

锁定 ES 9.5.4 不允许向 data stream 的 backing index 直接执行 append-only create/index。此链路使用标准 Bulk Update：`upsert` 为完整事实，`scripted_upsert:false`，固定 Painless 脚本只设置 `ctx.op = 'noop'`，没有 `doc`、修改字段或删除分支。不存在时插入 upsert；已存在时执行 noop，不替换原 source。该行为依据 [Update API](https://www.elastic.co/docs/api/doc/elasticsearch/operation/operation-update) 和 [Bulk API](https://www.elastic.co/docs/api/doc/elasticsearch/operation/operation-bulk)，并在本轮锁定实例验证，不代表其他未测试 ES 版本已认证。

只接受 201 created、200 noop，或并发首次写的 409 version_conflict_engine_exception；三者随后均须精确 GET 原 index、ID 和完整 source 一致才成功。不同 body 的同 ID 请求明确冲突，不能把 noop/409 当作成功。GET 使用实时读，不强制 search refresh 或增加 maintenance 权限；最终计数检查只读等待自然刷新。rollover 后仍使用旧 backing index，不能制造第二份历史。

## 主控专用账户的补充角色

Elasticsearch 分别核验逻辑数据流和隐藏 backing index 权限。仅有 `cdn-*` 角色不足以完成固定索引链路；[补充角色](../../deploy/master/es-monitor-projection-role.json) 为：

```json
{
  "cluster": [],
  "indices": [{
    "names": [".ds-cdn-monitor-result-*"],
    "privileges": ["index", "read", "view_index_metadata"],
    "allow_restricted_indices": false
  }]
}
```

部署管理员仅给既有主控专用账户附加此角色；其原逻辑流/模板/ILM 权限仍由既有角色提供。补充文件不增加集群权限，不授予隐藏索引的 delete API、create_index、maintenance、manage 或其他隐藏流权限。`index` 是 Update API 所需权限，允许更新接口及脚本，不能声称账户级 ACL 绝对阻止内容修改或脚本删除；本条应用路径的固定 noop 脚本、精确 upsert 与全文回读共同保证不可变事实，见 [Elastic 权限定义](https://www.elastic.co/docs/reference/elasticsearch/security-privileges)。程序没有 ES 管理员凭据，权限不足时保留原 PG 意图并可靠重试，不跳过回读。

监控点只与主控通信，不获得 ES 账户或 API Key。节点/Filebeat 的权限保持既定三个精确流的 create_doc 及已批准的集群 monitor，不附加此主控角色。数据清理仍由后续任务按确认规则交付。

## 本轮本地证据

专属 TLS ES 9.5.4 使用 TEST ONLY CA 和账户 m405_master。初始真实权限检查证明原角色对隐藏 backing index 无权限，文档数为 0；补充 create_doc 后实际写入仍被 backing append 限制拒绝。失败任务、PG 结果和固定 es_index 全部保留。随后只将该专用角色升级为上述范围，原账户、口令及私有元数据不变，没有重播种 PG 或清空流。

`scripts/tests/m405_monitor_es.py repair-access` 只接受同 runId 容器/卷、同一已知角色/账户，拒绝额外 cluster/application/global/remote/run-as 权限、文档过滤或受限索引授权；实际正负断言核对 monitor backing 的所需权限及其他隐藏索引拒绝。精确角色修复记录为私有组内 es/role-repair.json，公开摘要日志为 dist/validation/M4-05/es-role-upsert-repair-final.log。

`TestM405MonitorImmutableESProjection` 使用原有已提交 PG 结果 ID 1，只读 PG，未新增伪造结果。实际验证重复 noop、不同 body 拒绝、四个并发重试、一次真实 rollover 后仍访问旧索引；source、version、sequence 和 primary term 均不变。通过日志为 es-immutable-live-final.log，成功标记 es/immutable-projection-success.json 阻止重放通过场景。`TestM405MonitorOriginalIndexFirstWriteAfterRollover` 随后用第二条合法 pending 结果证明：PG 已固定旧索引、首次 ES 成功写入发生于 rollover 之后，仍只创建旧索引中的原事实，新 write index 无副本；通过日志为 es-original-index-first-write-final.log。原 MONITOR_PROJECT 仍由可靠任务按原时间重试；最终全部事实/任务完成、PG/ES 逐项全文和同卷复用另见 [总验证](../validation/M4-05.md)，不以单条证明替代全量读回。

## 测试 TLS 续期与复用

ES 测试叶证书 7 天，CA 365 天。保留组 renew-trust 先确认 ES 停止，保留原 CA、CA key、叶 key、SAN 和账户，只为原叶 key 续签。专属无网络、只读根文件系统的 UID 1000 短进程只挂载本轮证书卷，原子替换叶证书并核对 CA/key 摘要与读回；不挂数据卷，不重新建用户、角色或索引。

总 runtime 的 renew-trust 同时调用此步骤及 master/license/probe 的同身份续期；从原卷启动后继续严格 TLS 和只读复验，不运行 prepare、迁移、播种或已通过效果场景。实际续期结果在最终停启检查登记。
