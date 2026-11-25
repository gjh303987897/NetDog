# Android 首版

Android 版使用 Go 和 MyGo 原生界面，最低支持 Android 8.0（API 26）。底部导航提供主机、会话和设置页面。SSH 会话占据独立页面，可以保留多个连接并随时切换。

- 在主机页添加 SSH 主机，配置密码、私钥、密钥口令和多级跳板。首次连接会显示服务器指纹，请核对后再信任。设置中的密钥管理支持从系统文件选择器导入私钥。
- 在会话页输入文本后按 **发送**，或用软键盘的回车发送文本并执行。工具栏提供 `Ctrl`、`Esc`、`Tab` 和方向键。需要在远端输入密码时，可用 `•••` 切换输入遮罩。上下拖动终端可查看回滚记录。
- 在已连接的会话中打开 **SFTP** 浏览远端文件、上传和下载。可在设置中为[文件管理器](file-manager.md#图形模式与终端模式)选择图形模式或终端模式。在图形模式下，点选文件可打开全屏预览，支持 Markdown、PDF、HEIC / HEIF、常见图片、代码、JSON、日志、表格和压缩包目录。**系统资源**显示目标机器的 CPU、内存、网络、磁盘和可用的 GPU 信息。
- 在「主机」页面点按「数据库」可浏览表和视图并执行只读查询。参见[数据库工作区](databases.md)。
- 在设置中可安装和管理 `.netdog-plugin` 格式的 WASM 插件。新安装的插件默认停用，权限逐项授权。桌面端 FFmpeg 进度和终端 Markdown 扩展仍待接入 Android 终端。

主机页也可添加 VNC 和 RDP 会话，Proxmox VE 面板可打开 QEMU 图形控制台。触屏操作参见 [原生远程桌面](remote-desktop.md)。

桌面分屏、本地 shell、串口、Telnet、Mosh、ET 和托盘暂未接入 Android。Android 使用 Go VT 模拟器和 MyGo 绘制终端，桌面继续使用 MyGo 的 Ghostty 终端。保险库沿用现有格式，Android 使用存放在系统 Keystore 保护的凭据存储中的安装专属加密密钥。

## 构建和安装

准备 `go.mod` 指定的 Go、JDK 17、Android SDK Platform 36、Build Tools 35.0.0、Android NDK 和 Platform Tools。通过 Android Studio 的 SDK Manager 安装 Android 工具，并设置 `JAVA_HOME` 和 `ANDROID_HOME`。MyGo 会使用 SDK 目录下的 NDK，也接受 `ANDROID_NDK_HOME`。

在 `main` 分支的仓库根目录执行以下命令，生成包含 ARM64、ARMv7 和 x86_64 的 APK 及 AAB。

```sh
go install -p=1 github.com/egoist/mygo/cmd/mygo@v0.10.0
GOMAXPROCS=1 go run -p=1 ./cmd/netdog-maint package -platform android
```

将 `android` 换成 `android/arm64` 可只打包 ARM64。连接开启 USB 调试的设备后，用 ADB 安装 APK。

```sh
"$ANDROID_HOME/platform-tools/adb" install -r dist/android/netdog-0.0.0.apk
```

安装包位于 `dist/android/`。未配置 Android 签名密钥时，MyGo 使用调试密钥签名，适用于本地安装测试。
