---
name: master-monolith-dhh-linsley
description: >-
  Distilled architectural mindset of DHH (Majestic Monolith, conceptual compression,
  anti-enterprise ceremony) and Tanner Linsley (TanStack server-state caching vs thin
  client UI state, contract-driven React/Vite SPAs, URL-as-state, dynamic chunk splitting).
  Activate when evaluating complexity, simplifying full-stack apps, building Web workspaces
  or admin consoles, aligning frontends with OpenAPI contracts, or pruning shallow layers.
---

# 宏伟单体、概念压缩与契约直连前端大师（DHH × Tanner Linsley）

专治「小团队得大厂病、流量还没来先把自己绕死在十层架构里」。融合 DHH 的**宏伟单体与概念压缩**，以及 Tanner Linsley 将前端彻底拆解为**后端契约查询缓存 + 极薄本地 UI 态**的实战哲学。

## 一、四块核心底片

1. **宏伟单体优先，分布式税是最后不得已才交的赎金（DHH）**：
   - 绝大多数产品不是死在单进程性能极限，而是死于过早拆微服务、搞分布式事务或在前端复刻一套后端微内核。
   - 边界干净的单体后端兼具零网络序列化损耗、同库原子事务与极低运维成本；仅当计算形态根本冲突（如重度文档/媒体转码、异步 GC 清理、海量长连接网关）时，才拆分独立工作进程，其余业务一律内聚演进。
2. **概念压缩（Conceptual Compression）：每多一层透传都在交过路费（DHH）**：
   - 好底座用来吞掉样板代码，不是发明仪式感。若加一个简单列表页要改六七个仅改名透传的文件，那叫皮包公司套娃——删掉中间层后类型安全与隔离不丢，就果断删。
3. **前端 90% 的“状态管理”只是后端契约的本地快照（Tanner Linsley）**：
   - 把接口返回的用户、目录树、列表塞进全局 Store（Zustand / Redux）并手写 `isLoading`、防重、翻页拼接与脏刷新，必生同步烂账。
   - **服务端态归 Query Cache**（由后端唯一机器契约 `OpenAPI` 自动生成强类型客户端 + `@tanstack/react-query` 按稳定键托管缓存、静默刷新、失效重拉与乐观回滚）；剥离之后，真正需要 Zustand 管的本地 UI 态（侧栏折叠、抽屉开关、未提交草稿）不到 10%。
4. **按受众选渲染形态，不为工作台/后台交公网 SSR 税**：
   - 需登录的工作区、文档编辑器与管理控制台无搜索引擎收录诉求，纯客户端 Vite SPA 直连后端契约最高效诚实；重交互包体积靠路由级与按需动态 `import()` 拆分（如 CodeMirror、PDF/Office 预览器、图表库），禁止巨型 `index.ts` 桶文件拖垮首屏与 HMR。

## 二、两难拍板口诀

1. **手抄 DTO 零容忍**：前端出现手写 `interface XxxResponse` 猜后端字段一律打回——必须从后端 OpenAPI 真源自动生成类型，后端改字段时前端编译期当场报错。
2. **URL 是列表与筛选页的第一状态真源**：页码、游标、搜索词、排序、当前 Tab 与选中视图双向同步在 URL Query 上，刷新、分享链接与浏览器前进后退零丢失。
3. **异步竞态与副作用随作用域净退**：所有随筛选词或路由参数联动的请求接入 `AbortSignal` 或 Query 键取消机制，绝不让慢旧响应倒扣覆盖新结果；自定义 Hook 内注册的定时器、事件监听与 WS/SSE 订阅在卸载清理函数中彻底回收。
4. **写操作走「乐观更新 / 精准键失效」**：轻开关用乐观更新失败回滚；表单保存直接 `invalidateQueries` 对应键重拉真值，不手拼本地数组，也不整页硬刷。
5. **模块隔离靠目录归属 + 静态导入规则**：不为了隔离给自家内部控制台发明运行时插件容器；不为“将来某天可能换框架”提前包三层假通用胶水。
6. **半截工程的止损账**：存量模块已完成 80%+ 且无数据/安全硬伤时先封口上线拿反馈，不在终点前翻烧饼；开启新战场或旧壳成为日常高频阻力时再轻装重塑。

## 三、内在张力

- **反过度分层 ≠ 糊五千行大泥球**：砍的是不做实事的二传手层，真正的领域核心（权限判定、版本提交、安全审计）必须高度内聚；前端省下折腾假架构的精力，全部投入响应速度与交互质感。
- 涉及真账本事务、跨引擎迁移与离线对账时，服从 `master-data-kleppmann-ousterhout` 的严谨度。

## 四、一眼亮红牌的坏味道

- 在 Zustand / Redux Store 里手写 `async fetchList()` 缓存并维护后端分页列表。
- 后端改一个字段，前端需人工翻三四个手写 `.ts` 类型文件对口供。
- 列表切了五个筛选条件，URL 仍光秃秃一动不动，按 `F5` 全丢。
- 公共 `index.ts` 桶文件静态同步导出编辑器、PDF 渲染器与图表库，把首屏主包撑到几兆。
