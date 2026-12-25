# Codex Usage 便携定制版

在 Windows 上用浏览器查看本机 Codex 用量。一个 EXE，双击即可启动。

**[下载 Windows x64 便携版](https://github.com/508liang/codex-usage-portable/releases/latest/download/Codex-Usage-Portable-x64.exe)** · [版本记录](https://github.com/508liang/codex-usage-portable/releases) · [English](README.en.md)

## 使用

1. 下载 `Codex-Usage-Portable-x64.exe` 并双击。程序会启动本地服务，并用默认浏览器打开面板。默认地址为 `http://127.0.0.1:43189`。
2. 在「概览」选择今日、7 日、30 日或自定义范围。模型表默认显示区间汇总。点某天的柱子可查看当天明细，再点「返回区间汇总」。
3. 在「定价设置」填入全局费用折扣，例如 `0.7` 表示按七折估算。缓存命中率按缓存读取 Token 除以输入 Token 计算。

目标电脑有 Codex 会话记录时，程序会在首次启动后扫描本机历史。运行无需安装 Go 或使用管理员权限。EXE 为本地编译的未签名版本，Windows 可能提示发布者未知。

后台每 15 秒检查本地会话文件的变化，面板可见时每 5 秒检查数据更新。切换服务商后，若会话日志被改写，面板会核对旧用量并自动补录。无法核对的文件会保留原统计，其他会话继续更新。

## 本版改动

- 概览页内置紧凑 KPI 条与「响应速度与吞吐」面板（近 10 分钟 / 近 1 小时 / 当前区间：短请求延迟、长输出速率、中位/P90、综合 `tok/s`、命中率与每分钟吞吐）。
- 将区间汇总与单日明细合并到概览。按模型查看总量、输入、输出、缓存读取、命中率和估算费用。
- 将导出、扫描和显示设置放入「更多」，把数据检查收进页底。
- 支持持久化的全局费用折扣，适用于已定价模型的历史与新增用量。
- 扫描普通 `.jsonl` 和 Zstandard 压缩的 `.jsonl.zst` 会话日志，并对已有记录去重。
- 提供 Windows x64 单文件便携版。

统计数据和折扣设置保存在当前 Windows 用户的本机数据目录。面板仅监听本机回环地址。价格基于公开 API 费率进行估算，实际扣费请以你的服务商账单为准。[OpenAI API 定价](https://developers.openai.com/api/docs/pricing)

## 来源与许可

本项目从 [zJay26/codex-usage](https://github.com/zJay26/codex-usage) 派生，基于上游 [v2.8.2](https://github.com/zJay26/codex-usage/releases/tag/v2.8.2)（[5311965](https://github.com/zJay26/codex-usage/commit/5311965ce8a2cb94b58ad2f787234e3545671338)）。原有日志解析、用量统计、计价及界面基础来自 zJay 和上游贡献者。

本仓库沿用上游 [MIT 许可](LICENSE)，保留原版权声明。依赖许可见 [开源许可文本](internal/web/static/licenses.txt)，也随 EXE 一同内嵌。

## 从源码构建

在 Windows 上使用 Go 1.26 或更新版本。PowerShell 命令如下。

```powershell
go test ./...
.\scripts\build-portable.ps1 -Version 2.8.10
```

EXE、`SHA256SUMS` 和 `update.json` 生成在 `dist`。

## 更新和新模型

打开面板底部的「软件更新」，点击「检查更新」，发现新版后点「下载并更新」。从 v2.8.5 起，面板优先读取[本仓库最新稳定版](https://github.com/508liang/codex-usage-portable/releases/latest)附带的 `update.json`，正常检查无需 GitHub API 额度或登录。确认后才会下载对应版本的 EXE，核验 SHA-256 并替换当前程序。

v2.8.3 和 v2.8.4 仍通过 GitHub API 检查更新。遇到 HTTP 403 限流时，可等额度恢复后重试。也可一次性[下载新版便携 EXE](https://github.com/508liang/codex-usage-portable/releases/latest/download/Codex-Usage-Portable-x64.exe)，在任务管理器中结束旧便携 EXE 进程，替换原文件后双击启动。仅关闭浏览器标签页会让旧服务继续运行。

面板能从本机日志显示新模型的使用量。价格目录随程序发布，维护时要在 [计价目录](internal/pricing/catalog.go) 补上经核实的费率。更新步骤见[发布说明](docs/optional-updates.md#定制版发布)。
