# 导入 OpenSSH 客户端配置

在主机列表中打开“导入 SSH 配置”。桌面端可以直接读取 `~/.ssh/config`，也可以选取文件。
Android、iOS 和 iPadOS 通过系统文件选择器打开一份独立的配置文件。预览会显示主机别名、
连接地址、账号、跳板链和需要配置的密钥路径。确认后将所选主机和依赖的跳板机添加到主机库。
地址、账号、端口和跳板链相同的同名主机会被复用，重新导入不会重复添加。

导入支持 `Host`、`HostName`、`User`、`Port`、`ProxyJump`，以及 `Match all`、
`Match host` 和 `Match originalhost`。通配的 `Host` 行为已有别名提供设置。
连接字段按 OpenSSH 的先出现者优先规则解析。桌面端可以通过 `Include` 读取配置文件目录内
的子文件，按文件名顺序展开通配。移动端可导入一份已合并的配置文件，建议为各主机写明 `User`。

预览会按主机标注 `IdentityFile`，包括跳板机各自的密钥路径。可以通过密钥管理选取所需私钥并绑定到相应主机。
参见[密钥文件导入指南](ssh-key-files.md)。
导入只保存连接字段和跳板关系。主机密钥验证、认证设置和端口转发由 Netcatty 管理。
依赖 `ProxyCommand`、动态主机名规范化或会影响连接设置的其他 `Match` 条件时，预览会给出原因。
解析只读取配置数据，跳板链通过 Netcatty 的 [Go SSH 传输](ssh-jump-hosts.md)建立。
