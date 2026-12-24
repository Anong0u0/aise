# aise - AI Session

Name your AI CLI sessions and resume them from a list. Works with Claude Code, Codex, Antigravity CLI and 8 other tools.

[繁體中文](README.zh-TW.md)

![Naming a session in Claude Code, closing it, then opening aise and pressing Enter to continue](docs/aise.webp)

## Features

- Type `aise fix login` in a session to name it
- Press `Enter` to resume it in its original folder
- Marks sessions that asked you something you haven't answered
- Searches names, what you said and the last reply, including unnamed sessions
- Timeline of which session you were in, by day and hour
- The sun and moon show when you last spoke in a session

![Timeline of two weeks of sessions](docs/timeline.png)

## Install

macOS / Linux:

```sh
sudo mkdir -p /usr/local/bin
curl -fsSL https://github.com/Anong0u0/aise/releases/latest/download/aise-$(uname -s)-$(uname -m).tar.gz | sudo tar -xzf - -C /usr/local/bin aise
```

Or with Go: `go install github.com/Anong0u0/aise@latest`

Windows: download `aise-Windows-x86_64.zip` (`aise-Windows-arm64.zip` for ARM64) from [Releases](https://github.com/Anong0u0/aise/releases) and put `aise.exe` on your PATH.

## Usage

### Name a session from inside it

Run this once:

```sh
aise setup
```

Then type `aise <name>` in a session. `aise` alone shows the current name and session ID.

- If Codex asks about a new hook at startup, trust it.
- In Claude Code, Codex, Pi and Oh My Pi the naming command is not sent to the model. In Antigravity CLI it may be, so set private names with `n` in aise.
- Names set with `/rename` in Claude Code or `/name` in Pi are listed too. Names set in aise take precedence.

### In aise

Run `aise` to open the list. It shows only named sessions by default.

| Key | |
|---|---|
| `Enter` | Resume |
| `n` | Name |
| `u` | Include unnamed sessions |
| `/` | Search |
| `Tab` | Timeline |
| `?` | All keys |

### Keep old sessions

Claude Code deletes sessions unused for 30 days by default, including named ones. To keep them longer, add this to `~/.claude/settings.json`:

```json
"cleanupPeriodDays": 365
```

### Adjust the `?` mark

Sessions waiting for your answer are marked `?`. If it gets them wrong, run `aise setup` once, then `/aise-waiting` in Claude Code or Antigravity CLI, `$aise-waiting` in Codex, or `/skill:aise-waiting` in Pi and Oh My Pi. It reads how your recent sessions ended and suggests rules for you to approve.

## Supported tools

| | Name from inside the session | Name in aise and resume | Read, search messages, `?` |
|---|:---:|:---:|:---:|
| Claude Code, Codex, Antigravity CLI, Pi, Oh My Pi | ✓ | ✓ | ✓ |
| Copilot CLI, Qwen Code | | ✓ | ✓ |
| OpenCode, Goose, Grok, Vibe | | ✓ | |

## Uninstall

Before deleting aise, run `aise setup --remove` to remove the hooks and skill it added to other tools.

## License

[MIT](LICENSE). Large titles use [Fusion Pixel Font](https://github.com/TakWolf/fusion-pixel-font), under the [SIL Open Font License](licenses/fusion-pixel/OFL.txt).
