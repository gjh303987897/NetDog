# 插件源代码

**架构硬性要求：所有现有和后续新增的 Netcatty 插件都必须以 WASM 运行。**
默认插件、官方插件、第三方插件和手动部署的本地插件均遵守这一要求。
不得增加原生 Go 插件、动态库插件、进程插件或原生执行回退路径。
“内置”身份仅影响分发与宿主管理策略，不豁免 WASM 沙箱要求。

此目录统一存放 Netcatty 的插件实现，每个插件使用独立子目录：

```text
plugins/
├── ffmpeg-log/
│   ├── ffmpeg.go
│   ├── ffmpeg_test.go
│   ├── plugin.json
│   └── guest/main.go
├── markdown-preview/
│   ├── markdown.go
│   ├── markdown_test.go
│   ├── plugin.json
│   └── guest/main.go
├── git-status/
│   ├── git.go
│   ├── plugin.json
│   └── guest/main.go
├── docker-ps/
│   ├── docker.go
│   ├── plugin.json
│   └── guest/main.go
└── examples/
    └── counter/
        ├── main.go
        └── plugin.json
```

所有插件均以 WASM 执行。默认插件用 Go 编写，
通过各自的 `guest/` 入口编译成 WASI 模块，导出统一的 `netcatty_call`。
主程序通过 WASM 调用编译后的模块。

从仓库根目录生成默认插件：

```sh
go run ./cmd/netcatty-plugin build-defaults
go run ./cmd/netcatty-plugin build-defaults -check
```

生成的模块、含 SHA-256 的清单及源码指纹位于
`internal/plugins/builtin/modules/`，需与源码一起提交。注册表通过 `go:embed`
将模块内嵌进应用，管理器通过与第三方插件相同的 Extism/WASM 沙箱加载。
修改默认插件源码、SDK 或构建逻辑后必须重新生成；原生检查和测试会拒绝过期产物。
用户安装应用后无需 Go 编译器或额外的 WASM 运行时。

插件只处理宿主提供的文本，终端观察、文件读取和原生界面挂载由 `internal/app`
完成。默认插件仅获得宿主固定授予的 `ui` 权限。
使用方法见 [默认插件说明](../docs/features/default-plugins.md)。

`examples/counter` 是使用 `sdk/plugin` 的 WASM 插件示例。
编译、打包和安装命令见 [WASM 插件指南](../docs/features/wasm-plugins.md)。

后续插件的实现及其单元测试放在此目录中；运行时、安装器、授权和通用 SDK
分别维护在 `internal/plugins/`、`cmd/netcatty-plugin/` 和 `sdk/plugin/`。
新增默认插件还需更新构建列表和宿主注册表，放入源码文件夹本身不会自动执行代码。
必须提供 WASM guest 入口、生成产物以及执行真实 WASM 的集成测试。
插件纯逻辑可以使用原生单元测试，应用运行时必须通过沙箱调用编译后的模块。
第三方安装包使用相同的 WASM 调用协议，并遵循用户显式启用和授权规则。

这里是仓库源码目录。第三方插件包可写入 `dist/plugins/` 等输出目录；
用户安装的插件保存在 MyGo 用户数据目录下的 `plugins/`，与此目录分开。

从仓库根目录运行插件相关测试：

```sh
go test ./plugins/... ./internal/plugins/...
```
