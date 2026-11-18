# iOS 与 iPadOS 首版

`feat/ios` 分支沿用 Android 的 Go 移动工作区，使用 MyGo v0.10.0 构建原生界面，支持 iOS 和 iPadOS 17.0 及以上版本。

iPhone 和较窄的 iPad 窗口使用单栏，主机、会话和设置从底部切换。窗口扣除系统安全区后达到 740 点宽度时，左侧常驻主机列表，右侧显示会话或设置。iPad 横竖屏切换或调整窗口宽度时，当前 SSH 连接、终端焦点和滚动位置会保留，远端 PTY 会收到新的行列数。

首版支持 SSH 和跳板机、私钥文件导入、SFTP 上传和下载、已支持格式的文件预览、远端资源监控和 WASM 插件管理。保险库密钥保存在系统 Keychain。连接同一局域网内的 SSH 服务器时，系统可能会请求本地网络权限。桌面端的本地 shell、分屏、串口、Telnet、Mosh、ET 和终端扩展未接入此版本。

## 键盘

点按 SSH 终端后即可输入。外接键盘的普通字符和输入法提交文字直接发送给远端。Ctrl+C、Ctrl+D、Esc、Tab、方向键、Home、End 和 Page Up/Down 等按键也发送到远端。屏幕下方提供 Ctrl、Esc、Tab 和方向键，方便触屏操作。

| 快捷键 | 操作 |
| --- | --- |
| `⌘1` 至 `⌘9` | 切换到对应的 SSH 会话 |
| `⌘V` | 粘贴到当前终端 |
| `⌘⇧W` | 关闭当前会话 |
| `⌘⇧E` | 开关 SFTP 文件管理器 |
| `⌘⇧M` | 开关远端资源监控 |

表中后三项使用现有的快捷键注册表。MyGo v0.10.0 的 iOS 后端能报告常用导航键和字母数字组合，单独功能键与部分标点组合受其键盘事件支持范围限制。

## 在 macOS 上构建

安装 `go.mod` 指定的 Go、Xcode 和 iOS 模拟器运行时，然后在项目根目录执行：

```sh
go run github.com/egoist/mygo/cmd/mygo@v0.10.0 doctor
GOFLAGS=-tags=mygo_nowebview go run github.com/egoist/mygo/cmd/mygo@v0.10.0 devices
GOFLAGS=-tags=mygo_nowebview go run github.com/egoist/mygo/cmd/mygo@v0.10.0 dev -platform ios -device '<模拟器名称或 UDID>'
```

使用 iPhone 和 iPad 模拟器分别检查触屏输入和布局。在 iPad 上连接或启用硬件键盘，再检查快捷键、中文输入法和调整窗口大小后的终端焦点。局域网权限、Keychain 和系统文件选择器也需要在 Apple 平台验证。

```sh
GOFLAGS=-tags=mygo_nowebview go run github.com/egoist/mygo/cmd/mygo@v0.10.0 build -platform ios/simulator
GOFLAGS=-tags=mygo_nowebview go run github.com/egoist/mygo/cmd/mygo@v0.10.0 build -platform ios
```

模拟器构建输出到 `dist/ios-simulator/`，设备构建输出签名后的 `.ipa` 到 `dist/ios-arm64/`。设备构建需要 Xcode 中配置的 Apple 签名身份和匹配的描述文件。
