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
```

桥只监听 `127.0.0.1`，每个请求必须携带随机 Bearer 令牌。当前覆盖状态、主机、
终端读取/发送和 SFTP 读取；应用退出时桥关闭。

## MCP stdio

同一二进制提供 MCP stdio 服务，复用桥和令牌：

```json
{"command":"netcatty","args":["mcp"]}
```

暴露状态、主机、打开、终端读取/发送及 SFTP 读取工具。MCP 不直接读取
vault 文件，也不返回密码或私钥。
