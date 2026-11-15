# 桌面标题栏

Linux、macOS、Windows 统一使用 Netcatty 绘制的融合标题栏，终端标签和
新建终端按钮位于窗口顶部。启动新版本即可使用，无需选择标题栏样式。
设置页已移除 Auto / System / Integrated 选择和相应的重启提示，
旧的工作区标签栏布局也已移除。

旧 vault 中的 `titleBarMode` 字段不再生效，下次保存时会清理；
其他设置、主机和会话数据继续按原有版本加载，无需手动迁移。

标题栏保留 MyGo 的有边框窗口与原生窗口按钮：macOS 使用
`TitleBarHiddenInset` 保留红黄绿按钮，Windows 和 Linux 使用
`TitleBarHidden`。关闭、最小化、最大化、调整窗口大小及系统窗口管理行为
由 MyGo 与操作系统负责，应用不重画这些按钮。

界面每帧读取 `Context.TitleBar()` 的左右和垂直预留尺寸，避开系统按钮。
按钮可随 Linux 桌面配置出现在左侧或右侧；缩放、最大化或全屏时也重新读取
预留尺寸。Netcatty 名称紧邻系统窗口按钮，按文字本身的宽度占位；
新建终端的 `+` 按钮靠在另一侧的可用边缘：

| 窗口按钮位置 | 从左到右的布局 |
| --- | --- |
| 左侧（通常为 macOS，也包括部分 Linux 桌面） | 系统按钮 → Netcatty → 拖动区 → 终端标签 → `+` |
| 右侧（通常为 Windows，也包括部分 Linux 桌面） | `+` → 终端标签 → 拖动区 → Netcatty → 系统按钮 |

Linux 两侧都有按钮时，名称靠近预留宽度较大的一组；宽度相同时优先左侧。
两侧的系统按钮均保留安全距离。全屏隐藏按钮后保持进入全屏前的方向；
首次没有按钮预留尺寸时，macOS 使用左侧，Windows/Linux 使用右侧。

顶部的 Netcatty 标识与中间空白区域可以拖动窗口，双击行为由 MyGo 交给
系统处理。没有终端标签时，中间空白全部作为拖动区；标签过多时仍保留
固定宽度的拖动区，`+` 按钮不会被挤离边缘。标签和新建按钮可正常点击，
标签过多时可横向滚动，
从菜单或快捷键切换会话时会自动滚动到相应标签。

打开 Settings、Plugins 等管理页面时，终端标签仍保持在顶部，可点击标签
返回会话。切换页面不会关闭终端或丢失分屏布局。

自动化检查覆盖三平台固定启用、旧设置兼容、移除样式选择、左右按钮预留区、
名称与新建按钮的边缘距离、桌面按钮位置切换、缩放、全屏预留区变化、
窄窗口、标签溢出以及管理页与终端交互。
`internal/app/testdata/titlebar-*.png` 是模拟按钮预留区的原生 UI 快照，
不包含操作系统实际绘制的按钮。macOS/Windows 的实际拖动、双击、Snap、
全屏及辅助功能，以及不同 Linux 桌面/Wayland/X11 的窗口管理行为，
仍需相应桌面环境验收。

## 历史本地验证记录（2026-11-15）

以下保留当时的实际命令；npm 包装入口现已移除，当前构建命令为
`go build -tags mygo_nowebview -o netcatty-native .`。

- 全量测试、竞态检查、vet、格式检查、原生约束和 `git diff --check` 通过。
- `npm run build` 使用 `mygo_nowebview` 构建通过；Linux/macOS/Windows
  的 amd64/arm64 六个目标均通过无 WebView 编译。
- `go run ./cmd/netcatty-maint package` 生成 Linux amd64 的 DEB、RPM、
  tar.gz 和更新清单。
- 打包后的应用使用临时用户配置，在 Xvfb/DBus 中检查原生窗口和本机
  控制桥；覆盖无旧偏好和带有旧标题栏偏好的 vault。
- 上述窗口启动检查没有验证真实桌面中的拖动、双击、Snap 或 Wayland 行为；
  macOS/Windows 的预留区测试和截图使用原生 UI 测试器模拟。
