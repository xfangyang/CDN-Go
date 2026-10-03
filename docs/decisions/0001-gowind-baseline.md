# 0001 GoWind 底座基线

日期：2026-10-03。状态：已采纳。

## 背景

总体规格决策 D1 选用 GoWind Admin 作为主控和授权中心的底座。需要固定所用的上游版本，便于以后比对上游的安全修复。

## 结论

- 上游仓库：<https://github.com/tx7do/go-wind-admin>
- 提交号：`39e5b244ea51c04cd20b089529b173776398676d`（2026-10-02，`feat(frontend,react,ele): 全局搜索面板三端统一`）
- 许可证：MIT，版权人 Bobo。许可证原文保存在 `third_party/licenses/go-wind-admin-MIT.txt`，任何对外分发的产物都必须附带这份许可证声明。
- 导入方式：本仓库第一个提交是上游该提交的原样拷贝（不含上游的 git 历史）。

## 对上游目录的调整

- 上游 `docs/` 整体移到 `docs/gowind/`。
- 上游根目录的 `AGENTS.md`、`README*.md`、`CHANGELOG.md`、`CONTRIBUTING.md`、`SECURITY.md` 移到 `docs/gowind/`，文件名加 `UPSTREAM_` 前缀。
- 上游 `LICENSE` 移到 `third_party/licenses/go-wind-admin-MIT.txt`。
- 根目录的 `AGENTS.md`、`CLAUDE.md`、`README.md` 改为本项目自己的内容。
- `backend/`、`frontend/`、`scripts/`、`.github/` 暂未改动，裁剪在 M0-02 进行。

## 以后如何跟进上游

不做整体合并。需要上游的某个修复时，用本文记录的提交号与上游新版本比对，手工移植相关改动，并新写一条决策记录说明移植了什么。
