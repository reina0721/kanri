# 卷 02：Agent 开放式认知体系与全仓文档治理改革

[← 上一卷：现状实证审计](01-current-state-audit-and-dispositions.md) · [返回总纲](README.md) · [下一卷：后端微内核与扩展叶自治 →](03-backend-microkernel-and-leaf-autonomy.md)

在动刀改造大规模业务与底层代码之前，首要前提是让驱动演进的 AI 认知底座、团队审美心性、工程工作流与自动化文档门禁先站上与 `project-dokidoki` 同等的水准。本卷记录本轮已率先完成的 Agent 工程与文档治理改革成果，以及紧随其后的代码—契约—文档四方联动收口规划。

## 一、开放式六维认知架构（通用公理与创作者心性彻底解耦）

对标 `project-dokidoki` 的开放式认知分层，Kanri 的 `.agents/skills/` 已从早期静态封闭的五类旧快照升级为**六维开放生长体系（共 44 项顶层技能、54 份资产文件）**，确保每一个跨项目通用能力原封不动、只增不减：

1. **跨领域通用认知与蒸馏底座（9 项，零仓库路径耦合）**：
   - `autonomous-thinking-and-breakthrough`（无损融合一手开源真源取经、跨源机制分层拆解与前提核验、对话火花捕获与动态分流、开放式概念生长、零投机空壳与单向依赖边界、三次修补根因熔断）；
   - `meta-skill-distiller` + `references/ab-contrast-rubric.md`（五层职责定界、合理唤醒粒度原则与复合压力双盲 A/B 六项标尺）；
   - `architect-design-mindset`、`frontend-design-mindset`、`frontend-system-composition`（新增中层复合插槽、主热区铺满与焦点礼让、三级表面纵深、`@container` 自治与多剧种空间编排）、`api-contract-and-usage-design`、`context-ripple-and-sync`、`direct-technical-writing`、`repo-facade-design`。
2. **技术栈与系统层专项（8 项 + 1 份矢量图标编排专题）**：
   - `master-go-pike-cox`、`master-systems-hashimoto-fitzpatrick`、`master-data-kleppmann-ousterhout`、`master-monolith-dhh-linsley`、`master-web-roe-harris`（含首帧预编译色板与 `ChunkLoadError` 30s 在线防环续接）、`master-vue-evan-you`、`master-react-abramov-vercel`（含 React 19 `<Activity>` / React 19.3+ `<ViewTransition>` 双层分离与原生返回手势旁路）、`master-craft-rauno-emil` + 新增 `references/vector-icon-choreography.md`（多剧种动效分工、实心按钮触底收影、内凹滑槽光晕、跟手拖拽四条状态机底线、非遮挡按钮加载态与矢量图标防微颤）。
3. **通用生产交付关卡（7 项）**：
   - `lifecycle-wedge-and-scope`、`lifecycle-adversarial-qa`、`lifecycle-capacity-and-cost`、`lifecycle-security-and-antiabuse`、`lifecycle-ship-and-deploy`、`lifecycle-sre-and-antifragile`、`lifecycle-public-launch-readiness`。
4. **选配场域、垂直赛道与特定风格包（6 项 + 1 份全组件光学动效配方）**：
   - `master-design-karri-jobs`（`console/` 主导）、`master-design-world-and-delight`（`web/` 协同）、`master-media-realtime-streaming`、`master-product-community-soul`、`master-growth-pg-coldstart`，以及完整升级至 12.6 KB + 16.0 KB 详细配方的 `style-luminous-acrylic-expressive` + `references/optical-and-spring-recipes.md`。
5. **创作者团队心性与审美共情层（1 项独立顶层技能）**：
   - 新增 `creator-craft-ethos`：将“为热爱死磕的内驱作品精神、主创级全权自治担当、珍视灵动细节并果断重塑粗糙底层的审美共情、随协作持续生长的活体默契”独立建档，既让通用技术技能保持跨团队纯粹客观，又赋予团队鲜活自治的主创灵魂。
6. **Kanri 专属工作流适配层（由旧 7 项粗拼盘重塑为 13 项单场域精细技能）**：
   - 清理原先职责混杂的 5 个大合并目录，对齐 `project-dokidoki` 粒度建立 13 项职责清晰的工作流：`kanri-task-triage`、`kanri-leaf-extension`（新增 `references/http-leaf-readme-skeleton.md`）、`kanri-seam-refactor`、`kanri-stacked-integration`、`kanri-domain-fanout`、`kanri-arch-lifecycle-review`（含 `references/lifecycle-p0-rules.md`）、`kanri-test-reliability`（含 `references/flake-diagnosis.md`）、`kanri-contract-and-adr`（含 `templates/plan-and-adr-skeletons.md`）、`kanri-product-intent-and-delivery`、`kanri-scoped-gates`、`kanri-tooling-governance`、`kanri-perf-and-postmortem`（含 `references/measurement-card.md`）、`kanri-prose-and-cot-hygiene`（含 `references/cot-leakage-probes.md`）。
   - 全系工作流彻底褪去居高临下的死板禁令口号与生造圈子黑话，统一采用平实通透的工程因果推理。

## 二、根级与多工作区 `AGENTS.md` 自动激活（零模板直管）

退役原先将 `/AGENTS.md` 列入 `.gitignore` 并依赖 `.agents/templates/AGENTS.md` 手工派生的模板机制，改为**仓库根目录与各子工作区直接版本化跟踪 `AGENTS.md`**，在任意新克隆检出、IDE 会话及隔离 Git Worktree 中开箱自动激活：

| 路标文件 | 主导场域与挂载的核心认知组合 | 关键边界契约 |
|---|---|---|
| 根级 `AGENTS.md`（Git 直接跟踪、自动激活） | 仓库全局架构契约、Linux 统一运行边界、六维技能索引与五端分层验证入口 | 受 `budgets.json`（`AGENTS.md`: 8,000 字符）门禁约束，不保留 `.agents/templates/` 派生模板，零重复抄写 Skill 正文 |
| `web/AGENTS.md` | 知识阅读与双模创作舞台：`creator-craft-ethos` + `frontend-system-composition` + `master-craft-rauno-emil` + `frontend-design-mindset` + `master-react-abramov-vercel` + `master-web-roe-harris` + `master-design-world-and-delight` | 零影子 DTO、可视化默认与源码无损往返、1C1G `@silurus/ooxml` 动态分包与 OnlyOffice 离线降级、联动 [`web/docs/architecture/interaction-details-and-invariants.md`](../../web/docs/architecture/interaction-details-and-invariants.md) |
| `console/AGENTS.md` | 高密度企业治理工作台：`creator-craft-ethos` + `master-design-karri-jobs` + `frontend-system-composition` + `master-craft-rauno-emil` + `frontend-design-mindset` | OpenAPI 编译期派生清退 `admin-api.ts` 影子类型、`RequireBearerOnly` Step-Up 提权隔离、URL 可还原远程分页与 `tabular-nums` 稳态 |
| `desktop-win/AGENTS.md` | 原生桌面双向同步守护进程与托盘：`master-go-pike-cox` + `master-systems-hashimoto-fitzpatrick` + `kanri-arch-lifecycle-review` + `kanri-test-reliability` | `CGO_ENABLED=0` 静态双二进制、跨平台同步状态机与 `winint` Win32/CFAPI 窄接口分离、凭据管理器零明文落盘与句柄停稳回收 |

## 三、`doccheck` 文档治理升级与下一波次代码—文档四方对账演进

### 1. 本轮已落地的 `doccheck` 治理升级（`backend/tools/doccheck/governance.mjs`）

- **根级自动激活与多工作区文档纳管**：移除 `.agents/templates/AGENTS.md` 模板白名单，直接纳管版本化根级 `AGENTS.md` 与 `{web,console,desktop-win,cli}/AGENTS.md`、`{backend,web,console,desktop-win}/docs/{README.md,architecture/*,specs/*,guides/*,plans/*,changelog/*}` 及前端子包就近 `README.md`；
- **多文档大型重构专题纳管**：正式支持 `project_plan/<topic>/*.md` 专题目录，对其执行全仓相对链接、标题锚点、品牌大小写（`Kanri` vs `KANRI_*`）与命令存活校验；
- **扩展叶双资产骨架校验**：移植 `project-dokidoki` 的 `domainLeafReadmeRe` 校验器——凡声明了外部 HTTP 或流式路由的领域扩展叶，其就近 `README.md` 自动核验 `接口与鉴权`、`能力详解与调用示例`、`错误示范与排障` 三大标准章节与 `openapi.yaml` 双向链接；
- **个人临时草稿豁免**：自动忽略未纳入正式规范的 `MEMO.md` 与 `tmp.md`（保护开发者本地未提交的 `deploy/tmp.md` 调试草稿）。

### 2. Wave B / Wave C 待推进的自动化契约—文档四方涟漪守卫

在 `backend/tests/arch/` 中引入对标 `project-dokidoki/backend/tests/arch/context_sync_facets_test.go` 的 **`TestContextSyncFacets`** 可插拔同步探针架构，同时补齐后端规范字典缺口：

1. **`HTTPContractAndUsageFacet`（Go HTTP AST ↔ `locales/en.json` ↔ `openapi.yaml` ↔ 叶级 `README.md` 四方对账）**：
   - 静态解析每个领域叶 `internal/http*` 的 Go AST，提取真实注册路由、`Route.Permission`、`RequireBearerOnly` 标记、`<leaf>.<code>` 业务语义错误码与请求/响应结构体 `json:"..."` 字段；
   - 自动核对上述四项事实在叶内 `openapi.yaml`、`internal/locales/en.json` 与同目录 `README.md` 中 1:1 闭合，彻底消灭“改了 Go 结构体忘了改 OpenAPI 或写了假错误码”的漂移隐患。
2. **补齐三份后端全局权威字典规范（`backend/docs/specs/`）**：
   - `specs/domain-catalog.md`：全量领域扩展叶职责、主键类型（`UUIDv7` / `int64`）、跨叶窄端口与路由总表（由 `DomainCatalogTopologyFacet` 自动对账）；
   - `specs/configuration.md`：引导期环境变量（Tier-0）与控制台动态 `runtimecfg` 命名空间完整字典（由 `StorageAndControlPlaneFacet` 自动对账）；
   - `specs/i18n-and-expression.md`：五语种（`en`/`zh-Hans`/`zh-Hant`/`ja`/`ko`）无状态协商、叶内 `LazyCatalog` 与跨端时间/字节格式化规范。
3. **分片扇出补齐 40+ 扩展叶就近 `README.md`**：
   - 在 Wave C 利用 `kanri-domain-fanout` 按 `access`、`identity`、`org`、`storage`、`library`、`preview`、`search`、`collab`、`ai`、`sync`、`realtime`、`site` 不相交写域并行补齐各叶颗粒化调用说明书，并通过 `TestContextSyncFacets` 与 `make doccheck` 双重绿灯验收。
