# 节点运行包与 M0-09 验证

交付目标固定为 Linux amd64，glibc 最低为 2.28。本机 arm64 也必须通过 Docker 的 `linux/amd64` 平台构建及运行矩阵；不把模拟结果用于性能结论。

## 命令

```sh
make edge-check
make edge-build
make check
make check-full
```

- `edge-check`：仅在仓库的 `edge/.work/tools` 安装锁定的原生 LuaJIT、LuaRocks、busted、luacheck；检查语法、Lua 单测、缓存与源码校验失败回归，不编译 NGINX。
- `edge-build`：在固定 AlmaLinux 8.10 镜像内校验源码签名和 RPM 签名，再编译。输入和产物 SHA256 都匹配才使用缓存。
- `check`：保留全部后端、生成、前端和浏览器门禁；edge 输入变化才重跑 Lua 检查。有运行包缓存时进行单系统 FFI/JA3 回归，缺缓存明确报告“未运行（需 make check-full）”。不构建 OpenResty、不执行六系统矩阵或 ES。
- `check-full`：运行日常门禁，再构建或复用运行包，在六个固定 amd64 系统镜像中测试。U-006 已确认：M0-09 阶段 ES/Filebeat 报告“未运行（M0-10 接入）”，最终结论限定为“M0-09 范围全部通过”；M0-10 起必须纳入 ES 验证。

宿主机需 Python **3.10+**、Docker/Buildx、Go 及既有前端工具。原生 Lua 测试工具首次安装还需 C 编译器、make、tar、unzip；macOS 使用 Command Line Tools，Linux CI 使用其系统构建工具。宿主机 Python 只编排下载、散列、Docker 和测试工具；交付 C 二进制全部在固定容器编译。M0-12 汇总工具版本及验证环境。

## 固定输入与输出

- `deps.lock.json` / `sources.sha256`：五个源码归档、签名、签名公钥完整指纹。
- `images.lock.json`：构建镜像与第 15.1 节六系统的 amd64 子清单摘要。
- `build/rpms.lock.json`：离线构建工具 RPM 的精确文件、来源与散列；安装还须通过 AlmaLinux 包签名检查。
- `bundled-components.lock.json`：OpenResty 包内 45 个源码组件及 `pod` 文档子树的版本、文件数及源码树散列。
- `test/rocks.lock`：原生 Lua 测试工具及递归依赖的精确版本和散列；不修改全局 Lua 环境。

运行包位于 `dist/edge/cdn-openresty-<VERSION>-linux-amd64.tar.gz`，配套 `SHA256SUMS`、`cache.json`。独立 C 对照程序在 `dist/edge/tools/injection-oracle`，不放入运行包。下载、构建、测试缓存均不提交。

包内包括 NGINX、静态链接的 LuaJIT/OpenSSL/PCRE2/zlib、libinjection 共享库、Lua 模块、版本/构建清单及第三方许可。HTTP Basic Auth 模块未启用，避免要求客户系统提供 `libcrypt.so.1`；本任务未实现该功能。OpenResty 的绝对 LuaJIT RPATH 已去除，集成测试解包到与构建前缀不同的路径运行。

最终链接阶段为 NGINX 和 LuaJIT 指定 `-static-libgcc`，避免依赖客户系统的 `libgcc_s.so.1`；保留对应 GCC 运行库例外及原始许可，链接参数记录在包内 `final-link.txt`。

许可证材料保存在 `licenses/`，打包时从各组件原始 LICENSE/COPYING/COPYRIGHT 或含许可的 README 复制，生成 `licenses/manifest.json`。详见决策 0005。

## 验证边界

真实 Linux NGINX 验证包括配置检查、HTTP、TLS 1.2/1.3 与会话恢复、C/Lua FFI 对照、独立 Go 字节解析器与 JA3 原文/MD5 对照、GREASE/未知扩展/长 cipher 列表/分片/畸形长度、worker reload 后重新测试和优雅退出。

`test/probe.conf` 仅用于临时容器，测试端口绑定宿主回环地址，证书/私钥运行时生成，测试结束删除。探针不用于生产部署。六系统容器证明用户态 ABI 兼容性，systemd 和完整安装生命周期仍由 M9 在干净虚拟机验证。

检查可复现构建时保留首份 `SHA256SUMS`，执行 `python3 edge/build/runtime.py --rebuild`（禁用构建层缓存）后比较第二份。校验失败直接停止，不自动覆盖源码期望散列或更换版本。
