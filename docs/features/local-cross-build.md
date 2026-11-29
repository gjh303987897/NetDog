# 桌面交叉编译与打包

可直接在本地运行 Go 打包命令：

```sh
go run -p=1 ./cmd/netdog-build
```

默认目标取决于构建主机。产物写入 `dist/cross/<版本>/`。

| 目标 | 构建主机 | 产物 |
| --- | --- | --- |
| Windows x86_64（Go `amd64`） | Linux、macOS、Windows | `netdog-<版本>-windows-amd64.zip` |
| Windows ARM64 | Linux、macOS、Windows | `netdog-<版本>-windows-arm64.zip` |
| macOS Intel x86_64 | macOS | `netdog-<版本>-darwin-amd64.tar.gz` |
| macOS Apple Silicon ARM64 | macOS | `netdog-<版本>-darwin-arm64.tar.gz` |
| Linux x86_64 | Linux | `netdog-<版本>-linux-amd64.AppImage`、`.flatpak` |
| Linux ARM64 | Linux | `netdog-<版本>-linux-arm64.AppImage`、`.flatpak` |

这里的 x86 指 64 位 x86_64，ARM 指 ARM64；MyGo 不支持 32 位 x86/ARM。
Windows ZIP 包含 GUI 可执行文件和 `ghostty-vt.dll`；macOS 压缩包包含完整的
`NetDog.app` 和 `libghostty-vt.dylib`。Linux 两种格式都包含
`libghostty-vt.so`，安装后不再下载终端引擎。

`SHA256SUMS` 记录所有发布文件的 SHA-256；`manifest.json` 记录版本、目标、
格式、大小和哈希。校验命令：

```sh
cd dist/cross/0.0.0
sha256sum -c SHA256SUMS
```

## 在 GitHub Actions 手动构建

工作流进入默认分支后，有仓库写权限的用户可以在 GitHub 选择
**Actions → Build Desktop Packages → Run workflow**，选定分支后点击按钮启动。
推送代码不会触发构建。

在该次运行的 **Artifacts** 下载并分别解压两个归档。文件名包含构建所用的提交哈希，
产物保留 14 天。每组各自上传，另一个任务失败时仍可下载已经成功上传的产物。

| 归档前缀 | 内容 |
| --- | --- |
| `netdog-windows-linux-` | x86_64 与 ARM64 的 Windows 便携 ZIP、Linux AppImage 与 Flatpak，共 6 个包 |
| `netdog-macos-` | Intel 与 Apple Silicon 的 `.tar.gz`，各含一个 `NetDog.app` |

每组都包含 `manifest.json` 和 `SHA256SUMS`。在各自的解压目录中执行
`shasum -a 256 -c SHA256SUMS` 校验。GitHub 的归档解压后，先用
`chmod +x` 恢复 AppImage 的执行权限，再运行应用。参见下方的运行示例。

## 构建环境

- Go 版本满足项目的 `go.mod`，当前为 Go 1.27.4。
- 在 Linux x86_64 或 ARM64 主机上生成 Linux 包，安装宿主架构的
  `appimagetool`、`mksquashfs` 和 `flatpak`。
- 在安装了 Xcode 或其命令行工具的 macOS 主机上生成 macOS 包，
  MyGo 需要 Swift 编译 NetDog 的 Apple 文件预览模块。
- 首次构建需要网络下载 Go 依赖、MyGo CLI 和按 SHA-256 校验的 Ghostty 库。
- Go 可执行文件以 `CGO_ENABLED=0` 交叉编译，无需目标平台的 C 编译器或 QEMU。

Debian/Ubuntu 安装打包工具：

```sh
sudo apt-get update
sudo apt-get install -y flatpak squashfs-tools desktop-file-utils file curl
```

在 x86_64 Linux 上安装固定版本的 AppImage 工具：

```sh
mkdir -p "$HOME/.local/bin"
curl -fL --retry 3 \
  https://github.com/AppImage/appimagetool/releases/download/1.9.1/appimagetool-x86_64.AppImage \
  -o "$HOME/.local/bin/appimagetool"
chmod +x "$HOME/.local/bin/appimagetool"
export PATH="$HOME/.local/bin:$PATH"
```

ARM64 构建主机改用同一版本的 `appimagetool-aarch64.AppImage`。
这里选择的是**构建主机**的工具架构，目标架构由脚本的 `ARCH` 参数传给工具。
脚本设置 `APPIMAGE_EXTRACT_AND_RUN=1`，构建时不依赖 FUSE 挂载。

MyGo CLI 自动取自项目依赖中的精确版本，不需要提前安装全局 `mygo` 命令。

## 构建资源限制

NetDog 的本地跨平台打包、`netdog-maint package` 和默认 WASM 插件构建共享一把工作目录锁。
同一工作目录里已有构建时，第二条命令会立即返回。跨平台打包逐个构建和打包目标，默认最多运行一个 Go 编译任务，AppImage 压缩和 Android Gradle 也沿用该并发数。编译临时文件放在仓库所在文件系统的 `.mygo/` 目录。

每次执行默认限时 30 分钟。超时或按 `Ctrl+C` 会停止构建命令和它启动的子进程。可以用 `NETDOG_BUILD_TIMEOUT` 调整总时间，用 `NETDOG_BUILD_JOBS` 调整并发。子进程的 Go 运行时内存目标为 768 MiB，由 Go 垃圾回收器管理。

直接调用 `go build`、`go test` 或 `mygo build` 时，可以用环境变量限制这些命令自己的并发。下列示例只执行指定平台并限制启动包装器的 Go 编译并发：

```sh
GOMAXPROCS=1 NETDOG_BUILD_TIMEOUT=15m go run -p=1 ./cmd/netdog-build -targets windows/amd64
```

## 常用命令

先查看计划，不执行构建、不要求已安装打包工具：

```sh
go run -p=1 ./cmd/netdog-build -dry-run
```

指定版本和输出目录：

```sh
go run -p=1 ./cmd/netdog-build -version v1.2.3 -out dist/cross
```

在 macOS 主机上运行以下命令可以打包 Windows 和 macOS。

```sh
go run -p=1 ./cmd/netdog-build \
  -targets windows/amd64,windows/arm64,darwin/amd64,darwin/arm64
```

只生成 Linux Flatpak，或只生成 AppImage：

```sh
go run -p=1 ./cmd/netdog-build -targets linux/amd64,linux/arm64 -linux-formats flatpak
go run -p=1 ./cmd/netdog-build -targets linux/amd64,linux/arm64 -linux-formats appimage
```

指定工具位置：

```sh
go run -p=1 ./cmd/netdog-build \
  -appimagetool /path/to/appimagetool \
  -flatpak /usr/bin/flatpak
```

AppImage 工具默认联网获取对应架构的 Type 2 runtime。离线打包时可以提前准备
`runtime-x86_64` 和 `runtime-aarch64`，并指定：

```sh
go run -p=1 ./cmd/netdog-build -appimage-runtime-dir /path/to/runtimes
```

`-flatpak-runtime-version` 可覆盖默认 `org.freedesktop.Platform` 的 `25.08`
分支。Flatpak 打包使用已经交叉编译的程序，直接完成 finalize、export、bundle，
不执行目标程序；构建主机不需要安装目标架构的 Flatpak SDK/runtime。

## 安装与运行边界

AppImage：

```sh
chmod +x netdog-1.2.3-linux-amd64.AppImage
./netdog-1.2.3-linux-amd64.AppImage
```

AppImage 包含应用与终端库，GTK 3、图形驱动和 glibc 仍由宿主 Linux 提供。
托盘还需要 Ayatana AppIndicator。运行要求与原生 Linux 版本一致；
该格式不会将整个 GTK 运行时打入包内。

Flatpak：

```sh
flatpak remote-add --user --if-not-exists flathub https://flathub.org/repo/flathub.flatpakrepo
flatpak install --user ./netdog-1.2.3-linux-amd64.flatpak
flatpak run app.netdog.desktop
```

GTK 3 由 Freedesktop runtime 提供。首次安装需要从 Flathub 安装相应 runtime；
单文件 `.flatpak` 不包含整个 runtime。包默认允许网络、Wayland/X11、GPU、
SSH Agent、用户主目录和托盘服务，以支持 SSH/SFTP 与文件导入导出。
这些是宿主应用的 Flatpak 权限，WASM 插件仍使用原有的独立授权机制。

Flatpak 内的本地终端在沙箱中运行，系统上的 Mosh/ET 等额外客户端不会自动
进入沙箱；串口设备不默认开放。沙箱中的托盘支持还取决于 runtime 是否包含
AppIndicator 库以及桌面环境的支持。

macOS 产物为 `.app` 压缩包，Windows 产物为便携 ZIP。此入口不生成 DMG、
Windows 安装向导，不做平台签名或公证。正式签名和安装包继续使用
`go run ./cmd/netdog-maint package`，参见 [发布与签名](release-signing.md)。

## 版本与构建隔离

构建先复制应用源码到临时目录，在副本中设置版本、禁用签名配置和自动更新。
`mygo.json`、本地更新私钥和原有构建产物不受失败的中间构建影响。
成功后整体替换 `dist/cross/<版本>/`，因此指定较少目标再次构建同一版本时，
该版本目录将只保留本次选择的产物。其他版本目录不受影响。

此入口的包不启用 MyGo 自更新，不生成更新签名、增量或更新清单，
也不读取 `mygo-update.key`，适合本地测试与手动分发；Flatpak 更新由包管理器负责。
正式发布仍需在对应平台验收启动、终端、图形、签名及安装行为。

工具参考：[MyGo 构建与分发](https://mygo.egoist.dev/docs/distribution)、
[appimagetool](https://github.com/AppImage/appimagetool)、
[Flatpak 命令参考](https://docs.flatpak.org/en/latest/flatpak-command-reference.html)。
