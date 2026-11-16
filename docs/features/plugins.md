# 插件迁移：仅支持 WASM

Netcatty 的所有插件，包括随应用分发的默认插件，均通过 Extism/WASM
沙箱运行，并通过声明式协议输出 MyGo 原生界面。

原有本地进程插件已停止支持。包含 `command` / `args`、使用 `process` /
`builtin` 运行时或缺少 `runtime` 的旧清单无法加载，也不会执行任何进程命令。
旧插件目录保留在磁盘上，但不会出现在可运行插件列表中。

迁移旧插件需要：

1. 将实现编译为 WASM，导出 `netcatty_call` 并使用版本 1 调用协议。
2. 将清单设置为 `runtime: "wasm"`，声明 `apiVersion`、入口模块、校验和及权限。
3. 将界面改为宿主支持的原生节点；文件、网络或进程操作没有直接兼容接口，
   需要按现有宿主能力重新设计。
4. 打包并安装 `.netcatty-plugin`，由用户重新启用、授权和启动。

协议、Go SDK 示例、打包命令及沙箱边界见 [WASM 插件指南](wasm-plugins.md)。
默认插件的源码、预编译及内嵌分发方式见 [默认终端插件](default-plugins.md)。
