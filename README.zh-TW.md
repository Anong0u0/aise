# aise - AI Session

替 AI CLI 的對話命名，之後從清單直接接續。支援 Claude Code、Codex、Antigravity CLI 等 11 種工具。

[English](README.md)

![在 Claude Code 裡替對話命名、關掉，再打開 aise 按 Enter 接回](docs/aise.zh-TW.webp)

## 功能

- 在對話裡輸入 `aise 修登入` 就能命名
- 按 `Enter` 在原本的資料夾接續
- 標出問了你問題、還沒回答的對話
- 搜尋名稱、你說過的話和最後的回覆，沒命名的也找得到
- 作息圖，看每天幾點在忙哪段對話
- 天空的太陽和月亮是最後說話的時間

![兩週對話的作息圖](docs/timeline.zh-TW.png)

## 安裝

macOS / Linux：

```sh
sudo mkdir -p /usr/local/bin
curl -fsSL https://github.com/Anong0u0/aise/releases/latest/download/aise-$(uname -s)-$(uname -m).tar.gz | sudo tar -xzf - -C /usr/local/bin aise
```

也可以用 Go 安裝：`go install github.com/Anong0u0/aise@latest`

Windows：從 [Releases](https://github.com/Anong0u0/aise/releases) 下載 `aise-Windows-x86_64.zip`(ARM64 為 `aise-Windows-arm64.zip`)，把 `aise.exe` 放進 PATH。

## 使用

### 在對話裡命名

先執行一次：

```sh
aise setup
```

之後在對話裡輸入 `aise 名稱`。只輸入 `aise` 會顯示目前的名稱和對話 ID。

- Codex 啟動時若詢問新的 hook，選擇信任。
- Claude Code、Codex、Pi 和 Oh My Pi 的命名指令不會送給模型，Antigravity CLI 的可能會。名稱要保密時，改在 aise 裡按 `n` 命名。
- Claude Code 用 `/rename`、Pi 用 `/name` 取的名稱也會列出，aise 裡取的優先。

### 在 aise 裡操作

執行 `aise` 開啟清單，預設只列命名過的對話。

| 按鍵 | |
|---|---|
| `Enter` | 接續 |
| `n` | 命名 |
| `u` | 列出沒命名的 |
| `/` | 搜尋 |
| `Tab` | 作息圖 |
| `?` | 全部按鍵 |

### 保留舊對話

Claude Code 預設會刪除 30 天沒用的對話，命名過的也會刪。要留久一點，在 `~/.claude/settings.json` 加上：

```json
"cleanupPeriodDays": 365
```

### 調整 `?` 標記

等你回答的對話會標 `?`。標得不準時，執行過 `aise setup` 後，在 Claude Code、Antigravity CLI 輸入 `/aise-waiting`，在 Codex 輸入 `$aise-waiting`，在 Pi、Oh My Pi 輸入 `/skill:aise-waiting`。它會看最近的對話怎麼結尾，提出規則給你確認。

## 支援工具

| | 在對話裡命名 | 在 aise 命名、接續 | 看內容、搜尋內容、標 `?` |
|---|:---:|:---:|:---:|
| Claude Code、Codex、Antigravity CLI、Pi、Oh My Pi | ✓ | ✓ | ✓ |
| Copilot CLI、Qwen Code | | ✓ | ✓ |
| OpenCode、Goose、Grok、Vibe | | ✓ | |

## 移除

刪掉 aise 前，先執行 `aise setup --remove`，移除裝進其他工具的 hook 和 skill。

## 授權

[MIT](LICENSE)。大字使用 [Fusion Pixel Font](https://github.com/TakWolf/fusion-pixel-font)，採用 [SIL Open Font License](licenses/fusion-pixel/OFL.txt)。
