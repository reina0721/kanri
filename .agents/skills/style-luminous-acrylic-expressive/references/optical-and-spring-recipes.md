# 净白清透光学配比、多剧种动效、器物触觉与微排版配方

本参考文件整理 `style-luminous-acrylic-expressive` 流派的精确色彩混色比、多语种微排版细节、无框双层托盘光学参数、多剧种动效时序与全组件器物触觉约定。

## 一、色彩、双层亚克力、局部氛围钳制与微排版细节

### 1. 画布、中性表面与无框双层托盘（零全局色雾，三级表面纵深）

| 语义令牌 / 层次 | 浅色态（Light） | 深色态（Dark） | 光学角色与器物层次说明 |
|---|---|---|---|
| `--dkf-bg` | `#ffffff` | `#141416` | L0 主画布（浅色占视口 90%+ 纯净白，切换任意种子色均保持纯净零色雾） |
| `--dkf-surface-elevated` | `#ffffff` | `#1e1f23` | L1 悬停轻浮卡片底面、降级高对比实心浮层 |
| `--dkf-surface-subtle` | `#f8f9fa` | `#191a1e` | L1 空状态横幅、页头轻分区块（内部不再嵌套带独立阴影的 L1 白卡） |
| `--dkf-inset-bg` | `rgb(0 0 0 / 0.034)` | `rgb(255 255 255 / 0.06)` | L2 输入框、文本域、验证码格、开关/单复选内凹槽、分段器与分页底轨 |
| `--dkf-acrylic-bg-1` / `--dkf-acrylic-filter-1` | `rgb(255 255 255 / 0.85)` + `blur(20px) saturate(180%)` | `rgb(26 27 31 / 0.84)` + `blur(20px) saturate(180%)` | 一级悬浮亚克力（胶囊 Dock、搜索顶栏、`Select / Combobox / Autocomplete`、命令菜单 `DropdownMenu / ContextMenu`、气泡浮窗、叠卡通知），统一叠加 `--dkf-acrylic-specular-1` 镜面高光与无外框空气浮影 `--dkf-shadow-float` |
| `--dkf-accent-disabled` | `mixOklab(accent, #ffffff, 60%)`（实心不透明粉彩） | `mixOklab(accent, #1e1f23, 56%)` | 禁用态与禁用加载态实心按钮底色（替代整按钮降 `opacity` 的发灰洗白感），与饱和 `--dkf-accent` 底缘流光形成清透高颜值对比 |
| `--dkf-acrylic-bg-2` / `--dkf-acrylic-filter-2` | `rgb(255 255 255 / 0.70)` + `blur(28px) saturate(180%)` | `rgb(24 25 30 / 0.72)` + `blur(28px) saturate(180%)` | 二级模态亚克力底托（降低不透明度使下层操作底托呈现真实磨砂通透层次）；多层叠放或失焦时后景 `Dialog` 柔和退让通透对比度烘托前景焦点 |
| `--dkf-tray-sheet-bg` / `--dkf-tray-sheet-shadow` | `rgb(255 255 255 / 0.95)` + 银灰极淡空气微柔影 | `rgb(38 40 48 / 0.93)` + 深色空气微柔影与微高光 | `BlockingAlertShell`（`AlertModal` / `AlertDialog`）上半温润高明度信纸阅读区，零实线描边，借明度/通透对比与交界微柔影清晰浮于下层磨砂底托之上 |
| `--dkf-shadow-track-inset` | `inset 0 1px 2.5px rgb(15 23 42 / 0.13)` | `inset 0 1px 3px rgb(0 0 0 / 0.42)` | `Switch`、`Checkbox`、`Radio` 与 `Segmented` 底槽细腻内凹微影 |
| `--dkf-hover-overlay` | `rgb(0 0 0 / 0.045)` | `rgb(255 255 255 / 0.065)` | 无底色轻量控件与菜单项悬停柔光 |
| `--dkf-divider` | `rgb(0 0 0 / 0.06)` | `rgb(255 255 255 / 0.075)` | 极轻明度分隔柔线（仅用于显式 `Divider` 与菜单分组间隔） |
| `--dkf-text-1` / `--dkf-text-2` / `--dkf-text-3` | `#1f2328` / `#596069` / `#8a919a` | `#f4f5f7` / `#b8bec6` / `#7d848d` | 一级标题正文、次要说明、占位符与辅助时间戳 |

### 2. 高明度清透角色色板、四级语义色与局部封面氛围双钳制

预设角色色板：`pink (#f06e8e)` · `blue (#4581e1)` · `purple (#9b5de5)` · `green (#3eb489)` · `amber (#f59e0b)` · `cyan (#199bb6)` · `coral (#ef476f)`。

四级语义种子色：
- `--dkf-success`: `#10b981`（清透翠绿，前景 `#ffffff`，轻底 `11%` alpha，悬停 `OKLab` 混白 `16%`）
- `--dkf-warning`: `#f59e0b`（明亮琥珀，实心前景 `#18181b`，文本态可读琥珀 `#b87407` / 深色 `#fbbf24`，轻底 `12%` alpha）
- `--dkf-danger`: `#ef4444`（清亮珊瑚红，前景 `#ffffff`，轻底 `11%` alpha，悬停 `OKLab` 混白 `16%`）

主色派生、空气阴影与局部封面氛围公式：
- `--dkf-accent`: 原色直出（默认 `#f06e8e`）；相对亮度 `Y <= 0.42` 时 `--dkf-on-accent` 取 `#ffffff`，`Y > 0.42` 时自动翻转为 `#18181b`；
- `--dkf-accent-hover`: 浅色 `mixOklab(accent, #ffffff, 18%)`，深色 `mixOklab(accent, #ffffff, 14%)`；`--dkf-accent-pressed`: `mixOklab(accent, #000000, 4.5%)`；
- `--dkf-shadow-air` / `--dkf-shadow-card-hover` / `--dkf-shadow-modal`: 由 `80%` 浅银灰 `#b3b3b3` 与 `20%` 主题色在 `OKLab` 混合后低不透明度弥散；
- **局部封面氛围双钳制（`CoverAtmosphereScope`）**：从用户作品封面或头图提取代表色时，在 `OKLCH` 空间钳制明度（浅色 `L ∈ [0.58, 0.76]`，深色 `L ∈ [0.62, 0.78]`）与彩度（`C ∈ [0.06, 0.16]`；低饱和灰图 `C < 0.025` 回退当前 `--dkf-accent`），仅写入单卡或详情头图局部容器的 `--dkf-local-accent` 与 `--dkf-local-glow`，保持根级 `--dkf-bg` 纯白无染。

### 3. 五语种 CJK 字族路由、微排版张力与原生宿主边角

- **按 `:lang()` 分流地区正统字族与度量校准回退**：
  - 配套 `@font-face` `'Dkf Sans Fallback'`（`size-adjust: 106.8%`、`ascent-override: 90.5%`、`descent-override: 22.5%`、`line-gap-override: 0%`）校准西文回退字族度量，降低 Web 字族落定前后的行高微抖；
  - `:lang(zh-Hans)` / 默认：`Inter` → `Dkf Sans Fallback` → `Noto Sans CJK SC` → `Source Han Sans SC` → `PingFang SC` → `Microsoft YaHei UI`
  - `:lang(zh-Hant)`：`Inter` → `Dkf Sans Fallback` → `Noto Sans CJK TC` → `Source Han Sans TC` → `PingFang TC` → `Microsoft JhengHei UI` → `Noto Sans CJK HK`
  - `:lang(ja)`：`Inter` → `Dkf Sans Fallback` → `Noto Sans CJK JP` → `Source Han Sans JP` → `Hiragino Kaku Gothic ProN` → `Hiragino Sans` → `Yu Gothic UI` → `Meiryo`
  - `:lang(ko)`：`Inter` → `Dkf Sans Fallback` → `Noto Sans CJK KR` → `Source Han Sans KR` → `Apple SD Gothic Neo` → `Malgun Gothic`
  - `:lang(en)`：`Inter` → `Dkf Sans Fallback` → `-apple-system` → `BlinkMacSystemFont` → `Segoe UI` → `Noto Sans CJK SC`
- **微排版精神气与标点修养**：
  - 分区小标题（`SectionHeader`）：由**主题色矢量图标 + 主题色粗体标题文本 + 柔和胶囊角标（计数或状态小章）**组成清爽醒目的分区锚点；核心舞台主标题可配以克制的**微斜切字姿与镂空描边英文/副标**提振精神气（单屏核心主分区点睛，不在常规次级列表头机械堆叠）；
  - 中日文省略号统一使用垂直居中的 `⋯⋯`（U+22EF），正文开启 `text-autospace: normal` 中西文微呼吸间距，标题开启 `text-wrap: balance`，多行说明开启 `text-wrap: pretty`；
  - 文本选区（`::selection`）采用清透主题柔色底，文本输入控件聚焦时呈现**柔和渐变的主题色呼吸光标**，`<head>` 实时同步 `<meta name="theme-color">`（`#ffffff` ↔ `#141416`）。

## 二、多剧种动效分工与时序配方

全站具名缓动令牌统一定义于 `:root`（核心响应曲线 `--dkf-ease-out-max: cubic-bezier(0, 0, 0, 1)` 首帧满速启动、尾段丝滑减速；离场快收曲线 `--dkf-ease-in-fast: cubic-bezier(0.6, 0, 1, 0.8)`）：

| 动效剧种 | 适用组件族 | 物理轨迹与时序配方 |
|---|---|---|
| 舞台视线阶梯编舞 | `AlertModal` / `AlertDialog`（`BlockingAlertShell`）、舞台进入卡片流 | 外框展开同时上半信纸区（`-14px → 0`）与下半操作底托（`+14px → 0`）微幅反向舒展归位，左侧圆形语义图标率先缩放弹入（`0ms`）→ 标题从右侧轻快滑入（`70ms`，`24px → 0`）→ 正文说明与右下主操作按钮从右侧错落滑入、左下辅助区从左侧对称滑入（`140ms`），统一搭载 `--dkf-ease-out-max` 首帧满速启动、尾段丝滑落定；离场剥离全部子项延迟，首帧 `pointer-events: none` 并以 `120ms ~ 130ms` `--dkf-ease-in-fast` 整体利落快收。 |
| 卷轴揭开与顺滑落位 | `Select` / `Combobox` / `Autocomplete`、`DropdownMenu`、`Popover` / `Flyout`、顶部轻消息 | 顺沿 `data-side` 锚点展开方向做非对称轴向卷轴揭开（`scaleX(0.97) scaleY(0.84) → 1` 或水平镜像）与列表项顺滑落位（亚克力外壳锁死静态圆角，不直接过渡 `backdrop-filter` 层的 `border-radius / width / height` 以免离屏模糊重算掉帧）。 |
| 超高频瞬发与热交接 | `ContextMenu`（含级联 Portal 子菜单）、`Tooltip` / `HoverCard` 连续漫游、键盘方向键漫游 | 右键菜单与各级子菜单 `0ms` 瞬时直出；相邻 `HoverCard` 在 `420ms`（按 `Document` 隔离）冷却窗内滑过时跳过等待直接瞬切，退场全程锁住 `data-instant` 直至 `onOpenChangeComplete(false)`。 |
| 滚轮翻牌数字过渡 | `RollingNumber`（互动计数、`Pagination` 页码、媒体时间码、`SectionHeader` 计数角标） | 结合 `font-variant-numeric: tabular-nums` 等宽锚定，仅变动数字位按增减方向在 `1.25em` 裁剪视窗内执行纵向滚轮翻牌（Odometer，经 `::before` 承载离场旧数字以保持纯净连续 DOM 文本），静态标点与单位稳态驻留，首帧 `0ms` 静默挂载，`reduced-motion` 下温和直出。 |
| 非对称弹性拉伸、多风格滑轨、矢量构件编舞与暗纹上漂 | `TabBar`（常规/`sm`）、`Segmented`（`recessed / surface / soft / glass`）、`PillSwitcher`、`AnimatedIcon`、`Button`（`warning / danger` 实心态与底缘加载条）、`ProgressBar`、设置齿轮与关闭 `×` | `TabBar` 指示条按物理起点坐标差值驱动前导端先行探出、尾端弹性追赶；`Segmented` 提供四套舒展可滑动/可拖拽变体（默认 `recessed` 为 KIRAKIRA 满高贴轨微凹双层 `clip-path` 反白、`surface` 为悬浮白瓷卡片、`soft` 为零凹槽柔光胶囊、`glass` 为一级光学亚克力胶囊），共用仅激活滑块起拖、布局 `offsetLeft/offsetWidth` 测量与 `calc(35 / 36)` 同步按压缩放，`PillSwitcher` 同步具备单行滑动底片；实心警告/危险按钮内嵌 `0.34` 低不透明度矢量暗纹以 `4s` 周期轻柔上漂；`Button` 加载态保持 100% 清晰文案并在底缘滑行 `3.5px` KIRAKIRA 双波流光（`ProgressBar` 为 `4px` 胶囊轨 + `2s` 具名 `--dkf-ease-progress-*` 双波追逐）；设置齿轮与关闭 `×` 采用偶数像素字形盒 + 独立 CSS `rotate/scale` + 单调 `--dkf-ease-out-smooth` 杜绝亚像素抖动；`AnimatedIcon` 提供 16 组多构件 `data-part` 物理编舞与开放式 `customMotion` 预设。 |
| 同位光学微模糊与空间连续原语 | `MorphSwap`、`FluidCollection`、`CollapsibleRegion`、`SharedStageElement` | `MorphSwap` 以 `150ms ~ 190ms` `scale(0.94 → 1)` + `blur(1.5px → none)` 融合同位离散图标、复制回执与 `promiseToast` 状态切换（首帧挂载 `0ms` 直出，稳态零 `filter` 残留）；`FluidCollection` 驱动排序、三态布局与标签增删连续滑移（单屏上限 `24` 项）；`CollapsibleRegion` 以 `0fr ↔ 1fr` 呼吸高度并加 `inert`；`SharedStageElement` 保障同名唯一并在 `popstate` / 侧滑返回时瞬切旁路。 |
| 第 0 帧骨架接棒、媒体显影与开幕帷幕 | `Skeleton` 多体裁家族、`AsyncStage`、`MediaImage`、`StageBootVeil`、`InfiniteFeedFooter` | 净灰骨架（`--dkf-shimmer-base #f3f4f6` → `--dkf-shimmer-peak #e8eaee`）经 `::after` `transform: translate3d(-100% → 100%)` 按 `1680ms` 单调时钟负延迟全视口同相轻扫（减动效退守 `dkf-reduced-pulse` 柔和呼吸）；`AsyncStage` 经 `120ms` 快请求静默 + `260ms` 保底驻留后在 `grid-area: 1 / 1` 内重叠 `155ms` `--dkf-ease-in-fast` 骨架消隐与 `240ms` `--dkf-ease-out-max` 内容显影（已有数据刷新保活在屏卡片并叠放顶部细条）；`MediaImage` 已缓存图当帧直出（`data-reveal="instant"`），未缓存图在圆角容器内展示 OKLCH 钳制局部柔光底 `--dkf-media-placeholder-bg` 与模糊 LQIP 并待异步 `decode()` 后显影；重型冷启动按需启用无框清透 `StageBootVeil`（`[data-ending-style]` 首帧 `pointer-events: none` + `175ms` `--dkf-ease-in-fast` 揭幕）；无限流触底以星尘分隔线与温暖社区语收尾。 |
| 阻断钟摆、3D 摇头与越界橡皮筋 | 受阻 `Dialog / AlertModal`、受阻 `Drawer`、表单校验失败、`Slider / NumberField` | 居中受阻弹窗触发 `500ms` 顶部轴心钟摆摇晃（`data-swing-parity="odd \| even"`），受阻抽屉触发 `220ms` 轴向微震，非法提交触发水平 3D 阻尼摇头，滑轨越界施加纯 `transform` 双曲橡皮筋微伸展，数值步进器单击与长按连发撞极值均触发节流边界微震。 |

## 三、器物触觉、直接跟手拖拽、焦点礼让与双轨减动效

1. **实心按钮悬停抬影与按下“触底收影”**：
   - `Button`（`primary | secondary | tertiary` × 四语义 × `sm 32px / md 38px / lg 44px`）与 `Fab` 保持恒定温润圆角；全色系实心按钮静息带柔和彩色底影（`--dkf-shadow-accent / success / warning / danger`），细指针悬停混白提亮并抬高底影（`--dkf-shadow-*-hover`），**按下瞬间（`:active` / `data-dkf-pressed="true"`）以 `95ms` 下沉至 `--dkf-press-control (0.972)`、切入暗压底色并同步将 `box-shadow` 收拢归零（触底收影）**，松手以 `240ms` 柔弹恢复；异步点击接入 `120ms` 防频闪窗与 `260ms` 最小驻留，配合 `HoldButton`（`850ms` 充能 / `160ms` 快退）与 `O(1)` 委托柔边水波纹（触屏 `70ms / 8px` 防误触）。
2. **内凹滑槽微影、呼吸光晕圈与按住跟手拖拽吸附**：
   - `Switch` 圆球（`--dkf-shadow-ball-off / --dkf-shadow-ball-on`）、`Checkbox`（两拍内填描边勾选）与 `RadioGroup` 均通过底槽内凹微影（`--dkf-shadow-track-inset`）与悬停/聚焦 `8px ~ 9px` 柔和呼吸光晕圈塑造器物触感（父行保持不裁切溢出，选中卡片采用 `inset` 内环防滚动边裁切）；
   - `Switch` 圆球与 `Segmented` 分段滑块支持 `setPointerCapture` `1:1` 水平跟手拖拽（全程经 `ref` 驱动，零 `pointermove` `setState` 风暴）与松手位置/速度磁吸落位；桌面端（`>= 760px`）`Dialog` 标题栏支持 `setPointerCapture` 跟手拖拽，偏移量写入独立 CSS `translate` 属性并与 `--dkf-vkb-inset` 软键盘避让合成，待 `onOpenChangeComplete(false)` 结束后复位，避免退场或后景缩放退让时跳回屏幕中心。
3. **作品卡片融白静息、子热区焦点礼让与社区细节**：
   - `ThumbCard` 支持视频、插画集、专栏与音频四体裁复合插槽、`@container` 容器查询自适应与 `<article>` 主标题 `::after` 热区铺满（无嵌套 `role="button"`），配套 `SkeletonThumbCard` 三态 `1:1` 像素对齐；静息态融于纯白画布，悬停轻浮 `-6px` 亮出白底柔影与主题色主标题，**指针移入创作者头像/昵称子区域时主标题自动礼让退回常规墨水色**；
   - 配套 `EmojiKaomojiPicker` 颜文字面板与角落 16 步 `22.5°` 弹性旋转的半透装饰大图标 `ShadingIcon`，传递亲切灵动的社区温度。
4. **首帧零穿帮预编译色板、昼夜圆切与双轨 `reduced-motion`**：
   - 首字节内联关键防穿帮样式锁死 `#ffffff / #141416` 底色、`color-scheme` 与未定尺寸裸 `<svg>` 尺寸上限；首帧引导脚本在样式表到达前即写入预编译 `<style data-dkf-palette="true">` 浅/深双态色板（零根元素内联样式污染），明暗切换保持 `O(1)` 的 `data-theme` 翻转与零残留圆形 `ViewTransition`；
   - 命中 `:root[data-reduced-motion='true']` 或 `@media (prefers-reduced-motion: reduce)` 时，收起空间位移、缩放过冲、钟摆摇晃、圆切扩散、阶梯延迟与礼花粒子，同时保留 `120ms` 温和透明度/色彩确认，并**完整保活加载旋转器、温和原地呼吸的不定态进度条与骨架屏（`dkf-reduced-pulse`）及通知倒计时条**。
