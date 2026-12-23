# Gauge

Track **Claude Code**, **Antigravity**, and **Codex** from the macOS menu bar or Windows system tray. See how much of each quota you have used, when it resets, and which models account for your local token usage. An optional Chrome or Edge extension adds **Gemini web** activity.

**Gauge has no account or sign-in screen.** If your coding agents are already signed in under the same OS user, Gauge can usually read their usage as soon as it starts. The desktop and extension interfaces are currently in Chinese.

## Getting started

Run the build commands from the repository root. If you already have a built app, open `Gauge.app` on macOS or double-click `Gauge.exe` on Windows.

### macOS

Use macOS 13 or later with the Swift compiler and macOS SDK installed. The build script creates an ad hoc signed app for your Mac.

```sh
bash ./build.sh
open Gauge.app
```

Look for the usage indicators in the menu bar. Click them to open the details panel. macOS may ask for permission to show notifications or access the Claude Code entry in Keychain.

### Windows x64

To build with Go 1.22 or later, run these commands in PowerShell.

```powershell
.\windows\build.ps1
.\windows\dist\Gauge.exe
```

To cross-compile the Windows executable from macOS or Linux, run `bash ./windows/build.sh`. Copy `windows/dist/Gauge.exe` to the Windows machine. The single executable includes the price catalog and runs without a separate Go installation.

Click the tray icon to open the menu. Double-click it to open the [local dashboard](http://127.0.0.1:47321/) in your browser. Gauge must be running for this page to load.

## Reading the indicators

Choose a display mode in the menu to see the percentage used, percentage remaining, time until reset alongside usage, or a progress bar.

- **macOS** shows each service separately. In `✳ 42% ⚠W78%`, Claude Code has used 42% of its current window and 78% of its weekly quota. The weekly warning appears at 75%.
- **Windows** uses a single tray icon. It turns orange at 70% usage and red at 90%. Open the menu for individual services.

## How usage is collected

Claude Code, Antigravity, and Codex are enabled by default. Turn off any services you do not use in the settings panel or tray menu.

| Service | Account usage | Local activity |
| --- | --- | --- |
| ✳ Claude Code | Five-hour and weekly limits, per-model limits and extra usage when available. Gauge reads the `Claude Code-credentials` Keychain entry on macOS or checks `%USERPROFILE%\.claude\.credentials.json` first on Windows. | `~/.claude/projects/` |
| ✦ Antigravity | Five-hour and weekly limits by model group, reported by `agy usage --json`. Gauge needs access to the signed-in `agy` CLI. | `~/.gemini/antigravity-cli/brain/` and `~/.gemini/antigravity/brain/` |
| ◎ Codex | Plan limits, additional limits and credits when available. Gauge reads the OAuth login in `~/.codex/auth.json`. | `~/.codex/sessions/` and `~/.codex/archived_sessions/` |
| ✧ Gemini web | The optional extension counts requests and detects rate limits. It cannot show a percentage of your account quota. | `~/.gauge/gemini-web.jsonl` |

Here, `~` means the current user's home directory. On Windows, that is normally `%USERPROFILE%`.

Account limits can reflect activity across devices. Token counts and cost estimates cover **today** and **the last seven days** on this computer. Gauge reads local session logs separately, so you can still see activity when an account quota is unavailable.

Gauge refreshes roughly every five minutes. You can refresh manually, enable launch at login, and receive alerts at 80%, 95%, and quota resets. When a provider rate-limits a request, Gauge waits before retrying and keeps the last successful reading.

### If a signed-in agent shows no quota

- **Claude Code or Codex** — Open the agent under the same OS user, confirm its account session is active, then refresh Gauge. The agent handles expired credentials. An API key alone does not provide the OAuth session used for account quotas.
- **Custom directories, WSL, or containers** — Gauge looks in the desktop user's standard home directory. Credentials and logs stored only in another environment may be invisible to it.
- **Antigravity** — Run `agy usage --json` under the same user. If that fails, check the CLI installation and sign-in. The desktop app must also be able to find the executable.

## Optional Gemini web extension

Gemini web tracking is off by default. It uses the browser profile where you use Gemini, independently of your coding agent accounts.

1. Open `chrome://extensions` or `edge://extensions` and enable **Developer mode**.
2. Choose **Load unpacked** and select the [gemini-web-extension](gemini-web-extension/) directory.
3. Enable **Gemini web** in Gauge and reload any open [Gemini](https://gemini.google.com/) tabs.
4. Send a message. Click the extension icon to check the estimated token counts and desktop connection.

The extension estimates tokens from prompt and response text in the browser. It sends event IDs, timestamps, model labels, token counts, rate-limit flags and the source site to Gauge over `127.0.0.1:47321`. These events contain no prompt or response text. Both desktop builds listen on that local address, so run only one copy of Gauge at a time.

Gauge contacts Anthropic and OpenAI directly for account usage and runs the local Antigravity CLI. It has no separate cloud service for collecting your session logs.

## Reading cost estimates

Dollar amounts estimate what the recorded tokens would cost at standard text API rates. Your subscription bill can differ. Gauge excludes speed and batch adjustments, tool fees, audio, video and cache storage.

- Input, output, cache reads and cache writes are priced separately. Cached input counts toward long-context thresholds. When Codex reports only a total for cache writes, Gauge uses the default 30-minute write rate where applicable.
- A trailing **`+`** means some records have no known price. For example, `$3.42+` means the priced records total $3.42. All recorded tokens still count. If Gemini shows only a mode such as *Fast* or *Thinking*, the extension records `gemini-web` without guessing a model.
- The catalog includes Claude Fable and Mythos 5.2, Opus and Sonnet 5.6, the GPT-5.6 family, Gemini Helium, and Gemini 3.8 and 3.6 Flash. Gauge uses each event's UTC timestamp for the January 1, 2027 Flash price change and the January 12, 2027 Gemini 4 cache-write change.

The [shared price catalog](windows/internal/usage/pricing.json) uses USD per million tokens. Rates were checked on December 23, 2026 against the pricing pages for [Anthropic](https://platform.claude.com/docs/en/about-claude/pricing), [OpenAI](https://developers.openai.com/api/docs/pricing), and [Google](https://ai.google.dev/gemini-api/docs/pricing).

### Updating prices and running tests

After editing the catalog, regenerate the extension's Gemini prices and run the checks from the repository root. The script uses Node.js and Go, and also runs the Swift pricing tests on macOS.

```sh
node scripts/sync-pricing.js
bash tests/pricing.sh
```

Rebuild the desktop app, reload the extension from the browser's extensions page, and refresh open Gemini tabs.

## License

[MIT](LICENSE)
