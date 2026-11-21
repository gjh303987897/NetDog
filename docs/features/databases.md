# 数据库工作区

Netcatty 内置只读数据库工作区。桌面端入口在侧栏的「数据库」，Android、iOS 和 iPadOS 的入口在「主机」页面。宽窗口并排显示对象列表与结果，窄窗口从列表进入数据，再用列表按钮返回。

| 引擎 | 使用方式 |
| --- | --- |
| PostgreSQL、MySQL、MariaDB | 添加服务器连接，填写数据库名和账号。 |
| Oracle | 添加服务器连接，填写服务名和 Oracle 数据库账号。TLS 连接填写监听器的 TCPS 端口。 |
| SQL Server | 添加服务器连接，填写数据库名、端口和 SQL Server 登录账号。账号必须只授予查询权限。 |
| MongoDB | 添加单个服务器地址和数据库名，可指定认证数据库。工作区列出集合和视图，支持分页查看扩展 JSON 和按字段等值筛选。 |
| Redis | 添加服务器地址，可填写 ACL 用户和密码。数据库编号默认 `0`。工作区可搜索键、查看键类型、剩余有效期和常见数据类型的值。 |
| SQLite | 打开本机数据库文件。 |
| DuckDB | 在支持 DuckDB 的桌面构建上打开本机 `.duckdb` 或 `.ddb` 文件。 |

网络连接默认启用 TLS，并验证服务器证书。可以选择已经保存在 Netcatty 里的 SSH 主机作为跳板，已有的多级跳板配置会一并使用。数据库认证与 SSH 认证各自独立。保存的连接配置与密码在本机加密，排除在 Gist 同步和保险库导出之外。MongoDB 和 Redis 首版使用单个连接地址。

SQLite 通过「打开 SQLite 文件」选择本机文件。桌面本地文件管理器选中 `.db`、`.sqlite`、`.sqlite3` 或 `.db3` 时，也会显示「用数据库工作区打开」。移动系统的文件选择器会将文档复制到应用缓存，断开连接时删除副本，每次从文件选择器重新打开。对于启用了 WAL 的数据库，建议先通过数据库工具导出一份独立快照，再将快照传到手机，避免遗漏未写回主文件的数据。

- 搜索并选择表或视图，查看数据、字段类型、可空性及主键。表数据每页最多 100 行，筛选条件在服务器上执行。没有主键的表或视图可能没有稳定的分页顺序。
- 在「SQL 查询」中运行一条 `SELECT`，也支持返回查询结果的 `WITH`。SQL 编辑器提供语法高亮。PostgreSQL、MySQL、MariaDB 和 Oracle 使用只读事务，SQL Server 依靠数据库账号权限限制写入。SQLite 和 DuckDB 以只读模式打开。DuckDB 还关闭了外部文件访问和扩展自动加载。网络请求可取消，服务器何时停止仍取决于服务器和驱动。
- 点选一行后可打开记录详情。图表以行顺序为横轴，可以为一个数值列绘制柱状图或折线图。CSV 导出当前结果，包含当前页或当前查询中已经显示的记录。查询最多显示 1,000 行，过长字段会截断，二进制字段显示大小。
- MongoDB 筛选接受 `{"status":"running"}` 或 `{"_id":{"$oid":"5f93b4f7aaec7debbd806b98"}}` 这样的 JSON 对象。选中结果再打开「行详情」可以阅读格式化文档。
- Redis 键搜索按字面匹配，扫描有上限。值预览支持字符串、列表、哈希、集合、有序集合和流。列表和有序集合可翻页，哈希、集合和流显示有限条目。TTL 在打开或刷新键时读取。

## 打包 DuckDB

Linux 和 macOS 的 AMD64／ARM64 以及 Windows AMD64 可以打包 DuckDB。未集成 DuckDB 的版本会在「添加数据库」的引擎列表显示不可选的「DuckDB（暂不支持）」。各平台限制见 [DuckDB 平台支持](duckdb-platform-support.md)。

```sh
CGO_ENABLED=1 go run -p=1 -tags mygo_nowebview .
```

用 `netcatty-build` 生成带 DuckDB 的安装包时，指定 `-duckdb` 和目标平台。例如在 Linux AMD64 上执行：

```sh
go run -p=1 ./cmd/netcatty-build -duckdb -targets linux/amd64 -linux-formats appimage
```

跨目标构建需要指定相应的 C 工具链，可使用 `NETCATTY_DUCKDB_CC_LINUX_ARM64` 等按目标设置的环境变量。Windows 需要 MinGW 工具链。

## 开发验证

`go test -p=1 ./internal/database` 运行 SQLite 和查询检查。在受支持的桌面系统上设置 `CGO_ENABLED=1` 可一并验证 DuckDB。将 `NETCATTY_TEST_POSTGRESQL`、`NETCATTY_TEST_MYSQL`、`NETCATTY_TEST_MARIADB`、`NETCATTY_TEST_ORACLE`、`NETCATTY_TEST_SQLSERVER`、`NETCATTY_TEST_MONGODB` 或 `NETCATTY_TEST_REDIS` 设为本地测试服务的 `host:port`，可运行该引擎的直连和两级 SSH 跳板测试。

用单独的测试实例准备以下数据。PostgreSQL 使用 `postgres` 数据库下的 `netcatty_demo` schema，MySQL 和 MariaDB 使用 `netcatty_demo` 数据库。账号为 `netcatty_demo`，密码为 `fixture-password`，只授予查询权限。

| 对象 | 数据 |
| --- | --- |
| `records` | `id` 为整数主键，`name` 为非空文本，`large` 为可空文本，`binary_data` 为可空二进制 |
| 第一行 | `1`、`100%_yes`、重复 2,000 次的 `界`、两个二进制字节 |
| 第二行 | `2`、`100XYyes`、`NULL`、`NULL` |
| `summary` 视图 | `SELECT id FROM netcatty_demo.records` |

新引擎的网络测试也使用账号 `netcatty_demo` 和密码 `fixture-password`。Oracle 在 `FREEPDB1` 服务的 `NETCATTY_DEMO` schema 测试 `RECORDS`，SQL Server 在 `netcatty_demo` 数据库测试 `dbo.records`。两者需要整数主键 `id` 和文本列 `name`，插入 `100%_yes` 和 `100XYyes` 两行。MongoDB 在 `admin` 认证，在 `netcatty_demo.records` 放入 `name` 分别为 `hello` 和 `world` 的两条文档。Redis 在数据库 `0` 放入带过期时间的字符串键 `fixture:[exact]*`（值为 `hello`）和永久列表 `fixture:list`（依次存放 `hello` 和 `world`）。
