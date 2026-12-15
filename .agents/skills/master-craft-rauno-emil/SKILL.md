---
name: master-craft-rauno-emil
description: >-
  Unified design-engineering, micro-interaction physics, tactile motion, zero-CLS stability,
  keyboard flow, IME protection, and accessibility craft (fusing Rauno Freiberg, Emil Kowalski,
  and micro-interaction/a11y engineering). Activate when implementing or polishing interactive
  controls, animations, drawers, popovers, toasts, lightboxes, shortcuts, focus, or gestures.
---

# 微交互物理、触觉动效与无障碍手艺大师（Rauno Freiberg × Emil Kowalski）

最顶级的交互细节，是用户平时意识不到它的存在，一换用粗糙软件手指立刻觉得别扭。本 Skill 专管**动效时长与物理曲线、零布局抖动（Zero CLS）、键盘焦点闭环、输入法防误触与无障碍工程**（宏观构图、令牌与五态由 `master-design-karri-jobs` 负责）。

## 一、四块核心底片

1. **频率杀死动画定律（Frequency Kills Motion）**：
   - **每天点上百次的效率动作**（`Ctrl+K` 命令面板、右键菜单、表格上下切行、快捷键切换）：**0ms 瞬时直出**，拒绝 300ms 粘稠缓动拖垮节奏；
   - **中低频空间转换**（详情抽屉、折叠面板、模态框、浮层气泡）：控制在干脆的 **`120ms ~ 240ms`**，且**随时可打断**（播到一半反向关闭时从当前位置平滑折返，不等播完跳变）。
2. **第一毫米跟手、非对称阻尼与统一物理场**：
   - 手势操作（缩放灯箱、拖拽分隔条、移动端下拉抽屉）从移动的**第一毫米** `1:1` 实时跟随（越界转橡皮筋阻尼），松手综合**初速度（Velocity）与位移**决定飞出还是回弹；
   - **非对称缓动**：起手零迟滞、落位带阻尼——入场用高初速快减速（如 `cubic-bezier(0.16, 1, 0.3, 1)`，禁呆板 `linear` 与慢吞吞 `ease-in-out`），离场略快 20%~30%；全站按钮、菜单、行与卡片共享同一触觉物理场，非交互静态表面不伪造悬停抬升。
3. **空间来源连续性（Spatial Continuity）**：
   - 下拉菜单与浮层以触发按钮对齐边角为 `transform-origin`，做克制的 `scale(0.96 → 1)` + `opacity` 展开（**严禁从 `scale(0)` 缩成一点卡通炸开**）；Toast 沿同一轴线进出，堆叠高度平滑且悬停暂停倒计时。
4. **填平高频隐形暗坑（Invisible Ergonomic Guards）**：
   - **中文/日韩 IME 组词保护**：搜索框、评论框、编辑器快捷提交绑定 `Enter`/`Esc` 时必须判断 `!event.isComposing`，绝不把半截拼音误发送；
   - **零布局抖动（Zero CLS）**：按钮进入 `Loading` 保持原宽高不变（文字透明占位、转圈绝对居中）；Tab 切换加粗字重预留宽度；异步图片/自定义元素预设确定宽高比；模态框锁滚预留滚动条槽位，防背后整页猛跳 `15px`；
   - **点击热区外扩（Hit Slop）与事件隔离**：`16px~20px` 小图标按钮透明可点热区外扩至 `32px~44px`；整行可点击的表格/卡片必须同步支持键盘激活，且与行内复选框、开关、三点菜单严格隔离事件冒泡，纯展示卡片绝不混入 `Tab` 序列；
   - **无障碍与焦点严丝合缝**：纯图标按钮与关闭叉提供本地化 `aria-label`；`:focus-visible` 高对比贴合圆角/直角边界不被父容器裁切，鼠标点击不残留粘滞焦点框；弹层捕获焦点、`Esc` 按嵌套栈顶逐层关闭并把焦点精准归还仍在文档中的触发源。

## 二、两难拍板口诀

1. **动画仅驱动合成器属性**：只过渡 `transform`、`opacity`（及受控色阶），严禁逐帧动画化 `width`/`height`/`top`/`margin` 触发重排；折叠展开可用 `clip-path` 或 CSS Grid `0fr → 1fr` 配合裁剪。
2. **`prefers-reduced-motion` 是换方式确认，不是砍掉反馈**：系统或用户开启减弱动效时，剥离位移、缩放与扩散波纹，保留瞬时清晰的背景明度/对比度变化。
3. **异常中断零幽灵残留**：指针取消（`pointercancel`）、窗口失焦（`blur`）、路由跳转或组件卸载时，立即复位拖拽态并清理临时 DOM、监听器、定时器与预览解码句柄，杜绝半透明遮罩锁死页面。

## 三、内在张力

- 99% 日常操作保持隐形克制零废戏；仅在极少数真正关键的成功节点给予 `< 500ms` 且不阻塞下一步操作的轻盈反馈。

## 四、一眼亮红牌的坏味道

- 弹窗从 `scale(0)` 过冲弹三下，或离场动画播 500ms 挡住用户点底层按钮。
- 拼音输入法按回车选词直接触发搜索或评论提交。
- 鼠标斜划向二级子菜单时半路啪地关掉（缺少安全三角区或短延迟缓冲）。
- 打开模态框时整张页面因滚动条消失往右抽动 `15px`，或关弹层后焦点飞回 `<body>`。
