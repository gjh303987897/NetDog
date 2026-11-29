<p align="center">
  <img src="public/icon.png" alt="NetDog" width="128" height="128">
</p>

<h1 align="center">NetDog</h1>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja-JP.md)

使用 Go 與 [MyGo](https://github.com/egoist/mygo) 建置的原生 SSH 管理器與終端工作空間。
介面由 MyGo 繪製，終端透過 `plugins/terminal` 使用 Ghostty 引擎。
Electron、React、Vite、xterm.js 與 HTML 介面已從應用程式執行架構中移除。

## 專案來源與修改

NetDog 是獨立維護的衍生專案，基於 binaricat 與 Netcatty 貢獻者開發的 Netcatty，
起點為上游提交 `3096f8688`。[上游專案](https://github.com/binaricat/Netcatty) ·
[基準提交](https://github.com/binaricat/Netcatty/commit/3096f86889a34f1a96aaf9732e3a15bba1b2a06e)

專案於 2026 年 11 月 14 日從 Electron 遷移至 Go 與 MyGo 原生架構，之後加入
Android、iOS 與 iPadOS 支援、WASM 沙箱外掛、原生檔案管理員與資料庫工作區。

## 目前原生功能

- 原生視窗、選單、系統匣、深層連結、Vault 導覽與主機搜尋
- Ghostty 本機終端分頁、標題更新與關閉時釋放資源
- SSH PTY，支援密碼、私鑰與 SSH Agent 驗證
- Telnet、可設定的序列埠，以及使用系統用戶端的 Mosh/ET
- 水平/垂直分割，拖曳與鍵盤調整比例，儲存與還原配置，關閉時摺疊
- 原生 SFTP 瀏覽、檔案預覽、上傳/下載與覆寫確認
- 可續傳的 SFTP 佇列與目錄傳輸
- SSH 本機連接埠轉送、主機金鑰確認與獨立 known_hosts
- AES-GCM 憑證加密、舊版 `enc:v1` 密文遷移與 Vault 匯入
- 私有 GitHub Gist 同步、三方合併、保留本機憑證與歷史還原
- 所有外掛均在 WASM 沙箱中執行，支援安裝、明確授權、外掛獨立儲存與原生面板
- SSH 負載、記憶體、磁碟與程序監控面板
- `netdog://` 深層連結與系統匣
- 權杖保護的本機 CLI、控制橋接與 MCP stdio 配接
- MyGo 安裝套件與更新資訊、原子 JSON 儲存、主機/金鑰/片段/轉送/設定管理
- 明暗主題、無障礙支援與 `ui.NewTester` 原生介面測試

Mosh/ET 需要在系統 PATH 中安裝對應用戶端。外掛檢視目前支援列、欄、文字與按鈕。
安裝與開發方式請參閱 [WASM 外掛指南](docs/features/wasm-plugins.md)。
平台簽章、乾淨系統安裝與更新復原仍需發行環境驗證；請參閱
[遷移狀態與發行驗收](docs/features/remaining-native-migration.md)。

## 環境需求

- Go 1.27.4 或更新版本
- macOS 13+、Windows 10 1809+，或具備 GTK 3 與 glibc 2.28+ 的 Linux
- x64 或 arm64

開發、測試與打包直接使用 Go，不需要 Node.js 或 npm，也不提供 npm 捷徑。
終端外掛在開發時首次下載 `libghostty-vt`，
打包時由 MyGo CLI 將其加入產物。

## 開發與資料匯入

```sh
go run -tags mygo_nowebview .
go run -tags mygo_nowebview . -import /path/to/netdog-export.json
```

透過工具列或 `CmdOrCtrl+N` 開啟本機終端。
資料位於 MyGo 使用者資料目錄下的 `native/vault.json`。憑證依目前機器加密，
設定 `NETDOG_SECRET` 時採用該金鑰來源。

## 建置與打包

```sh
go build -tags mygo_nowebview -o netdog-native .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netdog-maint package
```

打包命令先檢查原生架構，再攜帶 `mygo_nowebview` 呼叫 MyGo CLI；
`mygo.json` 同時設定 `linux.webview: false`，不要求 WebView2 或 WebKitGTK。
可傳遞 MyGo 參數，例如：

```sh
go run ./cmd/netdog-maint package -platform linux/amd64 -o /tmp/netdog-dist
```

也可透過 GitHub Actions [手動觸發桌面打包](docs/features/local-cross-build.md#在-github-actions-手动构建)。
更新私鑰 `mygo-update.key` 不可入庫，發行環境使用 `MYGO_UPDATER_PRIVATE_KEY`。
平台簽章與發行檢查見 [release-signing.md](docs/features/release-signing.md)。

## 驗證

```sh
go run ./cmd/netdog-maint check-native
go test ./...
go test -race ./...
go vet ./...
test -z "$(gofmt -l .)"
```

原生檢視測試不需要桌面視窗；快照位於 `internal/app/testdata/`。

## 架構與貢獻

- `internal/domain`：純模型與邏輯
- `internal/store`：原子持久化、加密、匯入與舊資料遷移
- `internal/app`、`internal/theme`：應用程式狀態、命令、原生檢視與主題
- `internal/transport`：SSH、SFTP、Telnet、序列埠與系統用戶端配接
- `internal/cli`、`internal/mcp`：原生控制介面
- `internal/i18n`：內嵌的英文與簡體中文 MyGo 翻譯資源
- `internal/plugins`、`sdk/plugin`：WASM 執行階段、原生面板與外掛 SDK
- `internal/maintenance`、`cmd/netdog-maint`：本機倉庫檢查與維護命令
- `internal/release`、`cmd/netdog-build`：交叉編譯與發行打包

貢獻規則見 [AGENTS.md](AGENTS.md) 與 [CONTRIBUTING.md](CONTRIBUTING.md)。
目前指南與歷史資料範圍見 [文件索引](docs/README.md)；舊 Electron 設計與驗收
報告已從工作目錄移除，可從 Git 歷史查閱。

## 授權條款

本專案採用 GNU 通用公共授權條款第 3 版或任何後續版本（`GPL-3.0-or-later`）。
原有著作權與授權聲明繼續適用。[授權條款全文](LICENSE)

散布二進位套件時，須依 GPL 向接收者提供該版本完整的對應原始碼，包括建置指令碼。
以下載方式發行時，可在安裝套件旁附上對應版本的原始碼封存檔，接收者無須額外付費即可取得。
