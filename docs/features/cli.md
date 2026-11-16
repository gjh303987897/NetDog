# 本机 CLI

运行中的 Netcatty 在用户数据目录写入权限为 `0600` 的 `bridge.json`，包含
随机令牌和 localhost 地址。同一二进制提供客户端：

```sh
netcatty cli status
netcatty cli hosts
netcatty cli open edge-1
netcatty cli read
netcatty cli send --enter "uptime"
netcatty cli sftp-list /srv
netcatty cli sftp-read /srv/app/config
netcatty cli markdown README.md
netcatty cli markdown README.md --session=<session-id>
```

桥只监听 `127.0.0.1`，每个请求必须携带随机 Bearer 令牌。当前覆盖状态、主机、
终端读取/发送、Markdown 预览和 SFTP 读取；应用退出时桥关闭。
`markdown` 由 CLI 读取调用目录下的本地 UTF-8 文件（最多 256 KiB），在当前会话中
显示原生预览。本地终端会设置 `NETCATTY_SESSION` 用于选择会话；
未设置且未传 `--session` 时使用应用当前活动会话。
该命令需要默认 `markdown-preview` 插件处于运行状态，详见
[默认终端插件](default-plugins.md)。远程文件可使用终端工具栏的 SFTP 读取入口。

## MCP stdio

同一二进制提供 MCP stdio 服务，复用桥和令牌：

```json
{"command":"netcatty","args":["mcp"]}
```

暴露状态、主机、打开、终端读取/发送及 SFTP 读取工具。MCP 不直接读取
vault 文件，也不返回密码或私钥。
