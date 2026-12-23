# Gauge

macOS 状态栏 & Windows 系统托盘小工具，实时显示 **Claude Code**、**Antigravity**、**Codex** 和 **Gemini 网页版** 的用量与统计。

## 显示内容

- **状态栏 / 托盘**：`✳ 42%  ✦ 5%  ◎ 0%  ✧ 12次`
  - `✳` Claude Code、`✦` Antigravity、`◎` Codex、`✧` Gemini 网页版，各自独立着色（≥70% 变橙、≥90% 变红），周额度 ≥75% 时追加 `⚠Wxx%`
  - 支持 4 种显示模式：已用百分比、剩余百分比、已用 + 重置倒计时、进度条
  - 可在「启用的服务」中按需开关任意来源
- **详情面板 / 下拉菜单**：
  - **Claude Code**：5 小时窗口、每周额度（全部模型 + 按模型细分）、额外用量、本机今日/近 7 天 token 与 API 折算费用统计
  - **Antigravity**：按模型分组（如 Gemini Models / Claude and GPT models）显示 5 小时窗口与每周额度及重置时间，以及本机今日/近 7 天按模型 token/费用统计
  - **Codex**：按套餐限额窗口（5 小时 / 每周 / 附加限额 / Credits）显示用量与重置时间，以及本机今日/近 7 天按模型 token/费用统计
  - **Gemini 网页版**：通过配套浏览器插件统计 `gemini.google.com` 的对话次数、按中英文估算的 Token 与 API 折算费用、按模型分布及限流提示，自动同步到桌面端
  - 立即刷新、打开用量页（Claude / Codex / Gemini 网页版）、用量提醒（80% / 95% / 重置）、开机自启、退出

每 5 分钟自动刷新；打开菜单时若数据超过 2 分钟也会刷新。
遇到接口限流（429）时会按 `retry-after` 自动退避并继续显示旧数据。

## 原理

- **Claude Code**：macOS 通过 `/usr/bin/security` 读取钥匙串（`Claude Code-credentials`），Windows 读取 `%USERPROFILE%\.claude\.credentials.json`，调用 `https://api.anthropic.com/api/oauth/usage`；本机统计增量扫描 `~/.claude/projects/**/*.jsonl`。
- **Antigravity**：后台调用本地 `agy usage --json` 获取账户配额；本机统计增量扫描 `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl`。
- **Codex**：读取 `~/.codex/auth.json` 中的 OAuth token，调用 `https://chatgpt.com/backend-api/wham/usage`；本机统计增量扫描 `~/.codex/sessions/**/*.jsonl`。
- **Gemini 网页版**：Google 官方未提供 `gemini.google.com` 的配额百分比 API。配套的 Chrome/Edge 插件（`gemini-web-extension/`）在本地监听 `gemini.google.com` 的对话生成请求，估算输入/输出 Token 与识别当前模型，通过本机 `http://127.0.0.1:47321/api/gemini-web/sync` 同步给桌面端，并持久化到 `~/.gauge/gemini-web.jsonl`。

所有凭证与统计数据仅在本机使用，不上传任何第三方服务器。

## 费用估算

按 [Anthropic](https://platform.claude.com/docs/en/about-claude/pricing)、[OpenAI](https://developers.openai.com/api/docs/pricing) 和 [Google](https://ai.google.dev/gemini-api/docs/pricing) 的标准文本 API 价格折算美元（2026-12-23 核对）。费用用于比较使用量，不代表订阅扣款。未计算加速、批处理、工具、音视频或缓存存储费用。

- 每次请求按输入、输出、缓存写入和读取分别计算。长上下文阈值包含缓存输入。Codex 日志仅提供写入总量时按默认 30 分钟写入价计算。
- 已纳入 Claude Fable / Mythos 5.2、Opus / Sonnet 5.6、GPT-5.6 系列、Gemini Helium 和 3.8 / 3.6 Flash 等。Gemini 3.8 / 3.6 Flash 于 2027-01-01 调价，Gemini 4 于 2027-01-12 调整缓存写入价，以记录的 UTC 时间为准。
- 金额后的 `+` 表示有未计价记录，Token 仍计入统计。Gemini 网页只显示「快速」「思考」等模式、无法确认型号时记为 `gemini-web`。
- 桌面端共用 [pricing.json](windows/internal/usage/pricing.json)，单位是美元 / 百万 Token。更新后运行 `node scripts/sync-pricing.js` 同步插件，再运行 `bash tests/pricing.sh` 验证并重新构建。更新插件后在扩展管理页重新加载，并刷新已打开的 Gemini 标签页。

## 构建 & 运行

### macOS 版

```sh
./build.sh          # swiftc 编译，无需 Xcode 工程
open Gauge.app
```

### Windows 版（Go 零依赖单文件 `.exe`）

- 构建后的产物位于 `windows/dist/Gauge.exe`，拷贝到 Windows 双击即可在系统托盘运行（无需安装任何运行环境）：
  - 左键/右键托盘图标打开原生菜单，双击或点「打开详情面板」可在浏览器查看实时仪表盘（`http://127.0.0.1:47321/`）。
  - 托盘图标颜色随最高用量自动切换（正常蓝 / ≥70% 橙 / ≥90% 红），支持 Windows 托盘气泡提醒与开机自启（注册表 `HKCU\...\Run`）。
- 自行构建：
  - macOS/Linux 交叉编译：`./windows/build.sh`
  - Windows PowerShell 编译：`.\windows\build.ps1`

### Gemini 网页版浏览器插件（Chrome / Edge，可选，默认关闭）

1. 打开 `chrome://extensions`（或 `edge://extensions`），开启右上角「开发者模式」。
2. 点击「加载已解压的扩展程序」，选择本仓库的 `gemini-web-extension/` 目录。
3. 在 Gauge 的设置 →「启用的服务」中开启 **Gemini 网页版**。
4. 打开 `https://gemini.google.com/` 正常对话，插件会自动估算 Token 并同步到正在运行的 macOS 或 Windows 桌面端；点击插件图标也可直接查看今日与近 7 天统计。

## 注意事项

- token 过期后由各自 CLI 刷新；如果菜单提示「凭证已过期」，打开一次对应的 Claude Code / Codex / Antigravity 即可恢复。
- 想开机自启：在 macOS 点设置里的「登录时启动」，在 Windows 右键托盘勾选「开机自启动」。
- **首次打开未签名应用提示**：
  - **macOS**：直接下载的 `Gauge.app` 使用 ad-hoc 签名，若遇到「无法验证开发者 / 已损坏」提示，在终端执行 `xattr -cr Gauge.app` 后再打开即可。
  - **Windows**：直接下载的 `Gauge.exe` 若触发 SmartScreen 提示，点「更多信息」→「仍要运行」即可，或自行运行 `.\windows\build.ps1` 从源码编译。

## License

[MIT](LICENSE)
