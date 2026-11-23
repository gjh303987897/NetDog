# Liquid Glass 界面风格

NetDog 的 Liquid Glass 使用原生 Go + MyGo UI，应用插件仍统一执行 WASM。
这套外观不需要 WebView、HTML、Node.js 或 npm。

## Apple 官方设计依据

本次重写于 2026-11-16 重新核对以下官方资料，并查看 Materials 的浅/深背景
Regular 材质效果图、Toolbars 的 macOS Notes 截图及 Landmarks 示例：

| 官方资料 | 在 NetDog 中的应用 |
| --- | --- |
| [HIG：Materials](https://developer.apple.com/design/human-interface-guidelines/materials) | 玻璃限于导航和操作层；终端、文档和管理页保持不透明；统一使用 Regular |
| [HIG：Toolbars](https://developer.apple.com/design/human-interface-guidelines/toolbars) | 操作按用途分组；取消整条标题栏的玻璃底板；组内控件使用轻薄填充 |
| [HIG：Sidebars](https://developer.apple.com/design/human-interface-guidelines/sidebars) | 侧栏有独立圆角和外边距，形成浮动导航面板；保留系统强调色 |
| [Adopting Liquid Glass](https://developer.apple.com/documentation/technologyoverviews/adopting-liquid-glass) | 清晰区分导航和内容；减少自定义背景遮挡；验证辅助功能和浅深色 |
| [WWDC25：Meet Liquid Glass](https://developer.apple.com/videos/play/wwdc2025/219/) | 避免玻璃叠玻璃；减少无目的着色；窗口失焦时导航状态减弱 |
| [WWDC25：Build an AppKit app with the new design](https://developer.apple.com/videos/play/wwdc2025/310/) | 玻璃具有局部形状；优先使用系统效果；相邻控件共用表面，减少采样层数 |
| [NSGlassEffectView](https://developer.apple.com/documentation/appkit/nsglasseffectview) | 支持的 macOS 使用按区域放置的系统 Regular 玻璃 |
| [Applying Liquid Glass to custom views](https://developer.apple.com/documentation/swiftui/applying-liquid-glass-to-custom-views) | 明确控件形状、状态反馈与分组；限制同时出现的材质数量 |
| [HIG：Motion](https://developer.apple.com/design/human-interface-guidelines/motion) | 动效有明确用途、短暂且可打断；桌面指针反馈保持克制 |
| [HIG：Accessibility](https://developer.apple.com/design/human-interface-guidelines/accessibility) | 响应系统减少动态效果，避免循环、弹跳和模糊过渡 |

这些资料指导层级、形状和交互。应用继续使用 MyGo 绘制控件，
并没有改用 SwiftUI 或把原生 UI 替换成网页。
Apple 的参考图片只用于设计核对，不作为应用资源分发。

## 模式和平台

设置中的“外观 → 界面风格”提供三种选择，与浅/深色模式独立：

| 模式 | 行为 |
| --- | --- |
| 自动（默认） | 仅在支持系统 Liquid Glass 的 macOS 上使用玻璃，其他系统使用经典风格 |
| 经典 | 使用经典布局和控件形态 |
| 液态玻璃 | 所有桌面平台使用新的浮动导航布局；按能力选择系统玻璃或 MyGo 材质 |

通过 AppKit 实际是否提供 `NSGlassEffectView` 检测系统能力，不解析系统版本
字符串。该 API 从 macOS 26 开始提供。较旧 macOS、Windows 和 Linux 手动选择
玻璃时使用 MyGo 的原生渲染器，在应用内部背景上绘制模糊、折射和边缘高光；
它们不会采样其他应用或桌面，也不请求 Acrylic/Mica 或桌面模糊扩展。

风格即时生效，保存在 `native/vault.json` 的 `settings.uiStyle` 字段中。
旧配置缺少字段或使用未知值时按“自动”处理。切换风格不重建窗口或终端。

桌面端和移动端均可在设置中点击「配色方案」的预览卡片。卡片展示当前浅色或深色
外观下的侧栏、内容背景和强调色，并用描边和勾标出当前选择。内置默认配色、
石墨灰、森林绿、暮光紫、琥珀、海洋蓝、湖水青、玫瑰粉、陶土橙和橄榄绿，
都可和各界面风格搭配。选择即时生效，并保存在当前设备的 `settings.colorScheme` 字段中。

## 材质和布局

玻璃外观只创建三个互不重叠的导航表面：

1. **侧栏**：20 DIP 圆角，顶部/左侧/底部留白，包含导航、搜索和主机列表。
   搜索框和列表选中项使用普通控件与填充。
   搜索固定在顶部，导航和主机列表共同滚动，短窗口也能访问末尾的主机。
2. **会话标签组**：整个可滚动区域共用一块 32 DIP 高的胶囊形玻璃。
   当前标签使用中性半透明填充；切换、悬停和按下不再创建额外材质。
3. **新建终端按钮**：标题栏另一端的独立圆形玻璃按钮。

标题栏另有始终可见的导航栏开关，用普通图标和轻薄填充提供反馈，不创建额外材质。
收起后移除整个侧栏玻璃表面，正文占用释放出的宽度；再次点击即可恢复。
开关、快捷键和本机状态持久化见 [标题栏说明](title-bar.md#隐藏和显示导航栏)。

没有打开会话时省去标签组。标题栏的其余位置为普通画布，
不再请求覆盖整个窗口的 `VibrancyGlass`。
这避免了全窗玻璃、标签玻璃、按钮玻璃相互采样的旧层级。
Regular 保持文字和图标的可读性；没有使用面向照片/视频背景的 Clear 材质，
也没有增加装饰性壁纸或渐变作为背景。

标签组内部的普通填充与侧栏中的普通控件并非独立玻璃表面，因此不需要在它们
之间做玻璃融合。当前没有多个紧邻且各自独立的玻璃形状，也不模拟与实际操作
无关的液体形变。

正文区域保留完整不透明背景，并在玻璃模式下使用独立的 18 DIP 圆角内容区。
终端、设置、SFTP、Markdown、监控指标和状态栏都不会透出桌面。
侧栏和内容区之间使用留白代替贯穿窗口的分隔线。
当前布局不会让终端字符或设置表单滚动到玻璃导航下方，
因此没有额外叠加滚动边缘模糊，也不会模糊或复制命令输出。

NetDog 名称仍靠近系统窗口按钮，`+` 在另一端。
系统按钮由操作系统绘制，继续按 `Context.TitleBar()` 的实时预留尺寸避让。
窗口拖动、双击、标签横向滚动、溢出选中定位和分屏保持可用。

## 原生合成与辅助功能

macOS 上通过 `glass.Glass{Native: true}` 请求 MyGo 按形状放置
`NSGlassEffectView`，由 MyGo 管理原生视图的更新和移除。
不再调用 `SetVibrancy` 在这些表面后方增加另一层全窗玻璃。
支持原生玻璃的 Mac 会在绘图表面下方设置不透明的窗口底色，并随浅色和深色
外观切换。局部玻璃使用这一层作为背景，挡住后面的桌面和其他窗口。
经典模式和辅助功能回退会直接填实导航区域，可以在已有窗口中来回切换。

这使用 MyGo 的公开材质 API，没有直接操作 AppKit 私有接口。
MyGo 当前将系统材质放在绘图表面下方，再在上方绘制 Go 控件；
它并不把每个 Go 文本控件放入 AppKit 的 `contentView`。
因此不能宣称与 Apple 标准 AppKit/SwiftUI 控件在文字对比调整、背景自适应、
滚动边缘效果或形变动画上完全等价。非 macOS 的兼容效果也不具备系统玻璃
全部的环境自适应行为。

System / Light / Dark 同步 MyGo 的系统外观源，保持原生材质、菜单和窗口按钮
与应用外观一致。玻璃风格的默认配色跟随系统强调色。手动选择其他配色后，
界面使用该方案的强调色。应用缓存主题身份，避免每帧更新终端颜色。

| 系统状态 | 行为 |
| --- | --- |
| 减少透明度 | 导航表面替换为不透明填充，不请求局部系统玻璃 |
| 增强对比度 | 使用不透明导航、清晰边框和更强的文字/焦点对比 |
| 减少动态效果 | 立即完成自定义填充、图标反馈和面板淡入；动画途中更改偏好也立即生效 |
| 窗口失焦 | 导航材质略收敛，当前标签的选中填充减弱，终端内容保持正常对比 |
| 系统玻璃不可用 | 使用应用背景上的 MyGo Regular 材质，不留下裸露的透明孔洞 |

玻璃模式下的自定义动效限于以下场景：

- **导航状态**：标签和新建终端按钮的普通填充使用 120ms 短暂过渡，保持文字位置稳定。
- **新建终端**：标题栏的新建终端图标在按下时轻微缩小，
  松开后用约 180ms、无弹跳的弹簧恢复。仅图标参与变化，按钮点击范围、
  键盘焦点框及玻璃形状固定；连续按下/取消可直接反向，不等待动画结束。
- **辅助面板**：系统资源、FFmpeg 和 Markdown 面板显示时使用 160ms
  淡入，首帧仍可见且可操作。采样和插件内容更新不会重播入场效果。
  关闭立即移除面板，监控取消和插件隐藏仍立即生效，不留下可见或可交互的离场副本。

这组动效通过 MyGo 原生绘制层实现，经典模式保持原有行为。
不会对终端尺寸、命令输出、指标文字、根背景或系统玻璃表面做动画，
不模拟 Apple 的玻璃融合或材质显现动画；面板淡入属于不透明内容层的交互过渡。
动画下方仍有完整不透明背景，不会暴露桌面。
没有循环、逐行错峰、装饰性弹跳、滑动缩放面板或模糊过渡。
动效随系统“减少动态效果”立即停用；重新允许动效不会重播已经完成的面板入场。
所有原有键盘焦点和辅助技术语义继续由 MyGo 控件维护。

## 验证与限制

Domain/Store 现有测试覆盖平台自动选择、旧配置兼容和偏好持久化。
原生 UI 测试覆盖主题缓存、完整不透明背景、内容隔离、失焦反馈、
减少动态效果、风格切换时保留终端，以及经典/玻璃模式下各平台的
按钮避让、窗口拖动、双击、标签滚动和溢出选中定位。
动效交互测试还覆盖中间帧、完成后停止请求帧、快速反向、面板更新不重播、
途中开启减少动态效果、在淡入时关闭面板、立即取消监控及保留终端实例。

`internal/app/testdata/macos-glass-*.png` 包含浅/深色、中文设置、窄窗口、
减少透明度、增强对比度、窗口失焦和监控面板的布局快照。
Windows/Linux 另有手动玻璃模式快照。
无窗口测试器使用 MyGo 的材质回退，不包含桌面合成器或真正的系统窗口按钮。
它们是当前界面的布局检查，不能作为真实 AppKit 折射效果的验收结果。

仍需在实机验收局部系统玻璃、窗口失焦和辅助功能实时变化、Retina/多显示器、
全屏切换、窗口阴影以及终端高速输出时的合成性能。
交叉编译和无窗口截图不能替代这些检查。
