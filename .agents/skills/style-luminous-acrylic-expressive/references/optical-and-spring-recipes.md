# 净白清透光学配比、七大无框组件族与逐帧零故障动效配方

本参考文件提供 `style-luminous-acrylic-expressive` 流派的精确数值配方与全量基础原语光学约定。

## 一、色彩与空气光晕配比

### 1. 画布与中性表面（零主题色雾）

| 语义令牌 | 浅色态（Light） | 深色态（Dark） | 说明 |
|---|---|---|---|
| `--dkf-bg` | `#ffffff` | `#141416` | 主画布（浅色占视口 90%+ 纯净白） |
| `--dkf-surface-elevated` | `#ffffff` | `#1e1f23` | 悬停浮起卡片、实心降级浮层 |
| `--dkf-surface-subtle` | `#f8f9fa` | `#191a1e` | 空状态横幅、骨架底与轻分区块 |
| `--dkf-inset-bg` | `rgb(0 0 0 / 0.034)` | `rgb(255 255 255 / 0.06)` | 输入框、文本域、验证码格、分段器、分页轨内凹净灰底 |
| `--dkf-hover-overlay` | `rgb(0 0 0 / 0.045)` | `rgb(255 255 255 / 0.065)` | 中性无背景控件与菜单行悬停柔光 |
| `--dkf-divider` | `rgb(0 0 0 / 0.06)` | `rgb(255 255 255 / 0.075)` | 极轻明度分隔柔线（仅用于 `Divider` 与菜单组间距） |
| `--dkf-text-1` | `#1f2328` | `#f4f5f7` | 一级标题与正文 |
| `--dkf-text-2` | `#596069` | `#b8bec6` | 次要说明文本 |
| `--dkf-text-3` | `#8a919a` | `#7d848d` | 占位符与辅助元数据 |

### 2. 高明度清透主题色与四级语义功能色（OKLab 混色）

预设角色色板：`pink (#f06e8e)` · `blue (#4581e1)` · `purple (#9b5de5)` · `green (#3eb489)` · `amber (#f59e0b)` · `cyan (#199bb6)` · `coral (#ef476f)`。

语义功能种子色：
- `--dkf-success`: `#10b981`（清透翠绿，前景色 `#ffffff`，轻底 `11%` alpha，悬停 `OKLab` 混白 `16%`）
- `--dkf-warning`: `#f59e0b`（明亮琥珀，实心按钮前景色 `#18181b`，文本态微调可读琥珀 `#c97a04` / 深色 `#fbbf24`，轻底 `13%` alpha）
- `--dkf-danger`: `#ef4444`（清亮珊瑚红，前景色 `#ffffff`，轻底 `11%` alpha，悬停 `OKLab` 混白 `16%`）

主色派生公式：
- `--dkf-accent`: 原色直出（如 `#f06e8e`）；
- `--dkf-on-accent`: 相对亮度 `Y <= 0.42` 时取 `#ffffff`，`Y > 0.42`（如琥珀金或自定义亮黄）时自动翻转取 `#18181b`；
- `--dkf-accent-hover`: 浅色 `mixOklab(accent, #ffffff, 18%)`，深色 `mixOklab(accent, #ffffff, 14%)`；
- `--dkf-accent-pressed`: `mixOklab(accent, #000000, 4.5%)`；
- `--dkf-shadow-air`: 基于 `mixOklab(accent, #b3b3b3, 80%)` 低不透明度弥散。

## 二、七大无框基础组件族设计要点

1. **动作与微庆典（Actions）**：
   - `Button` 提供 `primary`（实心发光）、`secondary`（主题/语义轻底着色文字）、`tertiary`（无背景中性/着色文字）三级权重，叠加 `default / success / warning / danger` 四级语义与 `sm(32px) / md(38px) / lg(44px)` 三档高度；异步加载锁定原标签盒宽 `0px` 跳变；`CopyButton` 原位切换翠绿对勾；`fireConfetti` 使用 7 角色色板渲染轻量 Canvas 礼花并在 `reducedMotion` 下自动跳过。
2. **输入与验证（Forms）**：
   - `TextField`、`Textarea`、`OtpInput`、`NumberField`、`TagInput` 均采用 `border: 0` + `--dkf-inset-bg` 内凹槽；聚焦时底部 `2px` 主题色条从中心平滑展开（`scaleX(0 → 1)`），`invalid` 态展开 `--dkf-danger` 底条并配 `Field` 语义错误说明，绝不画四边红框；`FileDropzone` 封装隐藏文件输入与拖拽预览。
3. **选择与弹性滑条（Selection & Sliders）**：
   - `Checkbox` 采用 `18px` 圆润方框向内实心收缩染色动画，完整支持 `indeterminate` 半选横杠与全选联动及 `CheckCard` 封面批量复选；`Select` 与 `Combobox` 打开一级毛玻璃浮层并以左侧 `3px` 圆头主题色竖条标记当前选中项；`Slider` 支持单/双滑块、`buffered` 缓冲段、悬浮预览气泡与中键复位默认值；`CapsuleSlider` 采用双层 `clip-path` 实现推进填充时等宽数值跨交界线实时反白。
4. **导航、分页与折叠滚动（Navigation & Disclosure）**：
   - `TabBar` 支持水平与垂直双方向滑动 `3px` 胶囊条及计数徽标；`Pagination` 在无框净灰轨道上驱动平滑横移的主题色页码滑块、方向性页码滚轮动画与点击直输跳页；`SortControl` 点击激活项 `180°` 翻转升降序箭头；`Accordion` 零边框线折叠；`ScrollArea` 提供悬浮自显半透明细胶囊滚动条。
5. **浮层、菜单与阻尼抽屉（Overlays & Menus）**：
   - `AlertDialog` 默认禁点遮罩关闭且初始焦点置于安全取消按钮；`Drawer` 支持左/右侧边抽屉与带顶部抓手、`setPointerCapture` `1:1` 跟手阻尼拖拽的底部抽屉；`EmojiKaomojiPicker` 提供分类颜文字/Emoji 与最近使用无框浮窗；`ContextMenu` 右键 `0ms` 瞬发，`TooltipProvider` 相邻悬停 `0ms` 热交接且触屏静默，`HoverCard` 提供安全指针桥悬浮名片。
6. **进度、骨架与异步状态（Feedback）**：
   - `ToastStack` 支持四级语义色、3 层微缩叠卡、悬停展开、底部 `2px` 进度条与行内撤销动作；`InlineAlert` 提供无框轻底提示横幅；`ProgressBar` 与 `ProgressRing` 同时支持定值推进与双波/旋转弧不定态；`Skeleton` 保持零色偏纯净灰流光；`EmptyState` 与 `ErrorState` 区分空列表、筛选无结果与保宽原位重试。
7. **社区展示与媒体基元（Display & Media）**：
   - `Avatar` 支持在线绿点、官方认证 V 标、头像框挂件环插槽与 `AvatarGroup` 叠放；`Badge`、`SectionHeader` 与 `Tag`（支持选中前置对勾滑入、原名星标与可删按钮）统一 `border: 0`；`Spoiler` 支持萌娘黑幕/主题彩幕（含 `<ruby>` 注音）与块级剧透遮罩；`Lightbox` 提供纯 `transform` 滚轮/拖拽无极缩放看图体验。
