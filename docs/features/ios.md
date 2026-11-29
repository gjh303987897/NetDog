# iOS 与 iPadOS 首版

iPhone、iPad 和 Android 版共用 `main` 分支中的 Go 移动工作区。iOS 和 iPadOS 版使用 MyGo v0.10.0 构建原生界面，支持系统版本 17.0 及以上。

iPhone 和较窄的 iPad 窗口使用单栏，主机、会话和设置从底部切换。窗口扣除系统安全区后达到 740 点宽度时，左侧常驻主机列表，右侧显示会话或设置。iPad 横竖屏切换或调整窗口宽度时，当前 SSH 连接、终端焦点和滚动位置会保留，远端 PTY 会收到新的行列数。

首版支持 SSH 和跳板机、私钥文件导入、SFTP 上传和下载、已支持格式的文件预览、远端资源监控和内置 [格式化命令输出](terminal-output.md)。保险库密钥保存在系统 Keychain。连接同一局域网内的 SSH 服务器时，系统可能会请求本地网络权限。桌面端的本地 shell、分屏、串口、Telnet、Mosh、ET 和终端扩展未接入此版本。

主机页还提供 VNC 和 RDP，Proxmox VE 面板可打开 QEMU 图形控制台。查看器支持触屏缩放和外接键盘，见 [原生远程桌面](remote-desktop.md)。

在「主机」页面点按「数据库」可浏览表和视图并执行只读查询。参见[数据库工作区](databases.md)。

在设置中可为 [SFTP 文件管理器](file-manager.md#图形模式与终端模式)选择图形模式或终端模式。图形模式下，点按文件即可进入预览。压缩日志和归档沿用[文件管理器的读取限制](file-manager.md#全窗格预览)。
`.pdf` 优先使用 PDFKit，支持滚动翻页、双指缩放和选择文字。`.heic` 和 `.heif` 优先使用 Image I/O 生成缩略图。
系统组件不可用时使用内置渲染器，仍可翻页查看 PDF 或预览 HEIC / HEIF 主图。

## 液态玻璃

使用 iOS 26 或更新的 SDK 构建时，NetDog 默认在 iOS 和 iPadOS 26.0 及以上使用 UIKit 的 `UIGlassEffect`。iPhone 和窄窗口的导航浮在底部安全区上方。iPad 宽窗口把会话和设置切换移到左栏顶部，主机列表留在下方。「添加主机」使用带强调色的玻璃材质。设置页中的「液态玻璃」开关可恢复经典外观。较早的系统和 SDK 使用经典外观。

UIKit 材质只用于界面控件，内容区域保持实底。导航按钮和可访问性语义仍由 MyGo 管理。选择指示条在切换页面时短暂滑动，系统开启「减弱动态效果」后立即更新。「降低透明度」或「增强对比度」会将材质替换成实底，导航位置保持一致。

参考 Apple 的 [Adopting Liquid Glass](https://developer.apple.com/documentation/technologyoverviews/adopting-liquid-glass)、[Materials](https://developer.apple.com/design/human-interface-guidelines/materials)、[Tab bars](https://developer.apple.com/design/human-interface-guidelines/tab-bars)、[Motion](https://developer.apple.com/design/human-interface-guidelines/motion) 和 [Accessibility](https://developer.apple.com/design/human-interface-guidelines/accessibility)，以及 [Build a UIKit app with the new design](https://developer.apple.com/videos/play/wwdc2025/284/) 中的 UIKit 材质示例。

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

安装 `go.mod` 指定的 Go、Xcode 和 iOS 模拟器运行时。要编译原生液态玻璃，请使用 Xcode 26 或更新版本。在项目根目录执行以下命令。

```sh
go run github.com/egoist/mygo/cmd/mygo@v0.10.0 doctor
GOFLAGS=-tags=mygo_nowebview go run github.com/egoist/mygo/cmd/mygo@v0.10.0 devices
GOFLAGS=-tags=mygo_nowebview go run github.com/egoist/mygo/cmd/mygo@v0.10.0 dev -platform ios -device '<模拟器名称或 UDID>'
```

使用 iPhone 和 iPad 模拟器分别检查触屏输入和布局。在 iPad 上连接或启用硬件键盘，再检查快捷键、中文输入法和调整窗口大小后的终端焦点。检查深色和浅色、减弱动态效果、降低透明度、增强对比度，以及 iOS 17 或 18 的经典外观。局域网权限、Keychain 和系统文件选择器也需要在 Apple 平台验证。

```sh
go install -p=1 github.com/egoist/mygo/cmd/mygo@v0.10.0
GOMAXPROCS=1 go run -p=1 ./cmd/netdog-maint package -platform ios/simulator
GOMAXPROCS=1 go run -p=1 ./cmd/netdog-maint package -platform ios
```

模拟器构建输出到 `dist/ios-simulator/`，设备构建输出签名后的 `.ipa` 到 `dist/ios-arm64/`。设备构建需要 Xcode 中配置的 Apple 签名身份和匹配的描述文件。
