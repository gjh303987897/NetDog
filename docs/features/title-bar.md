# 桌面标题栏

在 **Settings → Appearance → Title bar** 中选择窗口标题栏：

| 选项 | 行为 |
| --- | --- |
| Auto（默认） | macOS、Windows 使用融合标题栏；Linux 使用系统标题栏 |
| System | 使用系统标题栏，终端标签保留在工作区顶部 |
| Integrated | 将终端标签和新建终端按钮放入窗口顶部的融合标题栏 |

修改后自动保存到原生 vault，**重启 Netcatty 后生效**。需要重启时，设置
下方会显示提示。旧 vault 没有此设置时按 Auto 处理，无需手动迁移。
Linux 用户可主动启用 Integrated，遇到桌面兼容问题可切回 System。

融合模式保留 MyGo 的有边框窗口与原生窗口按钮：macOS 使用
`TitleBarHiddenInset` 保留红黄绿按钮，Windows 和 Linux 使用
`TitleBarHidden`。关闭、最小化、最大化、调整窗口大小及系统窗口管理行为
由 MyGo 与操作系统负责，应用不重画这些按钮。

界面每帧读取 `Context.TitleBar()` 的左右和垂直预留尺寸，避开系统按钮。
按钮可随 Linux 桌面配置出现在左侧或右侧；缩放、最大化或全屏时也重新读取
预留尺寸。顶部的 Netcatty 标识与右侧空白区域可以拖动窗口，双击行为由
MyGo 交给系统处理。标签和新建按钮可正常点击，标签过多时可横向滚动，
从菜单或快捷键切换会话时会自动滚动到相应标签。

打开 Settings、Plugins 等管理页面时，终端标签仍保持在顶部，可点击标签
返回会话。切换页面不会关闭终端或丢失分屏布局。

自动化检查覆盖平台选项、旧设置兼容、保存及重启生效、左右按钮预留区、
缩放、全屏预留区变化、窄窗口、标签溢出以及管理页与终端交互。
`internal/app/testdata/titlebar-*.png` 是模拟按钮预留区的原生 UI 快照，
不包含操作系统实际绘制的按钮。macOS/Windows 的实际拖动、双击、Snap、
全屏及辅助功能，以及不同 Linux 桌面/Wayland/X11 的窗口管理行为，
仍需相应桌面环境验收。

## 本地验证记录（2026-11-15）

- 全量测试、竞态检查、vet、格式检查、原生约束和 `git diff --check` 通过。
- `npm run build` 使用 `mygo_nowebview` 构建通过；Linux/macOS/Windows
  的 amd64/arm64 六个目标均通过无 WebView 编译。
- `go run ./cmd/netcatty-maint package` 生成 Linux amd64 的 DEB、RPM、
  tar.gz 和更新清单。
- 打包后的应用使用临时用户配置，分别以 Auto、System、Integrated
  三种设置在 Xvfb/DBus 中启动，均检查到原生窗口且本机控制桥可响应。
- 上述窗口启动检查没有验证真实桌面中的拖动、双击、Snap 或 Wayland 行为；
  macOS/Windows 的预留区测试和截图使用原生 UI 测试器模拟。
