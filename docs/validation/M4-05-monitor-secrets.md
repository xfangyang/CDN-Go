# M4-05 MonitorPoint 凭据库存与轮换

日期：2026-11-02。该项由主任务在程序冻结后追加委托，只新增一个闭合资源范围；没有改变通用密钥算法、事务/CAS、Redis 第 7 scope 或任何已有 AAD。

生产变更仅为 `secret_rotation_repo.go` 的 `masterSecretScopes` 末尾增加 `monitor_point / cdn_monitor_point.credential_ciphertext`。AAD 为 `'master:monitor-point:' || CAST(id AS text) || ':credential'`，测试逐行核对 `monitorproto.CredentialAAD(id)`，包括超过 JavaScript 精度范围的大 ID。既有 `ValidateStoredSecrets` 启动遍历和轮换批次自然覆盖该字段，`IS NOT NULL` 保持未注册 nullable 行为空，软删除历史不被排除。`master_secret_store.go` 只含通知渠道辅助函数，无需修改。

直接旧调用方 `dns_safety_test.go` 原先把库存末项偶然当作 DNS；已改为按 `name == dns_account` 查找，保留找不到失败、记录数量和精确 DNS AAD 断言。既有 scope 顺序/编号未移动。

已运行命令（无本机包装器）：

```sh
GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache go -C backend test -race -count=1 -v ./app/admin/service/internal/data -run '^(TestM208.*|TestM301NodeAgentIdentityAndKeyRotation_U030|TestM302NodeTaskResultsRotateAndRejectTransplantation|TestM303SHAKeyRotationResumesAndRejectsCorruption|TestM307ESKeySecretsParticipateInRotationAndAAD|TestM402ReadOnlyAndSecretRotation|TestM405MonitorSecret.*)$'
GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache go -C backend test -race -count=1 -v ./app/admin/service/internal/biz -run 'TestM208ReencryptBusinessBoundariesAndMetadataOnlyErrors'
GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache go -C backend test -race -count=1 ./pkg/crypto
```

三项退出 0。data 实际命中 13 个顶层用例，包括 TOTP/通知/设置/授权/outbox/Redis、Agent、节点任务、配置、ES Key、DNS 的既有直接用例，以及 3 个新增 MonitorPoint 用例/6 个坏例。日志分别为 `dist/validation/M4-05/monitor-secret-tests-final.log`、`monitor-secret-biz.log`、`monitor-secret-crypto.log`。首次 data 编译被同期尚未完成的监控仓储草稿阻止、未命中应用测试，原日志 `monitor-secret-tests.log` 保留；核心修复编译后才得到上述通过结果。

新增断言覆盖：

- nullable 未注册点不产生假凭据；已禁用/软删除点的历史凭据仍纳入启动校验和轮换，状态/revision/凭据哈希保持。
- 单批一行中断后重新构造仓储，从持久 scope/cursor 续跑；两钥完成并验证后，仅新钥可重启读取；完成后的显式审计也覆盖后来插入的旧钥记录。
- 明文、未知 key ID、错误 point ID AAD、Node namespace 密文、损坏密文及缺失 keyring 均拒绝，错误只有 scope/id 元数据，不输出密文或明文，也不猜测/改写坏记录。
- 同批后续坏行使前一行重加密与 cursor 一并回滚。

真实 PostgreSQL 专属测试 `TestM405PostgresMonitorSecretRotationAndCAS`（`integration && m405_review`）已在主任务提供的 fresh、迁移至 21 的独立库通过，退出 0，日志为 `dist/validation/M4-05/monitor-secret-postgres.log`。通过 `CDN_M405_SECRET_POSTGRES_DSN_FILE` 传入 `0600` 原始 URI 文本，只接受 `127.0.0.1` 和数据库名前缀 `cdn_go_m405_secret`；测试不启动服务、不迁移、不 truncate/reset、不使用旧通过组。它验证上述重启/nullable/删除历史，并用第二连接真实改凭据证明 CAS 不覆盖并发新值、失败批次进度不推进。该库成功数据已保留；创建型用例要求空库，不用于后续复用检查。

```sh
CDN_M405_SECRET_POSTGRES_DSN_FILE="$M405_FINAL/secret-postgres-dsn.txt" GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache go -C backend test -race -count=1 -tags=integration,m405_review -v ./app/admin/service/internal/data -run '^TestM405PostgresMonitorSecretRotationAndCAS$'
GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache go -C backend vet ./app/admin/service/internal/data
# 在 backend 目录运行，包含已有 integration 调用方，避免将其 helper 误判为未使用。
GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache GOLANGCI_LINT_CACHE=/private/tmp/cdn-go-m405-monitor-lint-cache ../bin/golangci-lint run --build-tags=integration,m405_review --timeout=6m --config .golangci.yml ./app/admin/service/internal/data
```

data 全包 `go vet` 退出 0；最终含 integration 调用方的 golangci-lint 为 `0 issues`，日志为 `monitor-secret-vet.log`、`monitor-secret-lint-final.log`。初次不带 integration 的 lint 将旧并发注册测试 helper 误判未使用，并指出两处同期监控设置仓储的布尔简化；旧日志保留。收尾曾遇核心正在添加的通知测试未用 import，未命中测试，另存 `monitor-secret-lint-core-draft.log`；收到核心完成编译通知后才重跑，得到上述最终 `0 issues`。

主任务同卷停启后的复验入口为 `TestM405RetainedMonitorSecrets`，使用相同的 DSN 文件。入口只创建 `ReadOnly: true`、`RepeatableRead` 事务，并核对 PostgreSQL 的 `transaction_read_only=on`；仅执行查询、解密明确假值和只读提交，不调用 Ent 建表/种子、轮换用例、仓储写方法或迁移。它断言保留的 5 个点（其中 1 个软删除禁用、1 个 NULL）、4 个新钥密文、CAS 产生的新值，以及失败前的 scope/cursor/计数/状态均未推进。测试源码随最终候选编译，日志为 `monitor-secrets-reader-build.log`；**该只读复验尚未执行，由主任务在最终同卷停启后单独运行**。

```sh
GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache go -C backend test -c -tags=integration,m405_review -o ../dist/validation/M4-05/monitor-secrets-reader.test ./app/admin/service/internal/data
CDN_M405_SECRET_POSTGRES_DSN_FILE="$M405_FINAL/secret-postgres-dsn.txt" GOCACHE=/private/tmp/cdn-go-m405-monitor-build-cache go -C backend test -count=1 -tags=integration,m405_review -v ./app/admin/service/internal/data -run '^TestM405RetainedMonitorSecrets$'
```

没有修改生成代码、Node/其他秘密用途、共享许可豁免或算法。整体后端编译、静态与候选检查由主任务统一覆盖；不据此触发或冒称全仓门禁。
