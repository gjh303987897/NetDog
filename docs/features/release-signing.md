# 发布、签名与更新

本地交叉编译 Windows/macOS 便携包及 Linux AppImage/Flatpak 使用
`go run ./cmd/netdog-build`，参见 [本地交叉编译](local-cross-build.md)。
该入口禁用自更新与发布签名；以下流程用于正式签名和更新发布。

## 更新签名

NetDog 默认构建未配置自更新。启用自更新时，在 `mygo.json` 的
`updates.publicKey` 填入 NetDog 发布者的 Ed25519 公钥，并使用对应私钥
为更新归档签名。私钥文件 `mygo-update.key` 不入库。

打包环境必须配置：

- `MYGO_UPDATER_PRIVATE_KEY`：私钥内容。
- `updates.github` 可设为 `gjh303987897/NetDog`，也可用 `updates.url` 指定发布源。

发布顺序：

1. 更新 `mygo.json` 和 `CHANGELOG.md` 的版本。
2. 运行 `go test -race ./...`、`go vet ./...` 和
   `go run ./cmd/netdog-maint package`。
3. 上传签名归档、增量和 `update-<target>.json`。
4. 在旧版本验证检查、下载、校验、安装和失败回滚。

私钥轮换前发布的客户端只信任旧公钥，因此轮换需要保留一个使用旧公钥签名的
桥接版本。撤销版本时，从更新源移除该版本并将最新可用版本恢复到清单。

打包入口会执行原生架构检查，并为 MyGo 构建加入 `mygo_nowebview`。
`mygo.json` 的 `linux.webview: false` 同时移除 Linux 包的 WebKitGTK 依赖；
请勿只改构建标签而遗漏安装包元数据。
Linux 包同时声明 Ayatana AppIndicator 依赖，避免安装后托盘因缺少共享库而降级。

[GitHub Actions 手动构建](local-cross-build.md#在-github-actions-手动构建)提供便携桌面包。
正式签名、公证及发布在相应平台的本地环境执行。

```sh
go run ./cmd/netdog-maint set-version vX.Y.Z
go run ./cmd/netdog-maint check-native
go run ./cmd/netdog-maint package
```

将 `vX.Y.Z` 替换为实际发布版本，并手动上传 `dist/` 中的发布产物。
Linux 包需要检查 DEB 依赖并启动解包后的应用。平台签名仍须先配置以下
证书、公证信息，并完成安装验收。

## 平台签名

macOS：

- `macos.signingIdentity`（写入发布分支的 `mygo.json`）。
- `macos.notarize.keychainProfile` 使用 `notarytool store-credentials` 建立。
- 在干净 macOS 用户账户验证 Gatekeeper、安装和卸载。

Windows：

- `MYGO_WINDOWS_CERTIFICATE` 指向 `.pfx`，密码由
  `MYGO_WINDOWS_CERTIFICATE_PASSWORD` 提供。
- 或配置 `windows.signCommand` 使用 Azure Trusted Signing。
- 验证 SmartScreen、快捷方式、文件关联和卸载残留。

## 干净机检查

- 安装、启动、打开本地终端。
- SSH、SFTP、Telnet、Serial、Mosh、ET 各打开一次。
- 检查托盘；Linux 需要 `libayatana-appindicator3`。
- 检查深链 `netdog://settings` 和 `netdog://host/<id>`。
- 升级到新版本并确认配置保留。
- 卸载后确认可执行文件、桌面入口、托盘进程和临时目录被清理。
