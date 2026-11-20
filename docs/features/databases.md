# 数据库工作区

Netcatty 内置只读数据库工作区，支持 PostgreSQL、MySQL、MariaDB 和 SQLite。桌面端入口在侧栏的「数据库」，Android、iOS 和 iPadOS 的入口在「主机」页面。宽窗口并排显示对象列表与结果，窄窗口从列表进入表数据，再用「表和视图」返回。

网络数据库填写服务器、端口、数据库名与账号。默认启用 TLS，并按连接配置中的主机名验证证书。可以选择已经保存在 Netcatty 里的 SSH 主机作为跳板，已有的多级跳板配置会一并使用。数据库认证与 SSH 认证各自独立。保存的连接配置与密码在本机加密，排除在 Gist 同步和保险库导出之外。

SQLite 通过「打开 SQLite 文件」选择本机文件。桌面本地文件管理器选中 `.db`、`.sqlite`、`.sqlite3` 或 `.db3` 时，也会显示「用数据库工作区打开」。移动系统的文件选择器会将文档复制到应用缓存，断开连接时删除副本，每次从文件选择器重新打开。对于启用了 WAL 的数据库，建议先通过数据库工具导出一份独立快照，再将快照传到手机，避免遗漏未写回主文件的数据。

- 搜索并选择表或视图，查看数据、字段类型、可空性及主键。表数据每页最多 100 行，筛选条件在服务器上执行。没有主键的表或视图可能没有稳定的分页顺序。
- 在「SQL 查询」中运行一条 `SELECT`，也支持返回查询结果的 `WITH`。SQL 编辑器提供语法高亮。网络查询使用只读事务，仍应使用仅授予查询权限的数据库账号。SQLite 以只读模式打开并限制修改、附加数据库和加载扩展。网络请求可取消，服务器何时停止仍取决于服务器和驱动。
- 点选一行后可打开记录详情。图表以行顺序为横轴，可以为一个数值列绘制柱状图或折线图。CSV 导出当前结果，包含当前页或当前查询中已经显示的记录。查询最多显示 1,000 行，过长字段会截断，二进制字段显示大小。

## 开发验证

`go test -p=1 ./internal/database` 默认运行 SQLite 和 SQL 检查。设置 `NETCATTY_TEST_POSTGRESQL`、`NETCATTY_TEST_MYSQL` 或 `NETCATTY_TEST_MARIADB` 为本地测试服务的 `host:port` 可运行该引擎的直连和两级 SSH 跳板测试。

用单独的测试实例准备以下数据。PostgreSQL 使用 `postgres` 数据库下的 `netcatty_demo` schema，MySQL 和 MariaDB 使用 `netcatty_demo` 数据库。账号为 `netcatty_demo`，密码为 `fixture-password`，只授予查询权限。

| 对象 | 数据 |
| --- | --- |
| `records` | `id` 为整数主键，`name` 为非空文本，`large` 为可空文本，`binary_data` 为可空二进制 |
| 第一行 | `1`、`100%_yes`、重复 2,000 次的 `界`、两个二进制字节 |
| 第二行 | `2`、`100XYyes`、`NULL`、`NULL` |
| `summary` 视图 | `SELECT id FROM netcatty_demo.records` |
