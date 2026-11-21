# 默认终端插件

Netcatty 桌面版随应用提供 `ffmpeg-log`、`markdown-preview`、`git-status` 和 `docker-ps` 四个 WASM 插件，首次启动自动启用。
它们通过插件管理器注册、启停和持久化，界面使用 MyGo 原生控件。
无需额外下载安装包、Node.js 或浏览器。

所有后续新增的默认插件也必须使用 WASM；随应用分发不豁免沙箱要求。
新增实现需提供 guest 入口、构建与注册配置、生成产物和真实 WASM 集成测试。
完整约束见 [WASM 插件架构要求](wasm-plugins.md#架构要求)。

## 源代码位置

插件源代码集中在仓库根目录的 `plugins/`：

- `plugins/ffmpeg-log/`：FFmpeg 进度解析、视图协议输出和单元测试。
- `plugins/markdown-preview/`：Markdown 内容处理、视图协议输出和单元测试。
- `plugins/git-status/`：Git 工作区状态的终端 Lens。
- `plugins/docker-ps/`：Docker 容器清单的终端 Lens。
- `plugins/examples/counter/`：第三方 WASM 插件开发示例。

各自的 `guest/main.go` 是 WASM 入口。默认插件的注册表位于
`internal/plugins/builtin/catalog.go`；运行时、安装和授权
保留在 `internal/plugins/`，通用 SDK 保留在 `sdk/plugin/`。
仓库源码目录与 MyGo 用户数据目录中的插件安装目录分开。

## 管理默认插件

在侧栏 **插件 / Plugins** 中可以查看标记为 **内置 WASM / Bundled WASM** 的插件。

- `netcatty.ffmpeg-log`
- `netcatty.markdown-preview`
- `netcatty.git-status`
- `netcatty.docker-ps`

关闭启用开关会立即停止插件并清理对应终端面板；再次启用会自动启动。
详情中的 **停止 / Stop** 仅停止当前实例，启用状态保留，下次启动应用会重新启动。
删除操作需要页面内确认，删除选择会保留到下次启动。
点击 **恢复默认插件 / Restore defaults** 可以恢复已删除的默认插件；
已存在但被停用的插件保持停用，其他正在运行的插件不会因此重启。
默认插件的 WASM 字节码随主程序内嵌，删除只移除注册记录，不会缩小可执行文件。

所有插件的运行时标识均为 `wasm`，默认插件与第三方插件使用同一个
Extism/WASM 沙箱。默认插件获得宿主固定授予的 `ui` 权限，不获得目录、
网络、存储或凭据访问。磁盘清单不能自称内置或注册原生模块，
第三方安装包也不能占用上述保留 ID，即使用户已删除对应默认插件。
第三方插件的安装、启用和授权规则见 [WASM 插件指南](wasm-plugins.md)。

## 构建与分发

从仓库根目录运行：

```sh
go run ./cmd/netcatty-plugin build-defaults
go run ./cmd/netcatty-plugin build-defaults -check
go build -tags mygo_nowebview -o netcatty-native .
```

构建工具以 `GOOS=wasip1 GOARCH=wasm` 和 `-buildmode=c-shared` 编译默认插件的 guest，
把模块及含校验和的清单写入 `internal/plugins/builtin/modules/`。
主程序通过 `go:embed` 携带这些文件；启动时校验并在沙箱内实例化，
不会运行插件的原生 Go 实现。模块不依赖桌面 CPU 架构。
修改默认插件源码或 SDK 后需要重新生成，源码指纹检查防止遗漏更新。

## Git 和 Docker Lens

在桌面版的本地或 SSH 终端执行 `git status` 或 `docker ps`。命令结束、shell 提示符返回后，
对应 WASM 插件从原有输出生成可滚动的 Lens 面板。终端仍可输入，点击工具栏的 **Lens** 可收起或重新展开最近一次结果。

- `git status` 显示输出中的分支，以及已暂存、未暂存、未跟踪和冲突文件。支持英文和简体中文的常规长格式，以及 `-s`、`-sb` 和 `--porcelain=v1`。
- `docker ps` 显示容器名称、ID、镜像、状态和输出中列出的端口。支持默认表格、`-a` / `--all` 和 `--no-trunc`。

Lens 只接收最近 64 KiB 的终端文本。它依赖命令回显和前后相同的 shell 提示符。
管道、自定义 Docker 输出格式、命令出错，以及超出快照边界的结果都保留原始终端显示。
可在插件管理页分别停用 `git-status` 和 `docker-ps`。

## ffmpeg-log

在终端运行正常输出统计日志的 FFmpeg 命令即可，例如：

```sh
ffmpeg -i input.mp4 output.mp4
```

识别到正在处理的任务后，插件自动在该会话的终端上方显示：

- 原生进度条和编码状态。
- 已处理媒体时间、输入总时长和估算百分比。
- 编码速度、估算剩余时间。
- 日志中存在的帧数、FPS、输出大小、码率和质量参数。

支持 FFmpeg 默认统计日志，以及输出到当前终端的 `-progress` 键值日志。
版本横幅、帮助信息和输入文件元数据不会触发进度面板；只有识别到实际统计进度、
`-progress` 报告后才显示。识别到最终统计、任务完成汇总、`progress=end`、
失败或中断标志后，面板与 **FFmpeg** 按钮自动消失。新一轮版本查询也会清除旧任务的面板。
默认日志通常足够；也可使用：

```sh
ffmpeg -i input.mp4 -progress pipe:1 output.mp4
```

终端工具栏常驻 **系统资源 / System resources**，用于开关原生资源面板。
插件按钮按会话内容出现：任务运行时显示 **FFmpeg**，点击可隐藏或展开进度面板，
后续进度更新不会撤销手动隐藏；下一次任务重新显示面板。
卡片右上方 **收起 / Dismiss** 也可以隐藏面板。
会话之间的进度独立，关闭会话会释放观察器和插件会话状态。
原始输出保留在终端中，插件不会启动或修改 FFmpeg 命令。

应用不捆绑 FFmpeg，需要在运行任务的本机或远程机器上安装。
进度来自日志解析，百分比和剩余时间均是估算；裁剪、多输入、循环、倍速等命令
可能使输入时长不同于实际输出时长。缺少总时长时显示不定进度，
缺少完成标志时不能确认任务完成。日志被重定向到文件、关闭统计或隐藏在
全屏程序的备用缓冲区时，观察器可能无法识别任务。
当前每 350 毫秒检查一次终端文本，仅向插件提供最后 64 KiB；
观察器仍需由 MyGo 取得历史文本，长滚动缓冲区会增加快照开销。

## markdown-preview

在当前终端直接运行 `cat README.md`，命令执行完、相同的 shell 提示符返回后，
插件会自动在该终端区域显示渲染后的 Markdown：

```sh
cat README.md
cat "docs/部署说明.md"
```

适用于本地和 SSH 终端。识别单个 `.md`、`.markdown`、`.mdown`、`.mkd`、
`.mkdn` 文件（扩展名不区分大小写），支持引号、转义空格和 `cat -- 文件.md`。
自动模式使用已经输出到终端的内容，不重新执行 `cat`，也不额外建立文件或 SFTP 连接。
WASM 负责命令识别和文档处理，宿主只观察终端文本并呈现原生视图。
预览不会切换当前页面或抢占其他会话的焦点。

点击预览右上角 **显示原始终端 / Show original terminal**，即可恢复原有终端界面并继续输入命令。
存在预览内容时终端工具栏才显示 **Markdown** 按钮，点击可在渲染结果与原始终端之间切换，
并保留文档内容和显示模式。没有预览时不显示此按钮。
原始输出、滚动历史和终端进程始终保留；新的 Markdown `cat` 完成后会展示新的文档。

自动识别依赖终端回显命令，以及命令前后相同、以 `$`、`#`、`>`、`%`、
`❯` 或 `➜` 加空格结尾的提示符（如 `user@host:~$ `、`PS C:\Users\me> `）。
不回显命令、执行前后变化的提示符或全屏程序中无法可靠确认命令边界时，
保留原始终端显示。带管道、重定向、变量展开、多文件或 `cat -n` 等格式化选项的命令
不自动渲染；识别到常见 `cat` / PowerShell 文件读取错误时也保留原样。
文档取自终端文本，因此控制序列已处理，终端自身未保留的空白无法恢复；
文档中出现与 shell 提示符相同的命令行也可能影响识别。上述情况可使用下面的手动入口。

### 手动打开

右键点击终端标签，选择 **打开 Markdown / Open Markdown**，也可以在终端内打开手动预览面板。
输入 Markdown 文件路径后点击 **打开预览 / Open preview**。
本地终端还可以通过 **选择文件 / Choose file** 打开系统文件选择器。
面板支持滚动，关闭预览不会关闭终端、会话或正在运行的任务。

渲染包括标题、粗体、列表、表格和代码块，使用 MyGo 原生 Markdown 渲染器。
预览按会话隔离，不使用 HTML 或 WebView，也不会自动下载图片或远程资源。
仅接受 UTF-8 文本，单个文档最多 256 KiB。

路径处理：

- 本地终端：支持绝对路径和 `~/`；相对路径使用终端通过 OSC 7 报告的目录，
  未报告时使用本地用户主目录。
- SSH 终端：由宿主在用户点击打开后建立 SFTP 连接读取文件，
  复用主机凭据、主机密钥验证和跳板机路由。相对路径使用终端报告的目录，
  未报告时使用 SFTP 默认目录；`~/` 使用 SFTP 默认目录。
- 路径文件读取只由用户点击打开触发；自动 `cat` 模式不读取文件。默认插件本身只收到文本，
  第三方 WASM 不会因此获得文件、终端或 SSH 凭据权限。

### 从本地终端命令打开

同一应用二进制新增 CLI 命令：

```sh
/absolute/path/to/netcatty-native cli markdown README.md
```

文件由 CLI 按调用它的工作目录读取，然后通过有令牌保护的本机接口发送给应用。
应用启动的本地终端会设置 `NETCATTY_SESSION`，命令默认在该会话中显示。
外部终端没有该变量时使用应用当前活动会话，也可以明确指定：

```sh
/absolute/path/to/netcatty-native cli markdown README.md --session=<session-id>
```

运行上述命令时应用必须已经打开。可执行文件已加入 PATH 时，可将完整路径
改为 `netcatty-native` 或实际安装后的 `netcatty` 名称。

### 从 SSH 远程终端命令打开

远程机器无需安装 Netcatty，可输出专用 OSC 通知，将文档内容直接交给当前会话：

```sh
printf '\033]777;notify;netcatty.markdown;%s\007' "$(base64 < README.md | tr -d '\r\n')"
```

此命令适用于提供 `base64`、`tr` 和 `printf` 的 shell 环境，可在 shell 配置中封装
为函数。它发送 Base64 编码的 UTF-8 文档，不执行本地命令、不接受本地文件路径。
中间的 tmux/screen 等程序必须允许该 OSC 序列透传；不透传时可使用终端标签右键菜单的手动预览入口。
