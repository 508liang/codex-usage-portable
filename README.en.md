# Codex Usage Portable

A customized, local Codex usage dashboard for Windows x64. Double-click the single executable to launch it in your browser.

**[Download the portable EXE](https://github.com/508liang/codex-usage-portable/releases/latest/download/Codex-Usage-Portable-x64.exe)** · [Releases](https://github.com/508liang/codex-usage-portable/releases) · [简体中文](README.md)

## What is included

- A single overview for date range totals and day-level model details. See input, output, cache reads, cache hit rate, and estimated cost.
- A global cost multiplier saved locally and applied to historical and new priced usage.
- Indexed usage from both `.jsonl` and compressed `.jsonl.zst` logs, with deduplication and diagnostics under a collapsed data checks section.
- A single Windows x64 executable that starts a local service and opens the dashboard in the default browser.

The first run indexes Codex logs from the current machine. The dashboard listens on loopback. The download is unsigned, so Windows may display an unknown publisher prompt.

Starting with v2.8.5, Software Update reads `update.json` from [this fork's latest release](https://github.com/508liang/codex-usage-portable/releases/latest) first. Normal checks require no GitHub API quota or login. After confirmation the app downloads and verifies the selected EXE. If v2.8.3 or v2.8.4 encounters an API rate limit, retry after the limit resets or close the old portable process in Task Manager and replace it with the latest EXE once.

New model IDs can appear in usage logs before the pricing catalog gains a verified rate. Pricing catalog changes are distributed in new releases.

## Attribution

This repository is a fork of [zJay26/codex-usage](https://github.com/zJay26/codex-usage), based on upstream [v2.8.2](https://github.com/zJay26/codex-usage/releases/tag/v2.8.2) at [5311965](https://github.com/zJay26/codex-usage/commit/5311965ce8a2cb94b58ad2f787234e3545671338). Credit for the original application goes to zJay and the upstream contributors.

The original [MIT license](LICENSE) and copyright notice are included. Dependency licenses are [listed here](internal/web/static/licenses.txt) and embedded in the executable.

See the [source build commands](README.md#从源码构建) in the Chinese README.
