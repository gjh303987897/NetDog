<p align="center">
  <img src="public/icon.png" alt="NetDog" width="128" height="128">
</p>

<h1 align="center">NetDog</h1>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja-JP.md)

Go と [MyGo](https://github.com/egoist/mygo) によるネイティブ SSH マネージャーとターミナルワークスペースです。
UI は MyGo が描画し、ターミナルは `plugins/terminal` 経由で Ghostty を使用します。
Electron、React、Vite、xterm.js、HTML UI はアプリの実行構成から削除されています。

## プロジェクトの由来と変更点

NetDog は、binaricat と Netcatty のコントリビューターが開発した Netcatty をもとに、
独立してメンテナンスされている派生プロジェクトです。上流のコミット `3096f8688` を
起点としています。[上流リポジトリ](https://github.com/binaricat/Netcatty) ·
[起点のコミット](https://github.com/binaricat/Netcatty/commit/3096f86889a34f1a96aaf9732e3a15bba1b2a06e)

2026年11月14日に Electron から Go と MyGo によるネイティブ実装へ移行しました。
その後、Android、iOS、iPadOS への対応、WASM サンドボックスで動作するプラグイン、
ネイティブのファイルマネージャーとデータベースワークスペースを追加しました。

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
- すべてのプラグインは WASM サンドボックスで動作し、インストール、明示的な権限、専用ストレージ、ネイティブパネルに対応
- SSH の負荷、メモリー、ディスク、プロセス監視パネル
- `netdog://` ディープリンクとシステムトレイ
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
go run -tags mygo_nowebview . -import /path/to/netdog-export.json
```

ツールバーまたは `CmdOrCtrl+N` でローカルターミナルを開きます。
データは MyGo ユーザーデータディレクトリの `native/vault.json` に保存されます。
認証情報はマシンに結び付けて暗号化され、`NETDOG_SECRET` 設定時はそれを鍵のソースに使用します。

## ビルドとパッケージ

```sh
go build -tags mygo_nowebview -o netdog-native .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netdog-maint package
```

パッケージコマンドはネイティブ構成を検査し、`mygo_nowebview` を有効にして MyGo CLI を呼び出します。
`mygo.json` の `linux.webview: false` により、WebView2 と WebKitGTK は不要です。
MyGo のオプションも指定できます。

```sh
go run ./cmd/netdog-maint package -platform linux/amd64 -o /tmp/netdog-dist
```

GitHub Actions から[デスクトップ向けのビルドを手動で実行](docs/features/local-cross-build.md#在-github-actions-手动构建)することもできます。
`mygo-update.key` はコミットせず、リリース環境で `MYGO_UPDATER_PRIVATE_KEY` を設定してください。
署名とリリース検証は [release-signing.md](docs/features/release-signing.md)を参照してください。

## 検証

```sh
go run ./cmd/netdog-maint check-native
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
- `internal/maintenance`、`cmd/netdog-maint`: ローカル検証と保守コマンド
- `internal/release`、`cmd/netdog-build`: クロスコンパイルと配布パッケージ

[AGENTS.md](AGENTS.md) と [CONTRIBUTING.md](CONTRIBUTING.md) を参照してください。
現行ガイドと過去の資料の区別は[ドキュメント索引](docs/README.md)を参照してください。
旧 Electron の設計・検証記録は作業ツリーから削除され、Git 履歴で参照できます。

## ライセンス

このプロジェクトは GNU 一般公衆利用許諾契約書の第3版またはそれ以降の版
（`GPL-3.0-or-later`）に従います。元の著作権表示とライセンス表示は引き続き適用されます。
[ライセンス全文](LICENSE)

バイナリを配布する場合は、GPL に従って、ビルドスクリプトを含むそのバージョンの
完全な対応ソースコードを受領者が入手できるようにしてください。ダウンロードで
配布するときは、パッケージと一緒に対応するソースアーカイブを追加料金なしで提供できます。
