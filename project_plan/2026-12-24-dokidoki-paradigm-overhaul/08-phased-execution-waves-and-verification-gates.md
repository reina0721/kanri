# 卷 08：分波次实施路线、清退台账与四环闭环验收门禁

[← 上一卷：桌面同步端、CLI 与交付流水线](07-desktop-sync-cli-and-delivery-pipeline.md) · [返回总纲](README.md)

大规模全仓架构重塑最忌讳“拉一个半年不合流的巨型分支把整个仓库拆散”，也最忌讳“只加新封装层却把旧冗余代码留在仓库里双轨腐烂”。本卷按**接缝先行、波次独立可编译可回退、旧资产同波次物理清退、四环闭环（Four-Ring Closure）验收**的原则，编排从 Wave A 到 Wave G 的完整执行路线。

## 一、七大实施波次编排（Wave A – Wave G）

### Wave A：Agent 六维认知底座、根级与多工作区 `AGENTS.md` 自动激活及 `doccheck` 治理（本轮已先行就位）
- **核心交付**：
  - `.agents/skills/` 44 项技能全量对齐（31 项通用/技术栈/交付/场域/光学风格/创作者心性技能无损融合 + 13 项 `kanri-*` 单场域精细工作流）；
  - Git 直接跟踪并自动激活的根级 `AGENTS.md`（已清退 `.agents/templates/` 模板派生机制与 `taskcoord init-agents`）及 `web/AGENTS.md`、`console/AGENTS.md`、`desktop-win/AGENTS.md` 四级路标与 `web/docs/`、`console/docs/`、`backend/docs/guides/` 五维文档索引；
  - `backend/tools/doccheck/governance.mjs` 升级纳管根级与多工作区文档、扩展叶双资产说明书与 `project_plan/*`。
- **准出验收**：`backend/` 下 `make doccheck` 与 `TestToolingAndCommandLiveness` 零告警通过。

### Wave B：后端零外库核心测试解耦、`jobs.db` 第四库隔离与四方 AST 契约守卫
- **前置依赖**：Wave A。
- **核心交付**：
  1. 重构 `backend/tools/testgate`、`backend/tools/devgo` 与 `tests/compat` 存储测试夹具，使 `make verify` 与 `make race` 在**零 Docker、纯 Go WAL SQLite** 下全量零跳过跑通，并将 PostgreSQL / MongoDB 8.0 副本集实测拆分为独立显式适配器门禁；
  2. 新实例默认 `topology.json` 演进为 `config.db`、`data.db`、`jobs.db`、`audit.db` 四库物理隔离（存量三库配置平滑兼容并提供控制台一键热切）；
  3. 聚合 OpenAPI 默认输出收敛至 `backend/.cache/final-openapi.yaml`，并在 `backend/tests/arch/context_sync_facets_test.go` 落地 `TestContextSyncFacets` 四方 AST 对账守卫。
- **准出验收**：拔掉一切外部数据库环境变量与 Docker 容器后，在纯 Linux / WSL 环境连续跑通 `make vet`、`make test-l1`、`make verify`、`make race`、`make surface-check` 与 `make doccheck`。

### Wave C：后端巨型扩展叶自治裂变与 40+ 扩展叶双资产说明书全覆盖
- **前置依赖**：Wave B。
- **核心交付**：
  1. 先以 `stack-0-seam` 抽出窄端口，将 `domains/library/spaces`（>450 KB）无损拆解为核心 `library/spaces`（内部拆分为 `tree / revision / trash / archive / syncport / httpapi` 薄文件）+ 三个自治兄弟叶 `library/links`、`library/templates`、`library/imports`，对外 `/api/v1/spaces/*` 路由与 `ds:` 表结构 100% 兼容；
  2. 重构 `domains/site/runtimeconfig` 为被动 `runtimecfg.schemas@1` 描述符驱动，消解 75.6 KB 中心化 `handler.go`；
  3. 补齐 `backend/docs/specs/{domain-catalog,configuration,i18n-and-expression}.md`，并通过 `kanri-domain-fanout` 不相交写域并行补齐全部 HTTP / Stream 领域叶就近 `README.md`。
- **准出验收**：单文件 Go 实现均回归合理自治粒度；物理删除 `library/imports`、`library/templates` 或 `library/links` 重新生成选集后，`cmd/server` 冷构建与核心空间读写 100% 正常；`TestContextSyncFacets` 全绿。

### Wave D：`web/` 跨宿主单向多包底座、首帧光学防线与 118 KB `index.css` 解构
- **前置依赖**：Wave A（可与 Wave B/C 跨工作区独立并行推进）。
- **核心交付**：
  1. 在 `web/` 建立 `packages/{host-ports,contracts-sdk,i18n,design-system,app-shell}` 单向分层及 `web/tests/arch/*` 6 类静态架构守卫；
  2. 清退 `web/src/lib/api/types.ts`（26 KB）手写影子 DTO，全量切换至 OpenAPI 派生类型 + `@tanstack/react-query` 并行预取（消除 `App.tsx` 启动串行瀑布流）；
  3. 在 `web/index.html` 落地首帧零闪白关键 CSS 与预编译双态色板引导脚本、五语种 `:lang()` CJK 字族路由，彻底拆解并清退 118 KB 单体 `web/src/index.css` 与 `LICENSE.upstream` / `components.json`；
  4. 落地 `AsyncStage`、`MorphSwap`、`FluidCollection`、`CompositeNodeCard`（主热区铺满 + 子区焦点礼让）、实心按钮触底收影、非遮挡加载态、跟手拖拽 `Segmented` 与 `RollingNumber`，将 `FolderView.tsx`（85 KB）、`DocumentView.tsx`（77 KB）、`SettingsPage.tsx`（72 KB）、`SpaceSettingsPage.tsx`（70 KB）拆解为职责清晰的领域子组件，并按域拆分 488 KB 单体词包。
- **准出验收**：`web/` 下契约零漂移检查、6 类 `tests/arch/*`、五语种对齐、Vitest 单测、生产分包体积预算及 Chromium/WebKit 双引擎首帧零闪白与无障碍 E2E 全绿。

### Wave E：`web/` 可视化优先双模编辑统一、1C1G Office 单核收敛与 GitHub 仓感升级
- **前置依赖**：Wave D。
- **核心交付**：
  1. 落地 `UnifiedEditorShell` 与 `DocumentCommandBus`，合并近 61 KB 的双轨冗余工具栏，将 Markdown、CSV/TSV、JSON/YAML/TOML/INI/ENV/Ignore 统一为「可视化默认态 + `MorphSwap` 无损注释保真源码热切」，理顺签出锁与 Yjs 实时协同会话边界；
  2. 将 Office 只读预览收敛至 `@silurus/ooxml` 单一高保真 WASM 内核 + 高密级服务端安全光栅化回退，物理清退旧重复预览组件，打磨外置 OnlyOffice 离线/熔断原位状态胶囊与一键恢复；
  3. 上线目录页内联 `README.md` 导览渲染、键盘 `/` 或 `t` 瞬发文件快搜、结构化数据行列级版本语义 Diff 与空间修订摘要。
- **准出验收**：全格式无损往返测试（含注释/未知块/畸形语法保护）、1C1G 容器内存峰值压测、外置 OnlyOffice 断网/熔断混沌降级 E2E 全部通过。

### Wave F：`console/` 高密度治理工作台去模板化与 `175 KB admin-api.ts` 彻底清退
- **前置依赖**：Wave B。
- **核心交付**：
  1. 建立 `console/{ui,sdk,platform,domains,app,tests}` 五层显式单向结构与 `console/tests/arch/*` 架构守卫；
  2. 移除 `axios`、`netlify.toml`、`cz.yaml`、`components.json`、`LICENSE.upstream`，以 `console/sdk` OpenAPI 编译期派生客户端**彻底替换并删除 175.5 KB 的 `src/lib/admin-api.ts`**；
  3. 按 8 大治理域拆分 1.24 MB 五语种单文件词包及 `users`（103 KB）、`compliance`（97 KB）、`mobility-panel`（84 KB）、`diagnostics-panel`（79 KB）、`acl`（75 KB）等巨型单体组件，将 `__screenshots__` 迁入 `tests/browser/`；
  4. 落地首帧零闪白引导、零色度五层表面明度阶梯、`tabular-nums` 数据表稳态与 Step-Up 高敏提权无损重放闭环。
- **准出验收**：`console/` 下 OpenAPI 零影子守卫、单向分层守卫、`knip` 零死代码、五语种对齐及真实 Headless Chromium 治理全流程测试全绿。

### Wave G：`desktop-win/` 同步内核抽离、`cli/` 契约共源与全路径 PR CI 上线
- **前置依赖**：Wave C、Wave E、Wave F。
- **核心交付**：
  1. 将 `desktop-win/internal/engine/engine.go`（77 KB）拆解为纯平台无关同步状态机子包与 `HostPorts`（Win32/CFAPI/WinCred 适配层），在 Linux 环境开启同步核心 `-race` 并发故障注入测试；
  2. 落地 `desktop-win` / `cli` 对后端 OpenAPI 的字段一致性自动校验；
  3. 上线 `.github/workflows/{backend,web,console,desktop-and-cli}.yml` 独立路径 PR 快速门禁，并校准 WSL 无 Docker Desktop 下的 `dev-scaffold/` 高速热重载体验。
- **准出验收**：全仓五端构建、架构守卫、契约对账、竞态测试与多架构静态发布审计（`make release-audit`）全绿。

## 二、精确到文件的历史遗产清退台账（Retirement Ledger）

为防止“重构后新旧两套代码并存”，以下目标在对应波次验收绿灯的同一提交内执行物理清退：

| 所在波次 | 待物理清退或彻底拆解退休的存量路径 | 替代它的新权威落位 |
|---|---|---|
| Wave A（已执行） | `.agents/templates/AGENTS.md` 模板目录、`.gitignore` 中 `/AGENTS.md` 忽略项、`taskcoord init-agents` 及旧 5 项粗粒度 `kanri-*` 技能目录 | Git 直接跟踪并自动激活的根级 `AGENTS.md` 与 `.agents/skills/kanri-*` 13 项精细化单场域工作流技能 |
| Wave B | Git 跟踪态 `backend/extensions/catalog/serverfull/openapi.generated.json` | 本地生成缓存 `backend/.cache/final-openapi.yaml` + `surface-lock.json` |
| Wave C | `backend/extensions/domains/library/spaces/internal/store/imports.go` 及 `spaces` 内嵌的双链/模板混杂存储代码 | 独立自治叶 `domains/library/{imports,templates,links}` |
| Wave D | `web/src/index.css`（118 KB 单体）、`web/src/lib/api/types.ts`（26 KB 手写影子 DTO）、`web/src/locales/*/kanri.json`（全站单包）、`web/components.json`、`web/LICENSE.upstream` | `web/packages/{design-system,contracts-sdk,i18n,domains/*}` |
| Wave E | `web/src/features/editor/{MarkdownToolbar,markdown/WysiwygFormatToolbar}.tsx` 双套割裂大工具栏；`web/src/features/preview/{SpreadsheetPreviewViewer,PresentationSlideViewer}.tsx` 旧重复预览层 | `UnifiedEditorShell` + `DocumentCommandBus`；`@silurus/ooxml` 单核高保真预览适配器 |
| Wave F | `console/src/lib/admin-api.ts`（**175.5 KB 手写影子层**）、`console/src/locales/*.json`（1.24 MB 全站大包）、`console/{netlify.toml,cz.yaml,components.json,LICENSE.upstream}`、`console/src/features/*/__screenshots__/` | `console/{sdk,ui,platform,domains/*/locales}` 与 `console/tests/browser/__screenshots__/` |
| Wave G | `desktop-win/internal/engine/engine.go`（77 KB 单文件大结构体） | `desktop-win/internal/engine/{coordinator,puller,pusher,conflict,lifecycle}` + 窄宿主接口 |

## 三、六项架构可移除性与可替换性破坏实验（Removability & Swap Drills）

每一关键底座波次收官时，通过自动化冷构建与替换实验验证解耦不是“纸面分层”：

1. **可选领域叶物理拔除实验**：在临时构建树物理删除 `domains/library/imports`、`domains/library/links`、`domains/library/officeedit` 或 `domains/sync/desktop`，重跑 `extcatalog generate` 后 `cmd/server` 零编译错误启动，核心空间与文件读写正常；
2. **主 HTTP 传输无关实验**：验证 `cmd/async-worker` 与 `cmd/data-maintenance` 选集零 HTTP 业务路由耦合、独立启停排空；
3. **底层存储驱动零业务 Diff 替换实验**：同一套领域扩展叶在零代码改动下，无缝通过纯 Go SQLite、PostgreSQL 与 MongoDB 兼容测试及在线迁移切流；
4. **外置重算力节点断连实验**：强杀或阻断 OnlyOffice、Gotenberg 与外置检索引擎网络，验证 `web/` 与 `backend/` 100% 优雅回退至本地 WASM 只读预览与内嵌检索，零 goroutine 泄漏、零请求雪崩；
5. **启动中途故障逆序回滚实验**：在最后一个扩展单元 `Start` 阶段注入失败，断言前序已打开的 SQLite/连接池、监听套接字与后台协程按严格拓扑逆序 100% 释放停稳；
6. **前端设计系统原语封装纯净度实验**：静态扫描 `web/packages/domains/*` 与 `console/domains/*`，确认零直接导入底层无头第三方库、零手写后端 DTO、零裸调宿主持久存储。

## 四、每一波次交付的四环闭环（Four-Ring Closure）准出标准

任一波次或子模块宣称完成前，必须同时闭合四环：

1. **第一环（纯粹实现与薄入口）**：模块入口仅做声明与构造委派，复杂逻辑内聚在职责单一的 `internal/` 或受管包内，无上帝文件与硬编码魔法值；
2. **第二环（显式契约绑定与资源账本）**：具名能力静态绑定、OpenAPI / 派生 SDK 自动同步、所有后台任务与句柄均挂载在确定性排空释放链上；
3. **第三环（视觉器物与无障碍体验自洽）**：首帧零闪白、五语种 CJK 字族与词条完整对齐、键盘焦点与输入法保护闭合、`reduced-motion` 双轨降级自然，关联变化已同步更新至活体交互备忘录；
4. **第四环（旧债清退与红绿门禁实证）**：真实消费方已全量接管、同波次历史重复代码已物理删除，且新增的静态架构守卫与回归测试均通过“红灯负向对照 → 绿灯实跑通过”双重验证。
