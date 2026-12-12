# 节点交付入口（M3-10 本地候选）

当前未完成双真实 VM 验收，不能视为正式交付。安装/修复/卸载契约、信任顺序和未完成项见 [node-install](../../docs/specs/node-install.md)，当前结果见 [本地验证](../../docs/validation/M3-10-local.md)。

源文件为 `install.py`、三个 `.service` 与 `cdn-go.logrotate`；`generate.py` 生成自包含 shell 入口和主控内嵌副本，不要手工修改生成文件。

```bash
python3 deploy/node/generate.py
sh scripts/check-node-install.sh --fixtures
```

首次安装的原始令牌只通过 `CDN_AGENT_INSTALL_TOKEN` 环境变量注入。安装器没有绕过系统/签名/TLS 检查的开关，也不从未可信来源取得销售方公钥。

U-053 扩大的是目标发行版家族与实际能力准入。EL8 等系统的默认 Python/OpenSSL 可能不具备所需能力，须先由运维准备合适的独立工具；安装器报出缺项，不替换宿主共享库。新增家族当前均没有真实 systemd VM 认证，授权中心/主控原生包支持另按 M9 的分组件矩阵完成。
