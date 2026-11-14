# 发布、签名与更新

## 更新签名

更新归档使用 Ed25519 私钥签名，公钥在 `mygo.json` 的
`updates.publicKey`。私钥文件 `mygo-update.key` 不入库。

CI 必须配置：

- `MYGO_UPDATER_PRIVATE_KEY`：私钥内容。
- 更新源选择 `updates.github` 或 `updates.url`。

发布顺序：

1. 更新 `mygo.json` 和 `CHANGELOG.md` 的版本。
2. 运行 `go test -race ./...`、`go vet ./...` 和
   `go run ./cmd/netcatty-maint package`。
3. 上传签名归档、增量和 `update-<target>.json`。
4. 在旧版本验证检查、下载、校验、安装和失败回滚。

私钥轮换前发布的客户端只信任旧公钥，因此轮换需要保留一个使用旧公钥签名的
桥接版本。撤销版本时，从更新源移除该版本并将最新可用版本恢复到清单。

打包入口会执行原生架构检查，并为 MyGo 构建加入 `mygo_nowebview`。
`mygo.json` 的 `linux.webview: false` 同时移除 Linux 包的 WebKitGTK 依赖；
请勿只改构建标签而遗漏安装包元数据。
Linux 包同时声明 Ayatana AppIndicator 依赖，避免安装后托盘因缺少共享库而降级。

`.github/workflows/build.yml` 从版本标签或手动输入设置 MyGo 版本，生成并
保存构建产物，检查 Linux DEB 依赖并启动解包后的应用。此工作流不会自动
发布 GitHub Release。平台签名仍须先配置以下证书、公证信息，不能把上传
Actions artifact 当作签名或安装验收。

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
- 检查深链 `netcatty://settings` 和 `netcatty://host/<id>`。
- 升级到新版本并确认配置保留。
- 卸载后确认可执行文件、桌面入口、托盘进程和临时目录被清理。
