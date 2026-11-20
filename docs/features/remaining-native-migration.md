# 原生迁移状态与发布验收

更新日期：2026-11-17

## 技术栈状态

当前应用使用 Go + MyGo 原生 UI。桌面端从 `main.go` 启动，通过 MyGo
`plugins/terminal` 使用 Ghostty。Android、iOS 和 iPadOS 共用 `main_mobile.go`
和 Go VT 模拟器。两套入口均使用 `ui.View(state.View)` 绘制窗口。
运行源码没有 Electron、React、Vite、xterm.js 或 HTML 界面。

开发、测试和打包直接使用 Go，版本以 `go.mod` 为准，应用元数据以
`mygo.json` 为准。已移除 `package.json`、`.npmrc` 和 npm 快捷脚本。
Node.js、npm 和前端构建不属于当前工具链。

旧 Electron 方案、Skills、性能和验收记录、HTML 演示及无用前端资源
已从工作树移除，可从 Git 历史查阅，也不能作为当前功能已实现的证据。
现行指南见 [文档索引](../README.md)。
旧版 Vault 导入和密文解密由 Go 兼容代码保留，不依赖 Electron 运行时。

## 已有原生实现及证据

| 能力 | 实现 | 验证 |
| --- | --- | --- |
| 原生窗口、菜单、托盘、深链 | `main.go`、`internal/app/deeplink.go` | View/深链测试、窗口冒烟 |
| 三平台统一的融合标题栏 | `internal/app/window.go`、`internal/app/view.go` | 固定启用、旧配置兼容、原生交互与预留区快照测试；见 [标题栏说明](title-bar.md) |
| 可隐藏的左侧导航栏 | `internal/app/sidebar.go`、`internal/domain/settings.go` | 三平台经典/玻璃模式开合、快捷键与终端焦点、会话及分屏保留、本机持久化与同步隔离测试；见 [标题栏说明](title-bar.md#隐藏和显示导航栏) |
| 自动、经典与 Liquid Glass 界面风格 | `internal/app/appearance*.go`、`internal/theme/theme.go`、`internal/domain/settings.go` | 依 Apple 官方指南重写浮动导航与局部 Regular 材质；覆盖三平台切换、持久化、完整背景、主题缓存、辅助功能、窗口失焦及拖动/滚动测试和快照；原生合成需实机验收，见 [界面风格说明](macos-liquid-glass.md) |
| 主机、密钥、片段、设置和导入 | `internal/domain`、`internal/app`、`internal/store` | Domain/Store/View 测试 |
| 英文和简体中文、系统语言匹配、即时切换和持久化 | `internal/i18n`、`internal/app/i18n.go`、`main.go` | 资源和格式一致性、配置兼容、原生切换、状态更新及中文快照；见 [国际化说明](i18n.md) |
| SSH、本地终端、Telnet、Serial | `internal/transport`、`internal/app/app.go` | 本地协议服务器、模拟串口和终端测试 |
| SSH 跳板机与多级跳转 | `internal/domain/ssh_route.go`、`internal/transport/ssh/route.go`、`internal/app/ssh_route.go` | 路由与存储、原生编辑交互、真实本地 SSH 单/多级握手、SFTP、转发和清理测试；见 [跳板机说明](ssh-jump-hosts.md) |
| SSH 断线重连与 tmux 会话恢复 | `internal/app/ssh_reconnect.go`、`internal/transport/ssh/terminal.go` | 本地 SSH 断线、跳板重连、等待和次数上限、取消、正常退出、终端输出保留以及 tmux 会话名复用；见 [重连与会话恢复](ssh-reconnect.md) |
| Mosh、ET | `internal/transport/external` | 命令构造与依赖缺失测试；需系统客户端 |
| 分屏、比例调整和恢复 | `internal/domain/pane.go`、`internal/app/pane_view.go` | 拖拽、键盘、比例持久化、旧布局兼容和损坏布局回退测试 |
| 可编辑快捷键、四方向分屏及动画交换 | `internal/domain/shortcut.go`、`internal/app/shortcuts*.go`、`internal/app/pane_view.go` | 按键录入、冲突、停用/重置、本机持久化与同步隔离、三平台焦点与交换、动画连续性、减少动态效果和 PTY 尺寸更新测试；见 [快捷键说明](keyboard-shortcuts.md) |
| SFTP、传输队列、目录传输和转发 | `internal/transport/sftp`、`internal/app/transfers.go`、`portforward.go` | 内存 SFTP 服务器与本地 SSH 转发测试 |
| 终端内文件管理器 | `internal/filemanager`、`internal/app/file_manager*.go`、`internal/domain/file.go` | 本地文件操作、实际 SSH 跳板 SFTP、原生代码高亮 / JSON 树 / 日志首尾 / CSV 表格 / 压缩包目录 / Markdown / 图片预览、读取与解析限制、预览开关、三平台快捷键/菜单与焦点恢复、删除确认和外部打开副本测试；见 [文件管理器说明](file-manager.md) |
| 凭据加密和旧密文迁移 | `internal/store/secrets.go`、`legacy*.go` | 加密存储、导入和迁移测试 |
| Gist 同步、三方合并、历史恢复 | `internal/app/sync*.go`、`internal/sync` | 客户端、合并和历史存储测试 |
| 仅支持 WASM 的插件运行时、安装包、授权、独立存储和原生面板 | `internal/plugins`、`internal/store/plugins.go`、`internal/app/plugins.go`、`sdk/plugin` | 真实 WASM/Go 示例、存储恢复、超时中断、权限拒绝、包校验及原生安装授权交互测试 |
| 默认 FFmpeg 进度和终端内 Markdown WASM 插件 | `plugins/ffmpeg-log`、`plugins/markdown-preview`、`internal/pluginbuild`、`internal/plugins/builtin`、`internal/app/terminal_extensions.go` | 内嵌模块校验、真实 WASM 调用、生命周期持久化、终端日志/OSC、文件大小和编码、CLI 令牌桥、跳板机 SFTP 与原生快照测试；见 [默认插件说明](default-plugins.md) |
| 本地 / SSH 原生系统监控 | `internal/monitor`、`internal/domain/monitor.go`、`internal/app/monitor*.go` | 三平台解析、速率与基线、本地真实采集、真实 SSH 跳板路由、取消后 PTY 可用、原生开关与左右布局测试；GPU 驱动及 macOS / Windows 实机仍需验收，见 [监控说明](system-monitor.md) |
| CLI、本机令牌桥和 MCP stdio | `internal/cli`、`internal/app/bridge.go`、`internal/mcp` | 本地接口与适配测试 |
| 安装包、更新和签名配置 | `mygo.json`、`internal/app/update.go` | MyGo 打包、Linux 包依赖检查与窗口冒烟 |

连接测试按协议分派；Mosh/ET 的测试只验证客户端可用性，不冒充远端握手。
关闭工作区时会清理子会话并切换到相邻标签，关闭后才完成连接的传输会立即释放，
不会重新创建已关闭的终端。

## 构建与仓库约束

- `go run ./cmd/netcatty-maint check-native` 检查原生源码、MyGo 配置并拒绝
  Node 包配置、JS/TS 源码和 Node 工作流入口，检查工作流中的本地脚本路径。
  历史文档和生成产物不参与源码检查。Go 测试也执行同一约束。
- 默认插件以 WASM 预编译并内嵌；修改源码或 SDK 后运行
  `go run ./cmd/netcatty-plugin build-defaults`，原生检查会校验模块和源码指纹。
  原生/进程插件执行路径已移除，旧进程清单不再加载。
- `go run ./cmd/netcatty-maint package` 在调用 MyGo CLI 前检查仓库，并把
  `mygo_nowebview` 加入构建标签。可直接传递 `-platform`、`-o` 等 MyGo 参数。
- `mygo.json` 设置 `linux.webview: false`，Linux 安装包只声明原生界面所需
  的 GTK 和托盘 Ayatana 依赖，不再要求 WebKitGTK。
- 已删除失效的 ET 二进制工作流及旧 Electron 产物命名、Nix、Homebrew
  辅助脚本。Mosh/ET 使用用户安装的系统客户端，不提供旧版下载器。
- GitHub Actions 工作流已全部移除。格式、原生约束、测试、竞态、vet、
  无 WebView 构建和打包均在本地执行；不宣称存在自动 CI 或发布。
- `internal/maintenance` 保留 Issue 格式和垃圾评论事件的纯 Go 校验命令，
  但当前没有自动执行并关闭 Issue 的工作流；命令本身不访问 GitHub API。

## 当前限制与仍需验收的项目

原生技术栈迁移完成不代表旧版每项功能都已逐项达到相同体验。

- Mosh/ET 需要 PATH 中的系统客户端，其认证和连接能力由对应客户端提供。
- 插件 UI 当前支持 column、row、text、button、progress 和 markdown；WASM 只开放原生 UI 和
  独立存储，无在线商店、发布者签名或自动更新。见 [WASM 插件指南](wasm-plugins.md)。
- 真实 SSH 主机、串口设备、弱网重连、SFTP 大文件和中断恢复需环境集成测试。
- macOS Developer ID、公证及 Windows 签名需要发布方的证书和凭据。
- 三平台仍需在干净系统中验收安装、升级、卸载、托盘、深链和文件关联。
- 更新发现、签名校验、安装、版本撤销和回滚需要真实发布源及旧版本客户端。

参见 [`release-signing.md`](release-signing.md)。这些外部验证不能用容器内编译
通过或源码中的“已完成”声明替代。

## 本地检查

```sh
go run ./cmd/netcatty-maint check-native
go test ./...
go test -race ./...
go vet ./...
test -z "$(gofmt -l .)"
go build -tags mygo_nowebview -o netcatty-native .
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
go run ./cmd/netcatty-maint package
```

## 历史工作区验证记录（2026-11-14）

以下保留当时实际运行的命令和结果。其中 npm 包装入口和 GitHub Actions
工作流现已删除，当前验证请使用上方的 Go 命令；历史结果不代表自动 CI 仍在运行。

- `go test ./...`、`go test -race ./...`、`go vet ./...` 和原生约束检查通过。
- `npm run build`、`npm run fmt:check`、`git diff --check` 通过。
- GitHub 工作流通过 actionlint 静态检查；未在本地触发远端发布或 Issue 操作。
- Linux、macOS、Windows 的 amd64/arm64 六个目标均通过无 WebView 编译。
- `npm run package -- -platform linux/amd64,linux/arm64` 通过；产物位于 `dist/`。
- 两种 Linux 架构的更新归档均通过 Ed25519 签名、大小和 SHA-256 校验；
  二进制构建信息包含 `mygo_nowebview`，并随包携带 `libghostty-vt.so`。
- DEB 依赖为 GTK 和 Ayatana，不包含 WebKitGTK；RPM/PKGBUILD 也声明托盘依赖。
- 解包后的 amd64 应用在 Xvfb/DBus 中通过窗口启动检查；提供 Ayatana 库后，
  托盘初始化没有缺库降级。该检查不等同于真实桌面托盘交互或干净机安装验收。

## WASM 插件验证记录（2026-11-15）

- Extism Go SDK v1.7.1 / wazero v1.12.0 接入后，全量测试、竞态、vet、
  格式、原生架构和 `git diff --check` 通过；`npm run build` 通过。
- 真实编译 Go WASM 示例，覆盖安装、授权、原生面板、按钮事件、独立存储、
  停止重启恢复和并发调用；验证 WASM trap/超时、启动取消和直接 HTTP 拒绝。
- 包校验覆盖路径穿越、符号链接、大小写重复、包大小/数量、API 版本、
  运行时、校验和及安装预览变更；原生安装、授权和卸载通过 `ui.NewTester`。
- Linux/macOS/Windows 的 amd64/arm64 六目标均通过无 WebView 编译。
- Linux amd64 的 DEB、RPM、tar.gz 和更新清单打包通过；打包后的应用使用
  临时用户目录，在 Xvfb/DBus 中运行 8 秒，无启动崩溃。
- 可安装计数器示例由 `cmd/netcatty-plugin` 生成。插件开发和当前分发、
  沙箱及移动端限制见 [WASM 插件指南](wasm-plugins.md)。
