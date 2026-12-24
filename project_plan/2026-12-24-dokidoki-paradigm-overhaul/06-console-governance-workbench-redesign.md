# 卷 06：`console/` 高密度治理控制台去模板化与分层重塑

[← 上一卷：可视化双模编辑与 1C1G Office](05-knowledge-editing-and-1c1g-office-evolution.md) · [返回总纲](README.md) · [下一卷：桌面同步端、CLI 与交付流水线 →](07-desktop-sync-cli-and-delivery-pipeline.md)

Kanri 管理控制台（`console/`，站点标题如 `Gates - 资料库` 管理中心）承载着多存储拓扑在线热切（`/storage`）、三平面权限治理（`Teams × RBAC × ACL Explain`）、身份联邦与五步离职交接、DLP/防病毒隔离区及防篡改审计验真等高复杂度企业治理职能。

然而代码树实证表明，`console/` 目前是全仓模板遗留物与巨型文件最集中的区域：源自 `satnaing/shadcn-admin` 的样板痕迹（`LICENSE.upstream`、`netlify.toml`、`cz.yaml`、`components.json`）、高达 **175,523 B** 的手写 `src/lib/admin-api.ts`、合计 **1.24 MB** 的五语种巨型单文件词包、混在 `src/features/*/__screenshots__/` 里的 PNG 二进制截图，以及 `users/index.tsx`（102.9 KB）、`compliance/index.tsx`（96.8 KB）、`mobility-panel.tsx`（84.0 KB）等百 KB 单体页面，亟需一次彻底的去模板化与架构分层重塑。

## 一、技术栈路线权衡与分层拓扑定案

参照 `project-dokidoki/console/` 的成熟治理架构经验，首先明确视图技术栈与工程分层取舍：

### 1. 保持 React 19 + TanStack Router/Table/Query 单核 vs 跨框架重写的理性取舍

- **实证权衡**：`project-dokidoki/console/` 选用 Nuxt 4 + Vue 3，而 Kanri 的 `web/`、`console/` 与 `desktop-win/frontend/` 三端目前已全部运行在 **React 19 + TypeScript Strict + Vite 8 + TanStack Query** 之上，且 `console/` 已积累了大量运行在真实 Headless Chromium（`@vitest/browser-playwright`）上的高价值业务断言测试（如 ACL SCP 决策树、存储在线迁移回滚门控）。
- **主创决断**：**不为了形式模仿而将 `console/` 跨框架推倒重写成 Vue**，而是在保持 React 19 + TanStack Router/Query/Table 核心技术栈零无谓迁移损耗的前提下，**完整引入 `project-dokidoki/console/` 的单包显式单向分层架构、零影子 OpenAPI 派生契约、高密度零色度明度阶梯设计系统与 11 类静态架构守卫**。

### 2. 目标单包五层显式单向拓扑（`console/`）

清退扁平杂乱的 `src/{components,config,context,features,hooks,lib,stores,styles}`，重构为受 `dependency-cruiser`、Oxlint 与 `console/tests/arch/*` 严格守护的五层单向结构：

```text
console/
├── ui/                 # 纯设计系统与高密度工作台原语（零网络、零业务域耦合，唯一封装无头 UI 与图标库）
├── sdk/                # 纯 TS OpenAPI 编译期派生客户端、统一 fetch 传输、错误语义映射与 Step-Up 令牌状态机（清退 axios 与 175KB admin-api.ts）
├── platform/           # auth（会话与 Step-Up 提权宿主）、data（Query 缓存策略与 URL 分页同步器）、i18n（按域懒加载词条）、shell（侧栏导航、命令搜索与扩展槽）
├── domains/            # 彼此零直接导入的 8 大治理业务域（各自内聚 api-queries / components / dialogs / locales/{en,zh-Hans,zh-Hant,ja,ko}.json）
│   ├── overview/       # 组织活跃态势、安全覆盖率、集群节点心跳与容量趋势看板
│   ├── identity/       # 员工生命周期、回收站、CSV 导入、五步离职交接、OIDC/SAML/LDAP/SCIM 联邦与全局会话
│   ├── org-access/     # 部门汇报树（Teams）、统一 RBAC 角色模板、空间托管与 ACL 中心 + Explain 决策图
│   ├── storage/        # 异构多存储拓扑画布、连通探针、五层容量账本、blobGroups/datastoreGroups 与在线数据流转工作台
│   ├── compliance/     # 密级标签、下载/同步 CIDR DLP、ClamAV/ICAP 隔离区、法定保留 WORM 与签名合规报表
│   ├── collaboration/  # 跨空间外链审计、目录审批监管队列、活跃签出锁强解、用户反馈分诊与出站 Webhook
│   ├── intelligence/   # 全文检索引擎探针/重索引、1C1G Office 预览与外置 OnlyOffice 探针策略、可选 OCR 与权限隔离 RAG 管理
│   └── operations/     # SHA-256 审计哈希链在线验真、SIEM 流转发、后台任务/死信治理、3-2-1 加密备份与 Ed25519 自更新
├── app/                # 极薄的 TanStack Router 路由挂载壳与首帧引导入口
└── tests/              # tests/arch/*（架构守卫）+ tests/browser/*（迁出源码树的视觉与交互回归套件）
```

## 二、彻底消灭 `175.5 KB admin-api.ts` 手写影子 DTO 与 `axios` 双栈

1. **清退 `axios`，统一标准 `fetch` + `AbortSignal` 传输**：
   - 当前 `web/` 使用原生 `fetch`，而 `console/` 因沿用上游模板额外打入了 `axios`；统一在 `console/sdk/transport.ts` 封装基于标准 `fetch` 的强类型请求管线（自动携带 `Accept-Language`、CSRF / Origin 保护头、查询 `AbortSignal` 透传与标准信封 `{ data, meta, error }` 解包）。
2. **编译期直接派生 OpenAPI Schema（零手抄接口）**：
   - 通过 `openapi-typescript` 从 `backend/.cache/final-openapi.yaml` 生成 `console/sdk/generated/openapi.d.ts`；
   - 提供极薄的泛型路径/方法类型推导器（对 `GET / POST / PUT / PATCH / DELETE` 自动推导路径参数、Query 参数、RequestBody 与 `200/201` 响应载荷类型）；
   - 将原 `admin-api.ts`（175.5 KB）中上百个手抄 `export interface ...` 彻底删除，各 `domains/<name>/queries.ts` 直接基于 `components['schemas'][...]` 派生视图类型，由 `tests/arch/openapi-contract-derivation.test.ts` 拦截任何手写重复后端 DTO。

## 三、高密度效率工作台视觉与交互打磨（`master-design-karri-jobs`）

对标 Linear / Stripe Dashboard 与 `project-dokidoki/console/` 的工作台人体工学：

1. **首帧零闪白引导与零色度五层实心表面明度阶梯**：
   - 在 `console/index.html` `<head>` 最前端注入同步主题引导脚本与关键防穿帮 CSS，消除深色工作台刷新闪白；
   - 以克制干净的零色度中性表面明度差（L0 底板 → L1 工作台主表区 → L2 悬浮抽屉/筛选条 → L3 内凹输入槽）取代满屏杂乱的 `1px` 卡片框线，将高饱和语义色严格保留给健康探针告警、DLP 阻断、迁移围栏状态与高危确认标记。
2. **十万级数据表几何稳态与非遮挡操作反馈**：
   - 所有 UID、空间容量、对象去重率、迁移吞吐速率、审计链序号与时间戳列强制启用 `font-variant-numeric: tabular-nums` 右对齐/等宽锚定；
   - 已有表格数据下的搜索、部门子树切换、排序与翻页采用 `placeholderData: keepPreviousData` 保活在屏行数据，仅在表头底缘滑行纤细在途进度条，杜绝翻页时整表坍塌闪白；
   - 行内或工具栏异步动作按钮锁定宽度、保持文案 100% 清晰可见并展示紧凑内联运行态，与静态禁用态严格区分。
3. **高敏 Step-Up 提权体验闭环**：
   - 管理员触发 `RequireBearerOnly` 动作（如 `/storage` 切流、密钥轮换、硬删除）而当前无有效提权令牌或令牌已过期时，自动拦截并原位弹出 Step-Up 二次验证框（支持 WebAuthn Passkey / TOTP / 密码验证），验证通过当帧自动重放原挂起操作，无需管理员重新填写复杂迁移表单，且提权 `401` 绝不误清基础会话。
4. **清退全部上游模板垃圾与源码目录截图污染**：
   - 物理删除 `console/netlify.toml`、`console/cz.yaml`、`console/components.json`、`console/LICENSE.upstream`（完成自身组件层重塑后），并将 `src/features/*/__screenshots__/*.png` 统一归口至 `tests/browser/__screenshots__/`。
