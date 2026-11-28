# 原生远程桌面

NetDog 在 Windows、macOS、Linux、Android、iOS 和 iPadOS 共用 MyGo
远程桌面查看器。VNC、Proxmox VE 的 QEMU 控制台和 RDP 都在独立的会话标签内打开，可与终端、数据库和 Proxmox 管理会话切换。

## VNC

桌面端从侧栏打开 **VNC**，移动端从 **主机 → VNC** 进入。选择 **新建 VNC 连接**，
填写主机名或 IP、端口和服务器要求的密码。保存后直接点击列表中的连接即可登录，
NetDog 会使用保险库中加密保存的密码。已保存的 VNC 连接会出现在这个列表里。

默认端口是 `5900`。支持 RFB 3.3、3.7、3.8 的无密码和标准 VNC 密码认证，
以及 Raw、CopyRect、Hextile、ZRLE 编码。VNC 服务器需要启用其中一种认证方式。

直连 VNC 的流量不加密。通过内网跳板访问时，在表单里选择一个已保存的
SSH 主机。NetDog 校验 SSH 主机密钥，并由最后一跳连接 VNC 地址和端口。
从最后一跳到 VNC 服务的这一段仍是普通 VNC。

## Proxmox VE

打开 **Proxmox VE → 虚拟机和容器 → QEMU 虚拟机 → 打开原生控制台**。
使用已有的 PVE API Token、HTTPS 证书信任和可选的 SSH 跳板。给对应用户和
Token 授予 `/vms/<VMID>` 上的 `VM.Console` 权限。清单的只读角色可保留，
控制台权限可以单独授予。

每次连接会向 PVE 获取临时票据，并在同一个 HTTPS 入口建立加密 WebSocket。
QEMU 原生控制台使用虚拟机的显示设备，安装系统和查看启动画面时也可使用。
LXC 容器可以在 NetDog 中打开原生终端控制台。SPICE 使用 PVE 自身的入口。配置细节见 [Proxmox VE](proxmox.md)。

## RDP

在 **主机 → 新建主机** 选择 **RDP**，填目标主机名或 IP、账号、密码
和需要时的 Windows 域。也可以在用户名中填写 `DOMAIN\username`。默认
端口是 `3389`。服务器须启用网络级别身份验证（NLA）。**测试连接**验证
服务器身份和 NLA，打开会话时才启动图形桌面。

默认使用系统信任的 CA 校验证书和主机名。如果服务器使用自签名证书，
在 **服务器证书 SHA-256** 中填入从管理员处核对的证书指纹。填入指纹后，
连接校验服务器证书是否与该指纹一致。初版提供直连和单屏显示，
音频、磁盘重定向、RD Gateway 和多显示器暂未开放。

## 操作与验证

- 查看器支持适应窗口、缩放、全屏、鼠标和键盘输入。触屏可双指缩放，
  放大后可拖动画面，也可用工具栏发送右键、文本和常用按键。
- 运行中的会话在网络中断后会自动尝试重连，也可手动点击 **重新连接**。
  保存的 VNC 和 RDP 密码沿用保险库的凭据加密。
- 本地测试覆盖 x11vnc 的密码认证和画面刷新、真实 SSH 路由、PVE 的 HTTPS
  票据和 WebSocket，以及测试服务上的 RDP NLA 登录、画面和输入。
- Linux x64、Windows x64 和 ARM64、macOS Intel 和 Apple Silicon
  已成功编译。Android 验证了 ARM64 应用库，iOS 验证了 ARM64 协议包编译。
- 本地 FreeRDP Shadow 3.15 已验证 NLA、会话激活、画面和输入。Windows RDP
  主机、实际 PVE 集群和移动端真机仍需联调。
