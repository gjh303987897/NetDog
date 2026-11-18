<p align="center">
  <img src="public/icon.png" alt="Netcatty" width="128" height="128">
</p>

<h1 align="center">Netcatty</h1>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja-JP.md)

Go と [MyGo](https://github.com/egoist/mygo) によるネイティブ SSH マネージャーとターミナルワークスペースです。
UI は MyGo が描画し、ターミナルは `plugins/terminal` 経由で Ghostty を使用します。
Electron、React、Vite、xterm.js、HTML UI はアプリの実行構成から削除されています。

## 現在のネイティブ機能

- ネイティブウィンドウ、メニュー、トレイ、ディープリンク、Vault ナビゲーションとホスト検索
- Ghostty ローカルターミナルのタブ、タイトル更新、終了時のリソース解放
- パスワード、秘密鍵、SSH Agent 認証による SSH PTY
- Telnet、設定可能なシリアル接続、システムクライアントによる Mosh/ET
- 水平・垂直分割、ドラッグとキーボードによる比率調整、レイアウト保存・復元、終了時の折りたたみ
- ネイティブ SFTP ブラウザー、ファイルプレビュー、アップロード・ダウンロードと上書き確認
- 再開可能な SFTP キューとディレクトリ転送
- SSH ローカルポート転送、ホスト鍵の確認、専用 known_hosts
- AES-GCM による認証情報暗号化、旧 `enc:v1` の移行、Vault インポート
- 非公開 GitHub Gist 同期、三方向マージ、ローカル認証情報の保持、履歴復元
- OpenAI 互換 AI、ストリーミング、ターミナル書き込み承認、ホスト・ターミナル・SFTP ツール
- インストール可能な WASM サンドボックスプラグイン、明示的な権限、専用ストレージとネイティブパネル。信頼済みローカルプロセスプラグインにも対応
- SSH の負荷、メモリー、ディスク、プロセス監視パネル
- `netcatty://` ディープリンク、トレイ、署名付き更新
- トークン保護されたローカル CLI、制御ブリッジ、MCP stdio アダプター
- MyGo パッケージと更新マニフェスト、アトミック JSON 保存、ホスト・鍵・スニペット・転送・設定管理
- ライト・ダークテーマ、アクセシビリティ、`ui.NewTester` による UI テスト

Mosh/ET には PATH 上のシステムクライアントが必要です。プラグイン UI は行、列、テキスト、ボタンをサポートします。
インストールと開発については [WASM プラグインガイド](docs/features/wasm-plugins.md)を参照してください。
署名、クリーン環境へのインストール、更新のロールバックはリリース環境での検証が必要です。
[移行状況とリリース検証](docs/features/remaining-native-migration.md)を参照してください。

## 必要環境

- Go 1.27.4 以降
- macOS 13+、Windows 10 1809+、または GTK 3 と glibc 2.28+ を備えた Linux
- x64 または arm64

開発・テスト・パッケージ作成は Go コマンドを直接使用します。Node.js と npm は不要で、
npm ショートカットもありません。ターミナルプラグインは開発時に `libghostty-vt` を初回ダウンロードし、
パッケージには MyGo CLI が同梱します。

## 開発とインポート

```sh
go run -tags mygo_nowebview .
go run -tags mygo_nowebview . -import /path/to/netcatty-export.json
```

ツールバーまたは `CmdOrCtrl+N` でローカルターミナルを開きます。
データは MyGo ユーザーデータディレクトリの `native/vault.json` に保存されます。
認証情報はマシンに結び付けて暗号化され、`NETCATTY_SECRET` 設定時はそれを鍵のソースに使用します。

## ビルドとパッケージ

```sh
go build -tags mygo_nowebview -o netcatty-native .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netcatty-maint package
```

パッケージコマンドはネイティブ構成を検査し、`mygo_nowebview` を有効にして MyGo CLI を呼び出します。
`mygo.json` の `linux.webview: false` により、WebView2 と WebKitGTK は不要です。
MyGo のオプションも指定できます。

```sh
go run ./cmd/netcatty-maint package -platform linux/amd64 -o /tmp/netcatty-dist
```

GitHub Actions ワークフローは削除され、検証とパッケージ作成はローカルで実行します。
`mygo-update.key` はコミットせず、リリース環境で `MYGO_UPDATER_PRIVATE_KEY` を設定してください。
署名とリリース検証は [release-signing.md](docs/features/release-signing.md)を参照してください。

## 検証

```sh
go run ./cmd/netcatty-maint check-native
go test ./...
go test -race ./...
go vet ./...
test -z "$(gofmt -l .)"
```

ネイティブ UI テストはウィンドウなしで動作します。スナップショットは `internal/app/testdata/` にあります。

## 構成と貢献

- `internal/domain`: 純粋なモデルとロジック
- `internal/store`: アトミック保存、暗号化、インポート、旧データ移行
- `internal/app`、`internal/theme`: 状態、コマンド、ネイティブ UI とテーマ
- `internal/transport`: SSH、SFTP、Telnet、シリアル、システムクライアント
- `internal/cli`、`internal/mcp`: ネイティブ制御 API
- `internal/i18n`: 英語と簡体字中国語の埋め込み MyGo 翻訳リソース
- `internal/plugins`、`sdk/plugin`: WASM ランタイム、ネイティブパネルと SDK
- `internal/maintenance`、`cmd/netcatty-maint`: ローカル検証と保守コマンド
- `internal/release`、`cmd/netcatty-build`: クロスコンパイルと配布パッケージ

[AGENTS.md](AGENTS.md) と [CONTRIBUTING.md](CONTRIBUTING.md) を参照してください。
現行ガイドと過去の資料の区別は[ドキュメント索引](docs/README.md)を参照してください。
旧 Electron の設計・検証記録は作業ツリーから削除され、Git 履歴で参照できます。

## ライセンス

GPL-3.0-or-later。[LICENSE](LICENSE) を参照してください。
