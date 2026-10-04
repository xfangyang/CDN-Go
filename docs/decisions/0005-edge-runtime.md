# 0005：固定 OpenResty 运行包及 ClientHello 验证

- 状态：M0-09 验证通过，2026-10-04。
- 背景：第 10.6、15.1 节要求 glibc 2.28 / Linux x86_64 运行包、libinjection FFI 和完整 JA3。
- 输入：`edge/deps.lock.json`、`edge/images.lock.json`；固定版本与已确认计划一致。四份发布签名及已知源码 SHA-256 已核验成功，记录见 [M0-09 验证报告](../validation/M0-09.md)。

## ClientHello 缺口与处理

已检查固定源码：随包 `ngx.ssl.clienthello` 未公开 legacy_version；cipher Lua 包装器只分配 128 个元素。OpenSSL 3.5.9 的 `tls_collect_extensions()` 不保存未识别扩展到 `pre_proc_exts`，所以其 `SSL_client_hello_get1_extensions_present()` 不能返回完整的原始扩展清单。仅用现有 Lua API 会得到不完整 JA3。

按第 10.6 节采用固定版本的最小只读桥接补丁：OpenSSL 导出已经保存的原始 extensions 字节，ngx_lua 在 ClientHello 阶段读取 legacy_version、完整 ciphers 和原始 extensions，Lua 立即复制并进行边界检查。没有从 Lua 推测 NGINX 或 OpenSSL 私有结构，不改握手解析、认证和加密行为。补丁零模糊应用并计入构建输入散列；通过独立 Go 原始报文解析与真实 TLS 对照验证，特别包含未知扩展、GREASE、超过 128 项的 cipher 列表和线序。

不引入第三方 JA3 NGINX 模块；完整 WAF/CC 在后续里程碑实现。

## 许可证

固定 libinjection v4.0.0（提交 `211782219663f889f471650150df12b623c5766e`）的 COPYING 为 BSD-3-Clause。自有 FFI 绑定只使用公开头文件 ABI；随源代码和运行包附带 `edge/licenses/libinjection-BSD-3-Clause.txt`，保留版权、条款及免责声明，不使用作者名作背书。依据：[该提交的许可文件](https://github.com/libinjection/libinjection/blob/v4.0.0/COPYING)。

OpenSSL 为 Apache-2.0；PCRE2 10.49 为 BSD-3-Clause WITH PCRE2-exception，其中单独随附的 SLJIT 为 BSD-2-Clause；zlib 为 Zlib 许可；LuaJIT 为 MIT 许可。所编译的 NGINX/OpenResty 及随包模块的原始 LICENSE/COPYING/COPYRIGHT 或含完整许可的 README 随包逐项复制，按稳定顺序生成清单，不以本项目许可覆盖第三方许可。实际 libinjection C 头文件与 SQLi 源文件的 BSD 标记和根 COPYING 一致，未引入第三方规则集。

GCC 8.5.0 的运行库随最终程序静态链接，许可为 GPL-3.0-or-later WITH GCC-exception-3.1；保留固定 RPM 中 `/usr/share/licenses/libgcc/` 的原始许可文件到包内 `licenses/libgcc/`。使用未修改的 GCC 编译独立 C/Lua 组件，适用其运行库例外，不把 GCC 编译器本体放入运行包。依据：[GCC 链接选项](https://gcc.gnu.org/onlinedocs/gcc/Link-Options.html)、[运行库例外](https://www.gnu.org/licenses/gcc-exception-3.1.html)，并已读取实际镜像内 COPYING.RUNTIME 核对。

libinjection 的已签名 tag 对象为 `7a8c4b67ddd0df7ed629b0336d92a86c5b3e1ef5`，指向上述固定 commit；[GitHub tag 验证接口](https://api.github.com/repos/libinjection/libinjection/git/tags/7a8c4b67ddd0df7ed629b0336d92a86c5b3e1ef5) 返回 `verified: true, reason: valid`，记录保存在 `edge/licenses/libinjection-tag-verification.json`。这是 GitHub 对 tag 签名的验证结果，不冒称 codeload 归档有独立 PGP 签名；归档使用另外固定的 SHA256。

## 构建修正

- zlib 1.3.2 初始 Makefile 的 `distclean` 用字面量 `make` 调用下一级，GNU make 不将该命令视为递归 make，子进程继承的 jobserver 参数指向已关闭的文件描述符。改为 `$(MAKE)`，并修正 Makefile.in 重新生成该规则的模板；不改变 zlib 版本、压缩行为或并行度。补丁固定、零模糊应用。
- LuaJIT 静态链接时，OpenResty configure 仍默认加入构建前缀下的绝对 RPATH。去除该项，避免运行时搜索构建路径。
- 构建只安装锁定并验证签名的 82 个 RPM；OpenSSL 所需的 Perl Time::Piece 与 configure 所需的 diffutils 明确列入，不依赖构建机偶然已有的工具。
- `bundle/pod` 是 NGINX 文档子树，许可证收集保留其中的版权说明及所引用的 NGINX LICENSE；没有将它误记为第 46 个源码库。编译和许可证/ELF 审计分层，打包检查变化无需重复 C 编译；`bin/openresty` 改用包内相对链接，随解包路径迁移。
- ELF 审计发现 LuaJIT 的异常展开使 NGINX 依赖 `libgcc_s.so.1`。最终链接阶段对 NGINX 与 LuaJIT 使用 `-static-libgcc`，保留原有异常展开机制，避免要求客户另装 GCC 运行库；最终链接参数另存包内 `final-link.txt`。没有放宽动态依赖审计。
- 两次干净 C 编译后的对象内容和运行时 ELF 全部相同，但 LuaJIT 的静态 `ar` 归档保存了实际编译时间，造成外层包 SHA256 不同。打包阶段按原对象顺序以 GNU `ar rcsD` 重建内部归档，统一其成员元数据；两次独立编译产物经同一归档步骤后完整包 SHA256 一致，不改对象内容。

## 验收边界

六系统容器验证用户态 ABI 和真实 NGINX 行为；systemd 与完整安装生命周期留给 M9。日常门禁按项目所有者确认仅做必要 Lua 检查；完整门禁才编译运行包并运行六系统矩阵。没有运行包缓存时，日常门禁明确报告未运行。构建输入相同才复用产物，缓存同时核对产物 SHA-256。
