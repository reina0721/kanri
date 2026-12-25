# 卷 07：六大跨端关系链契约全量对齐与自动化静态门禁

[← 上一卷：白板、思维笔记与初期直觉细节](06-whiteboard-mindnotes-and-initial-user-delights.md) · [返回总契约](README.md) · [下一卷：分波次实施路线与四环实跑验收 →](08-phased-waves-and-verification-closure.md)

局部新增功能如果不同步穿透整条系统关系链，就会在复制文件、删进回收站、切韩文/日文、开防下载水印、桌面同步或后台审计时暴露出各种“半截工程”裂缝。本卷锁定**六条跨工作区核心关系链契约**，并将每一条一致性约束固化为自动化红灯测试守卫，彻底免除人工试错找茬。

## 一、六大跨端关系链全量同步矩阵

```mermaid
flowchart LR
    C1["链 1：OpenAPI 零影子契约链\nbackend -> web / console / desktop-win / cli"] --- C2["链 2：五语种 + CJK + 内嵌引擎链\n零裸英文 AST 守卫 · Univer/Excalidraw/模板"]
    C2 --- C3["链 3：云原生节点全生命周期链\n新建 · 深拷贝 · 回收站 · 检索 · ZIP · 桌面云指针"]
    C3 --- C4["链 4：三平面安全与合规治理链\nACL · 内嵌防越权 · 水印/栅格 · 审批 · WORM · 审计"]
    C4 --- C5["链 5：实时协同与事件深链\nYjs 增量流 · 持久 blockId · 离线 WAL · Side Peek 通知"]
    C5 --- C6["链 6：运行时动态配置投影链\nruntimecfg.schemas@1 -> site/config -> 四端热生效"]
```

### 关系链 1：单一机器契约派生链（零手写影子 DTO）

- **后端真源**：各扩展叶（含新建 `domains/library/forms` 与补全 21 字段/8 视图枚举后的 `domains/library/bitable`）维护实心 `openapi.yaml` 与同目录 `README.md`，由 `extcatalog` 聚合导出并通过 `make surface-check` 与 `TestContextSyncFacets` 四方 AST 对账（校验 Go 路由/配置/错误码 ↔ `extension.json` ↔ `openapi.yaml` ↔ `README.md` 零缺漏）；
- **四端派生同步**：
  - `web/`：由 `packages/contracts-sdk` 直接基于聚合 OpenAPI 生成强类型客户端，**彻底删除 `web/src/lib/api/types.ts`（26.1 KB 手写影子 DTO）**；
  - `console/`：同步运行 `pnpm run api:generate`，清退 `console/src/lib/admin-api.ts` 中重复手抄的影子接口类型，全量接入新增的 `/api/v1/admin/forms*` 跨空间表单治理端点；
  - `desktop-win/` 与 `cli/`：建立针对聚合 OpenAPI 响应结构的契约字段一致性校验测试，确保节点分类枚举（`doc / form / bitable / sheet / board / mindnote / shortcut`）与同步清单字段永不漂移。

### 关系链 2：五语种、正统 CJK 字族与内嵌工业引擎全链路本地化

覆盖 `en`、`zh-Hans`、`zh-Hant`、`ja`、`ko` 五种语言，绝不只停留在 JSON 键数相等：

1. **领域词包分片与四端键集 100% 镜像**：
   - `web/` 将 488 KB 单体 `kanri.json` 按 `design-system`、`app-shell` 与各 `packages/domains/<domain>/locales/` 拆分为就近自治词包；同步补齐 `backend/`（含 `forms` 错误码与五语种通知邮件模板）、`console/`（表单治理与新套件分类词条）与 `desktop-win/frontend/`（云指针与亚克力托盘状态词条）全部五语种翻译及 `{param}` 占位符校验；
2. **第三方重型内嵌引擎语言与主题全打通**：
   - Univer 电子表格动态映射五语种词包（`zh-CN / zh-TW / en-US / ja-JP / ko-KR`）；Excalidraw 白板动态注入五语种 `langCode`；Tiptap 空白行占位提示（`输入 '/' 唤起命令⋯`）、日期拾取器星期首日、内置 18 套精品业务模板标题/简介/正文骨架均按五语种原生提供；
3. **五语种 `:lang()` 地区正统 CJK 字族路由**：
   - `web/` 与 `desktop-win/frontend/` 统一挂载 `:lang(zh-Hans | zh-Hant | ja | ko | en)` 正统字族栈，消除日文、繁中、韩文退化为简中异体字形的排版瑕疵；
4. **新增 JSX/TSX 裸英文字符串静态 AST 门禁（`tests/arch/no-raw-ui-literals.test.ts`）**：
   - 解析全量 `.tsx` AST，自动拦截组件可见文本子节点、`placeholder`、`title`、`aria-label` 与 `toast.*()` 中的未国际化硬编码自然语言字符串，从根源封死 `'Calendar'`、`'Today'`、`'Withdraw'`、`'Normal'` 类漏网之鱼。

### 关系链 3：六大云原生节点全生命周期、存储拓扑与桌面同步闭环

在 `domains/library/spaces` 抽出标准被动扩展槽 **`spaces.node-lifecycle-hooks@1`**，让 `collab/engine`（云文档/电子表格/白板/思维笔记）、`library/forms`（专业表单）与 `library/bitable`（多维表格）统一挂载，一次性打通 9 个生命周期动作：

| 节点动作 | 全套件统一咬合契约（零空壳、零孤儿残留） |
|---|---|
| **1. 子页挂载（`canHostChildNodes`）** | 扩展 `workspace_feishu.go`，使云文档（`.kdoc`/`.md`）、专业表单（`.kform`）、多维表格（`.kbase`）、电子表格（`.ksheet`）、无限白板（`.kboard`）与思维笔记（`.kmind`）均支持在页面树下直接挂载无限层级子页面。 |
| **2. 节点复制 / 存为模板（`CopyNode`）** | 调用各挂载叶的 `CloneNodeData(srcNode, dstNode)`：**复制多维表格时完整深拷贝其下属数据表、字段、视图、记录与公式（可选含或不含记录）；复制专业表单时完整深拷贝题目树、分节与逻辑跳题规则（自动生成全新空白答卷池与新分享令牌，绝不串用原表单答卷！）**；复制云文档/白板/导图时自动重映射内部 `blockId` 并克隆初始协同状态。 |
| **3. 跨空间移动 / 个人转团队发布** | 原子迁移子域表记录中的 `spaceId` 归属索引，刷新新旧空间 `SpaceACLEpoch` 与桌面端同步修订号。 |
| **4. 软删进回收站与定向还原** | 节点在回收站期间，自动冻结其关联的公开表单收集链接（访问提示“该表单已停用”）与内嵌引用；从回收站还原时原位恢复全部关联表、题目、答卷与历史评论。 |
| **5. 物理硬删除与员工销户（`Purge`）** | 经生命周期槽级联清理对应 `forms_*`、`bitable_*`、`collab_*`、`doc_suggestions`、`collab_tasks` 记录，并释放其独占的 CAS 附件引用供 `blobs.gc-sweep` 安全回收。 |
| **6. 全文检索与权限隔离 AI 索引** | 各领域叶实现 `ExtractIndexableText(node)`：不仅索引云文档正文，同步抽取**表单标题与全部题干选项、多维表格表名/字段名/文本单元格、电子表格单元格文本、白板便签文字与思维笔记全部分支文本**纳入 `search.engine` 与 `ai.assistant`（严格经实时 ACL 过滤）。 |
| **7. 空间流式 ZIP 打包归档与备份** | 用户对含云原生套件的目录执行「打包下载 ZIP」时，不再导出 0 字节空壳或晦涩内部协议包，而是由生命周期导出器流式序列化为人类与通用软件直接可读的标准文件（云文档 → `.md`、多维表格/电子表格 → 多页签 `.xlsx`、专业表单 → 题目说明 `.md` + 答卷 `.xlsx`、白板/思维笔记 → `.svg` 矢量图 + 原始无损 `.json`）；`system/maintenance` 跨库协调备份则完整覆盖全部 `ds:` 集合。 |
| **8. `desktop-win` 本地同步盘安全云指针** | 同步扩展后端 `sync_engine.go` 与 `desktop-win/internal/engine` 云原生后缀识别集（覆盖 `.kdoc / .kform / .kbase / .ksheet / .kboard / .kmind` 及 `shortcut`）：在本地 Windows 同步目录统一物化为只读 `.kanri.url` 安全云指针，双击直接唤起默认浏览器直达 `web/` 对应工作页签，彻底防止本地文本编辑器误写损坏结构化协同资产，并在 `dokidoki` 亚克力同步托盘中清晰展示套件专属图标。 |
| **9. 历史版本快照与单键回滚** | 统一接入版本账本：云文档、电子表格、白板、思维笔记与表单题目结构每次归档均留存不可变快照，回滚历史版本时同步安全复位活跃 Yjs 协同房间状态并通知在线客户端平滑刷新。 |

### 关系链 4：三平面安全（`Teams × RBAC × ACL`）× DLP 水印 × 审批 × 留存 × 控制台治理链

1. **云文档内嵌套件块跨节点独立鉴权（防借壳越权）**：
   - 当文档 A 内嵌了多维表 B 或表单 C 时，前端与后端接口均**按当前阅读者自身对目标节点 B / C 的实时 ACL 求值**——若阅读者有权看文档 A 但无权看多维表 B，该内嵌块原位渲染温和的亚克力无权限占位卡并提供一键「申请访问权限（`RequestAccessInlinePopover`）」，绝不借宿主文档泄露无权表数据；
2. **动态水印、防下载（`preview_only`）与高密光栅化全套件穿透**：
   - 当空间或节点密级标签开启强制水印或禁止下载（无 `download` 能力）时，`<WatermarkShield>` 与防复制导出守卫统一覆盖云文档、多维表格、Univer 电子表格、Excalidraw 白板与思维笔记（自动隐藏并后端拦截 `.xlsx/.csv/.md/.docx/.png/.svg` 导出与本地 IndexedDB 离线落盘）；
3. **在线协同中途权限实时吊销**：
   - 管理员在后台或空间权限抽屉将某在线协作者从 `edit` 降级为 `viewer` 或移出团队/封禁账号时，`collab/engine` 与 `realtime/gateway` 订阅 `acl:invalidate` / `accounts:session-revoked` 在毫秒级收紧该 WebSocket 连接的写指令准入（前端实时无缝切入 `阅读 Viewing` 只读态并给出温和提示）；
4. **法定保留（Legal Hold）与 WORM 合规锁全拦截**：
   - 处于 WORM 或 Legal Hold 保护下的空间节点，同步禁止对多维表记录、专业表单结构与答卷、协同房间及关联附件执行破坏性修改或清除；
5. **`console/` 后台治理与审计哈希链同步**：
   - 在不改动 `console/` 现有界面样式体系的前提下，新增**「公开与内部表单治理」**视图（集成于外链与合规治理域）：支持跨空间检索所有收集中表单、查看访客附件容量、排查异常高频提交并支持管理员一键暂停/吊销违规表单外链；所有表单发布、关停、批量答卷导出、多维表自动化外发与修订建议批量采纳均写入 HashVersion v2 防篡改审计哈希链。

### 关系链 5 & 6：实时事件深链与 `runtimeconfig` 热配投影链

- **全场景深链与 `Side Peek` 精准定位**：通知中心、邮件推送与企业 IM 机器人卡片中的深链统一携带结构化锚点（`?block=<blockId>`、`?commentId=<id>`、`?suggestionId=<id>`、`?recordId=<id>`、`?submissionId=<id>`），点开自动滚至目标块/高亮对应修订或滑出对应记录详情；
- **声明式运行期热配置投影**：`domains/library/forms` 与新增套件配额（单表单最大题目数、访客附件总开关/单文件上限/每 IP 每分钟提交速率阈值、单空间白板/思维笔记单文件上限）接入 `runtimeconfig` 与 `GET /api/v1/site/config`，管理台热改后 `web/` 即时感知生效。

## 二、七项自动化静态架构守卫矩阵（`web/tests/arch/*` & `backend/tests/arch/*`）

每次提交与 CI 必跑，任何回潮直接红灯阻断：

1. `web/tests/arch/boundaries.test.ts`：强制 `host-ports <- contracts-sdk <- i18n <- design-system <- app-shell <- domains/*` 单向无环导入，禁止业务域相互私有导入；
2. `web/tests/arch/dokidoki-ui-purity.test.ts`：**拦截任何残留的旧 `shadcn/Radix` 导入、裸原生未封装弹窗/表单标签以及交互控件非法父子嵌套（`<button>/<a>/role="button"` 套娃）**；
3. `web/tests/arch/openapi-contract-derivation.test.ts`：拦截 `web/` 与 `console/` 手写重复后端 DTO 接口；
4. `web/tests/arch/host-ports-isolation.test.ts`：拦截业务域直接裸调 `localStorage`、`sessionStorage`、`navigator.clipboard.writeText`；
5. `web/tests/arch/optical-compositor-safety.test.ts`：校验亚克力 `backdrop-filter` 层静态圆角防掉帧及 `prefers-reduced-motion` 双轨规则未误杀加载旋转器与呼吸进度条；
6. `web/tests/arch/i18n-and-no-raw-literals.test.ts`：五语种词包键集、`{param}` 占位符、`:lang()` CJK 字族声明及 **`.tsx` 组件树零未翻译裸英文硬编码 AST 扫描**；
7. `backend/tests/arch/context_sync_facets_test.go`：校验全部后端扩展叶 Go 源码、清单、`openapi.yaml`、`README.md` 与五语种错误目录四方 100% 同步，以及 `spaces.node-lifecycle-hooks@1` 对六大云原生类型的全覆盖测试。
