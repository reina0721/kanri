---
name: style-luminous-acrylic-expressive
description: >-
  Use ONLY when designing, building, restyling, or reviewing interfaces that
  explicitly opt into the clean luminous acrylic and expressive tactile style:
  crisp pure-white light canvas showcasing vivid high-lightness pastel accents
  mixed in OKLab, borderless block surfaces separated by luminance steps and
  soft silver-tinted air halos, high-saturation specular frosted-glass floating
  chrome, stable-corner tactile press sink with touch-protected feathered water
  ripples, zero-flash circular theme ViewTransitions, and damped 3-layer stacked
  notifications.
---

# 净白清透光学亚克力、鲜活高明度主色与细腻触觉流派准则

本文件属于**按需显式挂载的特定视觉与交互流派包（`style-*`）**，仅在目标工作区明确选定「净白清透画布 + 高明度二次元鲜活主色 + 无框光学亚克力浮岛 + 柔和染光水波纹与克制阻尼动效」风格时激活。跨流派通用的几何零抖动、焦点栈与输入法保护遵循 `frontend-design-mindset` 与 `master-craft-rauno-emil`。精确色彩混色比、缓动曲线与组件族配方见 [optical-and-spring-recipes.md](references/optical-and-spring-recipes.md)。

## 核心判断模型

### 1. 90% 净白画布衬托鲜活高明度主色与清透语义色
- 清透灵动感的根源在于**底子极净、点缀极亮**——若把大画布、输入框与阴影统统染上主题色雾，再把鲜亮主色按小字号正文对比度往黑里压，整屏立刻沦为浑浊老气的脏色水。
- **净底亮色配比法则**：
  - **画布与中性底槽零色雾污染**：浅色主画布保持 **100% 纯净白 `#ffffff`**（占视口 90% 以上面积），内凹输入槽、验证码格与分段轨采用零色相极浅净灰（`rgb(0 0 0 / 0.034)`），正文采用干净深中性色（`#1f2328`），深色主画布采用克制净曜黑（`#141416`）与微提亮卡片层（`#1e1f23`），绝不在顶部铺设大面积半屏彩色雾罩；
  - **主色与四级语义色保持高明度清透感，悬停混白提亮**：主交互色（如清透樱花粉 `#f06e8e`）及成功绿（`#10b981`）、警告琥珀（`#f59e0b`）、危险珊瑚红（`#ef4444`）均原色直出不压脏；指针悬停时在 `OKLab` 空间向白色混入 `15% ~ 20%` 使控件像透光糖果般微微提亮并绽放柔和同色光晕，按下时仅混入 `4% ~ 8%` 黑色收稳；仅当色值相对亮度较高（`Y > 0.42`）时自动将实心按钮文字翻转为深色墨水 `#18181b`；
  - **银灰主导的空气光晕投影**：卡片与浮层的环境阴影以 **`80%` 浅银灰 `#b3b3b3` 混入 `20%` 主题色**（以低不透明度弥散），既有温润呼吸感又绝不染脏白底；骨架屏微光保持纯中性净灰流光，绝不染粉蓝脏色。

### 2. 块元素零外描边（Zero Outer Border on Blocks）与实虚双层舞台
- 凡自身已具备底色填充、毛玻璃模糊或悬浮阴影的“块元素”（顶栏、侧边浮岛、单多行输入框、验证码格、下拉/联想框、页签栏、分段器、分页器、手风琴、横幅提示、内容卡片、色卡、开关轨道、菜单、抽屉与弹窗），再额外勒一圈 `1px` 深色外框线，会制造“块套线”的生硬割裂感。
- **全面减法与材质分流**：
  1. **块级原语统一 `border: 0`**：输入框与文本域靠净灰内凹底色与聚焦/报错时底部中心展开的 `2px` 主题色/珊瑚红底线界定；开关与滑条靠纤细无框内凹轨与悬浮发光圆球界定；水平/垂直页签、排序器与下拉激活项仅以 `3px` 圆头主题色胶囊条锚定当前项；手风琴与菜单分组之间靠留白或极淡明度柔线分隔，不画生硬灰黑框；
  2. **内容卡片静息融白、悬停浮起**：信息流作品卡在静息态零边框、零底框、零 `backdrop-filter`，图文直接呼吸于纯白画布之上；仅在细指针悬停（`:hover:not(:active)`）时整卡平滑上浮 `-6px`、浮现纯白托底与柔和空气光晕并将标题染亮为主题色；
  3. **常驻悬浮壳与浮层独占无框通透亚克力**：仅对悬浮胶囊导航 Dock、吸顶搜索顶栏、下拉菜单、气泡提示、颜文字浮窗、抽屉与模态窗开启双前缀 `-webkit-backdrop-filter` / `backdrop-filter: blur(20px ~ 28px) saturate(180%)`，配 `border: 0`、纯白极细内侧高光反射与轻柔空气阴影；所有毛玻璃容器锁死静态圆角，严禁过渡宽高或圆角；命中减弱透明度或关闭开关时自动退回干净实心表面。

### 3. 稳态温润圆角点击感、频次分级瞬发与零闪烁昼夜圆切
- **常规按钮圆角恒定不变方**：按钮（主/次/从 × 默认/成功/警告/危险）、软图标按钮与悬浮主动作按钮保持恒定温润圆角，指尖回馈由 `pointerdown` 即时微沉缩放（`scale(0.972)`）、光晕内收与柔和羽化多波水波纹共同完成；触屏指针启用 **`70ms` 滚动防误触窗**（位移 `> 8px` 静默取消），复合卡片严格隔离内部子按钮与复选框冒泡；达成关键里程碑时可触发轻量五彩纸屑反馈（`reducedMotion` 下静默跳过）。
- **高频瞬发与跟手物理**：右键上下文菜单 `0ms` 瞬时直出；同一工具栏相邻 `Tooltip` 启用 `0ms` 热交接且触屏设备自动静默；滑条与底部抽屉通过 `setPointerCapture` 保持 `1:1` 跟手追踪，退场遮罩与浮层首帧即刻 `pointer-events: none`；高危确认框（`AlertDialog`）默认禁点遮罩误关并将初始焦点置于安全取消按钮。
- **零残影、零二次闪烁的昼夜圆形 `ViewTransition`**：调用 `startViewTransition` 前通过 `adoptedStyleSheets` 全局锁死全树及视图过渡伪元素的 `transition: none !important` 并同步刷新计算样式；伪元素 `clipPath` 动画声明 `fill: 'forwards'` 并在 `vt.finished` 后隔帧解锁。

### 4. 七大基础组件族 100% 设计系统内聚（拒绝业务层临时私造控件）
- 业务视图必须 100% 由设计系统统一打磨的七大组件族（动作与微庆典、输入与验证码、选择与弹性滑条、导航与分页折叠、浮层菜单与阻尼抽屉、进度骨架与异步状态、头像徽标与媒体展示）拼装而成，严禁在设计系统之外裸写原生 `<button>/<input>/<select>/<textarea>` 或暴露操作系统原生 `<input type="color">` / 粗糙默认滚动条。

## 高发缺陷征兆（交付前逐帧截图自审必查）

- 浅色模式下切换蓝色或粉色主题，空白画布、输入框或骨架屏偏离纯净白/纯净灰而被染成一片浅蓝雾或脏粉水。
- 输入框、下拉框、分页器、手风琴、横幅提示、菜单、抽屉或卡片外圈出现肉眼可见的 `1px` 灰黑边框线，或输入框报错时勒出刺眼的四边红框而非底部 `2px` 珊瑚红展开条。
- 按钮按住中间帧圆角突跳变尖，或水波纹结成不羽化的深色硬圆饼。
- 昼夜切换圆弧扩到一半的中间帧里，深色半区残留亮白色块，或动画收尾二次闪白。
- 浮窗、抽屉或自定义取色器被模态框层级遮挡、窄屏下撑破视口引发横向滚动条，或连发 Toast 无阻尼堆成贴边死砖。
