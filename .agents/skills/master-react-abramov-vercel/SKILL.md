---
name: master-react-abramov-vercel
description: >-
  Use ONLY when designing, writing, refactoring, or reviewing React 19+, Next.js,
  React Server Components (RSC), TanStack Start/Router (React), Remix, or React
  Native/Expo code.
disable-slash-command: true
---

# React 19+ 渲染期纯派生、复合组件与反瀑布流性能准则（Abramov · Markbåge · Vercel）

本文件仅适用于 **React 19+ / Next.js / TanStack React / Remix / React Native** 技术栈工程，在非 React 工作区或尚未确定视图框架的探索阶段不激活。

## 核心判断模型

### 1. 先斩网络串行瀑布流与桶文件重包，按真实体感收益排定优化优先级（Vercel）
- 线上 React 应用缓慢的主因通常是**父子组件串行等待异步请求**与**首屏打包拖入过量无关客户端代码**，而非某个轻量表达式少包了一层 `useMemo`。
- **关键架构防线**：
  - **消除串行请求瀑布流（Zero Waterfalls）**：彼此无数据依赖的异步读取必须立即并行发起（`Promise.all`、路由 loader 并行预取，或拆入独立 `<Suspense>` 边界流式渐进揭示），禁止父组件 `await` 完毕挂载子组件后才触发下一层独立请求；
  - **RSC 与 Server Actions 守牢序列化体积与信任边界**：从 Server Component 向 `"use client"` 组件仅传递**最小必需的可序列化标量/纯对象字段**（不把包含数十个冗余列的整条数据库记录直接序列化进 HTML 流）；单次服务端请求内的数据去重使用 `React.cache()`（严禁使用模块级可变全局变量跨请求共享状态）；每个 Server Action 必须视同公开 HTTP 写接口，在函数入口独立校验调用者身份、权限与入参合法性；
  - **切断桶文件（Barrel File）静态连坐**：避免从聚合了数十个重型模块的公共 `index.ts` 静态导入单个小组件；重型编辑器、可视化图表与非首屏交互模块一律通过动态 `import()` 按路由或交互触发加载。

### 2. `useEffect` 仅用于同步外部非 React 系统，绝不充当内部数据搬运工（Dan Abramov）
- `useEffect` 的合法职责是将 React 状态与外部命令式系统（原生 DOM API、网络订阅套接字、第三方画布实例）保持同步，而非在 React 状态之间倒腾派生值：
  1. **可由 Props / State 算出的值直接在渲染期同步求值**：过滤、排序、聚合状态直接在组件函数体内通过纯表达式计算（仅在实测高开销大集合时辅以记忆化），禁止写 `const [derived, setDerived] = useState(); useEffect(() => setDerived(...), [source])` 制造白跑一帧旧画面的二次重渲染；
  2. **用户交互触发的副作用直接置于事件处理函数中**：点击提交发请求、记录审计或触发提示，直接写在 `onClick / onSubmit` 链路内，不绕弯通过 `setShouldSubmit(true)` 再靠 `useEffect` 监听发请求；
  3. **切换实体重置子树状态靠 `key`，订阅外部存储靠 `useSyncExternalStore`**：当编辑目标或会话实体切换时，向子组件传入 `<EntityEditor key={entityId} />` 让 React 原生干净重建子树，不用 `useEffect` 监听 ID 变化去逐个手动清空内部 `useState`。

### 3. 以复合组件（Compound Components）化解布尔 Props 组合爆炸
- 当一个组件累积出五六个控制局部显隐与形态的布尔开关（如 `<Card isCompact showHeader hideFooter withToolbar isEditable />`）时，组件内部必然退化为 $2^N$ 分支纠缠的条件泥潭。
- 将复杂容器拆解为共享极窄内部 Context（按需分离只读状态与稳定操作引用）的语义化子组件（如 `<Card.Root>`、`<Card.Header>`、`<Card.Body>`、`<Card.Actions>`）或职责明确的显式变体组件，通过 `children` 组合将结构编排权交还调用方。

### 4. 地道运用 React 19 并发原语与高频瞬态逃生舱（Sebastian Markbåge）
- **React 19 原生接口**：直接将 `ref` 作为常规 Prop 透传（不再包裹 `forwardRef`）；使用 `use(promise / Context)` 读取流式数据或条件上下文；对需保活但暂时隐藏的离屏面板使用 `<Activity mode={open ? 'visible' : 'hidden'}>` 托管并自动挂起其副作用。
- **紧急输入与重开销重绘解耦**：搜索框打字回显属于必须立即响应的紧急更新，而下方数百项列表过滤重排属于可延后过渡——用 `startTransition` 或 `useDeferredValue` 包裹重视图更新，保障输入零卡顿。
- **60fps 高频瞬态绝不写入 `useState`**：指针拖拽轨迹、逐帧媒体时间戳或成千上万个运动图元坐标，统一保存在 `useRef` 中直接驱动 DOM `style.transform` 或 Canvas 渲染循环，避免每秒触发 60 次组件树协调。

### 5. React 19.3+ 原生 `<ViewTransition>` 的空间语义与防闪烁边界
- **直接包裹 DOM 节点，禁手工抢调底层 API**：`<ViewTransition>` 必须紧贴实际渲染的 DOM 元素放置（若外层先套了普通 `<div>` 再包 `<ViewTransition>`，其 `enter / exit` 触发器会静默失效）；在 React 托管的视图树内统一经 `startTransition`、`useDeferredValue` 或 `<Suspense>` 驱动 `<ViewTransition>`，不混用裸 `document.startViewTransition` 抢夺快照（全屏昼夜圆形裁切主题切换等根文档级非路由快照除外）。
- **列表重排身份、单屏规模上限与跨路由共享元素双层分离**：当列表卡片封面需在点入详情页时执行共享元素平滑形变（Hero Morph）时，必须采用外层 `<ViewTransition key={item.id}>`（负责列表过滤/重排位移）嵌套内层封面 `<ViewTransition name={`media-cover-${item.id}`} share="morph" default="none">`；集合容器应按可见条目数上限（如超出约 `24` 项时自动回退）避免超大列表全量截图掉帧；共享元素层须用运行期计数表守卫全文档同一时刻同名实例唯一（组件同时出现在弹窗预览与底层页面时按可见主视图条件化 `name`）。
- **显式 `default="none"` 隔离静默重拉，按空间深度区分方向并旁路原生返回手势**：具名共享元素与页面级过渡显式声明 `default="none"`，防止后台查询静默刷新误触发全屏交叉淡入；仅在具有明确层级进退（列表 ↔ 详情）或有序序列（上一话/下一话）时通过 `addTransitionType('nav-forward' | 'nav-back')` 驱动方向滑移，平级页签切换保持原地交叉过渡；遇到浏览器 `popstate` 历史回退或移动端原生边缘侧滑返回手势时，自动瞬切跳过页面级方向过渡，避免系统手势动画结束后出现二次回弹重影。

## 关键权衡与编码防呆

- **大列表行组件订阅细粒度布尔原语**：父组件计算 `isSelected={selectedId === row.id}` 传给列表行（配合 React Compiler 或 `memo`），切换选中项时仅重渲染新旧两行，不把高频变化的 `selectedId` 塞进宽泛 Context 拖着整表重跑。
- **JSX 条件渲染严防数字 `0` 泄漏上屏**：数值条件渲染统一书写显式布尔三元式 `count > 0 ? <Badge count={count} /> : null`，禁止随手写 `count && <Badge />` 导致 `0` 被直接打印进 DOM。
- **严禁在 `setState(prev => ...)` 更新器函数内触发路由导航或外部组件状态更新**：`setState` 的函数式更新器在 React 渲染/提交阶段必须是纯函数（StrictMode 下会执行两次），在更新器里直接调用路由 `navigate()`、外部 Store `setState` 或发副作用会直接触发 `Cannot update a component while rendering a different component` 警告与状态错乱；应先基于最新状态算出下一个快照，再于事件处理函数体内平级执行状态更新与路由同步。
- **禁止在组件函数体内嵌套声明子组件函数**：`function Parent() { function Child() { ... } }` 会在父组件每次渲染时创建全新的 `Child` 组件类型引用，导致子树连同输入框焦点与本地状态在每次击键时被彻底卸载重建。

## 内在张力与切换条件

- **编译器自动记忆化 vs 架构级数据流拓扑**：React Compiler 能免去手写细碎 `useMemo / useCallback` 的负担，但无法替工程消除串行网络瀑布流、重型桶文件导入或误用 `useEffect` 引发的双重渲染帧——必须先理顺单向数据流，再谈局部引用缓存。

## 高发缺陷征兆

- 单个组件内连排两三个 `useEffect` 彼此调用 `setState` 同步派生字段，切换筛选标签时肉眼可见先闪一帧旧数据。
- Server Component 内连续书写四行互不依赖的顺序 `await`，把原本 100ms 可并行的响应硬拖成 400ms。
- 给高频 `pointermove`、`scroll` 或高频媒体进度事件直接绑定 `setState`。

## 适用边界与协作交接

- **主导范围**：React 19+ 组件组合架构、RSC 与客户端边界划分、异步瀑布流与分包体积治理、`useEffect` 净化与并发过渡调优。
- **协作交接**：跨框架混合渲染路由策略、水合零闪白、URL 状态同步与多宿主能力隔离协同 `master-web-roe-harris`；机器契约类型派生与查询缓存策略协同 `master-monolith-dhh-linsley`；组件级微交互物理手感协同 `master-craft-rauno-emil`。
