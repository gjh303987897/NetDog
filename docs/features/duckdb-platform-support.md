# DuckDB 平台支持

Netcatty 在应用进程内以只读方式打开 `.duckdb` 和 `.ddb` 文件。Go 驱动通过 cgo 调用 DuckDB 原生库。项目锁定的 `duckdb-go-bindings v0.20000.0` 默认只为 Linux AMD64／ARM64、macOS AMD64／ARM64 和 Windows AMD64 链接其预编译静态库。支持这些目标的桌面安装包可以通过 `netcatty-build -duckdb` 启用 DuckDB。使用默认打包选项生成的纯 Go 构建也不包含 DuckDB。参见 [Go 绑定的发布清单](https://github.com/duckdb/duckdb-go-bindings/blob/v0.20000.0/duckdb-release.json)和[数据库打包命令](databases.md#打包-duckdb)。

| 目标 | 暂未集成的原因与所需工作 |
| --- | --- |
| Windows ARM64 | DuckDB v2.0.0 提供 ARM64 原生库，但 Go 绑定不会自动选用它。需要将与 Windows ARM64 工具链兼容的原生库接入 Netcatty 构建，在 ARM64 上验证安装包后再启用 `-duckdb`。参见 [DuckDB v2.0.0 发布文件](https://github.com/duckdb/duckdb/releases/expanded_assets/v2.0.0)。 |
| Android | MyGo v0.10.0 已启用 cgo。需要用 Android NDK 为每个发行 ABI 构建 DuckDB 原生库，再接入应用的链接与打包。参见 [MyGo 的 Android 构建代码](https://github.com/egoist/mygo/blob/v0.10.0/cmd/mygo/android.go)。 |
| iOS／iPadOS | MyGo v0.10.0 已启用 cgo。ARM64 真机和 ARM64 模拟器使用不同的 SDK，需要分别构建对应的 DuckDB 原生库，并验证最终 App 的链接与运行。参见 [MyGo 的 iOS 构建代码](https://github.com/egoist/mygo/blob/v0.10.0/cmd/mygo/ios.go)。 |

当前构建未集成 DuckDB 时，「数据库 → 添加数据库 → 数据库引擎」仍会显示灰色的「DuckDB（暂不支持）」，无法选中。已保存的 DuckDB 连接仍会列在工作区，连接按钮处于禁用状态。集成了 DuckDB 的桌面版本可以正常选择该引擎并打开数据库文件。
