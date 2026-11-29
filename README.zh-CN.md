<p align="center">
  <img src="public/icon.png" alt="NetDog" width="128" height="128">
</p>

<h1 align="center">NetDog</h1>

[English](README.md) · [简体中文](README.zh-CN.md) · [繁體中文](README.zh-TW.md) · [日本語](README.ja-JP.md)

使用 Go 和 [MyGo](https://github.com/egoist/mygo) 构建的原生 SSH 管理器和终端工作空间。
应用界面由 MyGo 绘制，终端通过 `plugins/terminal` 使用 Ghostty 引擎。
Electron、React、Vite、xterm.js 和 HTML 界面已从应用运行架构中移除。

## 项目来源与修改

NetDog 是独立维护的衍生项目，基于 binaricat 和 Netcatty 贡献者开发的 Netcatty，
起点为上游提交 `3096f8688`。[上游项目](https://github.com/binaricat/Netcatty) ·
[基准提交](https://github.com/binaricat/Netcatty/commit/3096f86889a34f1a96aaf9732e3a15bba1b2a06e)

项目于 2026 年 11 月 14 日从 Electron 迁移到 Go 和 MyGo 原生架构，随后加入了
Android、iOS 和 iPadOS 支持、WASM 沙箱插件、原生文件管理器和数据库工作区。

## 当前原生功能

- 原生窗口、菜单、托盘、深链、Vault 导航和主机搜索
- Ghostty 本地终端标签页、标题更新和关闭时释放资源
- SSH PTY，支持密码、私钥和 SSH Agent 认证
- [原生 VNC、RDP 和 Proxmox QEMU 控制台](docs/features/remote-desktop.md)
- Telnet、可配置串口，以及使用系统客户端的 Mosh/ET
- 水平/垂直分屏，拖拽和键盘调整比例，保存与恢复布局，关闭时折叠
- 原生 SFTP 浏览、文件预览、上传/下载和覆盖确认
- 可续传的 SFTP 队列和目录传输
- SSH 本地端口转发、主机密钥确认和独立 known_hosts
- AES-GCM 凭据加密、旧版 `enc:v1` 密文迁移和 Vault 导入
- 私有 GitHub Gist 同步、三方合并、保留本地凭据和历史恢复
- 全部插件采用 WASM 沙箱，支持安装、显式权限、插件独立存储和原生面板；
  默认 FFmpeg 进度和 Markdown 预览插件同样以 WASM 运行
- SSH 负载、内存、磁盘和进程监控面板
- `netdog://` 深链和托盘
- 令牌保护的本机 CLI、控制桥和 MCP stdio 适配
- MyGo 安装包和更新清单、原子 JSON 存储、主机/密钥/片段/转发/设置管理
- 明暗主题、无障碍支持和 `ui.NewTester` 原生界面测试
- 英文与简体中文界面，支持跟随系统、即时切换和保存语言偏好

在 **Settings → Language** 的下拉框中选择 **简体中文** 即可切换。
中文界面入口为 **设置 → 语言**。实现与翻译维护见
[原生界面国际化](docs/features/i18n.md)。

Mosh/ET 需要在系统 PATH 中安装对应客户端。插件视图当前支持行、列、文本和按钮。
插件安装与开发见 [WASM 插件指南](docs/features/wasm-plugins.md)。
真实平台签名、干净机安装和更新回滚仍需发布环境验证；参见
[迁移状态与发布验收](docs/features/remaining-native-migration.md)。

## 环境要求

- Go 1.27.4 或更新版本
- macOS 13+、Windows 10 1809+，或具有 GTK 3 和 glibc 2.28+ 的 Linux
- x64 或 arm64

开发、测试和打包直接使用 Go，不需要 Node.js 或 npm，也不提供 npm 快捷脚本。
终端插件在开发时首次下载 `libghostty-vt`，打包时由 MyGo CLI 将其放入产物。

## 开发与数据导入

```sh
go run -tags mygo_nowebview .
go run -tags mygo_nowebview . -import /path/to/netdog-export.json
```

可通过工具栏或 `CmdOrCtrl+N` 打开本地终端。
数据位于 MyGo 用户数据目录下的 `native/vault.json`。凭据与当前机器绑定加密，
设置 `NETDOG_SECRET` 时使用该密钥来源。

全新安装的保险库为空。桌面端可迁移旧版原生配置，也支持导入 Netcatty
的保险库导出文件。[首次启动与升级](docs/features/first-launch.md)

## 构建与打包

```sh
go build -tags mygo_nowebview -o netdog-native .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netdog-maint package
```

移动端的功能和构建方式见 [Android 说明](docs/features/android.md)与 [iOS 和 iPadOS 说明](docs/features/ios.md)。

项目打包命令先检查原生架构，再携带 `mygo_nowebview` 调用 MyGo CLI；
`mygo.json` 同时设置 `linux.webview: false`，不要求 WebView2 或 WebKitGTK。
可传递 MyGo 参数，例如：

```sh
go run ./cmd/netdog-maint package -platform linux/amd64 -o /tmp/netdog-dist
```

也可通过 GitHub Actions [手动触发桌面打包](docs/features/local-cross-build.md#在-github-actions-手动构建)。
更新私钥 `mygo-update.key` 不得入库，发布环境使用 `MYGO_UPDATER_PRIVATE_KEY`。
平台签名和发布检查见 [release-signing.md](docs/features/release-signing.md)。

本地打包命令按构建主机选择目标。Linux 主机生成 x86_64 和 ARM64 的 Windows ZIP、
Linux AppImage 和 Flatpak。macOS 主机生成两种架构的 Windows ZIP 和 macOS 应用包。

```sh
go run ./cmd/netdog-build
```

产物写入 `dist/cross/<版本>/`，附带 SHA-256 校验清单。Linux 打包工具安装、
版本与目标选择见 [本地交叉编译指南](docs/features/local-cross-build.md)。

## 验证

```sh
go run ./cmd/netdog-maint check-native
go test ./...
go test -race ./...
go vet ./...
test -z "$(gofmt -l .)"
```

原生视图测试不需要桌面窗口；快照位于 `internal/app/testdata/`。

## 架构与贡献

- `internal/domain`：纯模型与逻辑
- `internal/store`：原子持久化、加密、导入和旧数据迁移
- `internal/app`、`internal/theme`：应用状态、命令、原生视图与主题
- `internal/transport`：SSH、SFTP、Telnet、串口和系统客户端适配
- `internal/cli`、`internal/mcp`：原生控制接口
- `internal/i18n`：内嵌的英文和简体中文 MyGo 翻译资源
- `internal/plugins`、`sdk/plugin`：WASM 运行时、原生面板和插件 SDK
- `internal/maintenance`、`cmd/netdog-maint`：本地仓库检查和维护命令
- `internal/release`、`cmd/netdog-build`：交叉编译与分发打包

贡献规则见 [AGENTS.md](AGENTS.md) 与 [CONTRIBUTING.md](CONTRIBUTING.md)。
当前指南与历史资料范围见 [文档索引](docs/README.md)；旧 Electron 设计和验收
报告已从工作树移除，可从 Git 历史查阅，不代表当前版本的实现或测试结果。

## 许可证

本项目采用 GNU 通用公共许可证第 3 版或任何后续版本（`GPL-3.0-or-later`）。
原有版权和许可声明继续适用。[许可证全文](LICENSE)

分发二进制包时，须按 GPL 向接收者提供该版本的完整对应源码，包括构建脚本。
通过下载方式发布时，可以在安装包旁附上对应版本的源码归档，接收者无需额外付费即可获取。
