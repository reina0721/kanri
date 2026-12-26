# 卷 07：七大跨端关系链契约全量对齐与八项自动化静态门禁

[← 上一卷：白板、思维笔记、演示模式、AI 与初期细节](06-whiteboard-mindnotes-presentation-ai-and-delights.md) · [返回总契约](README.md) · [下一卷：分波次实施路线与双引擎活体终验 →](08-phased-waves-and-verification-closure.md)

任何单点功能的演进若不穿透整条跨工作区因果链，就会在复制节点、切韩文/日文、离线恢复、开防泄密水印、后台治理或生产容器部署时留下断层。本卷锁死横跨 `backend/`、`frontend/`（`apps/web` + `apps/desktop-win`）、`console/`、`desktop-win/`（Go 原生宿主）、`cli/`、`dev-scaffold/` 与 `deploy/` 的**七大关系链契约**，并以 **8 项自动化红灯静态守卫**彻底封死回潮路径。

## 七大跨端关系链全量闭环矩阵

```mermaid
flowchart TB
    C1["链 1：OpenAPI 3.1 与 site-config 零影子派生链\nbackend -> frontend/packages/contracts-sdk -> console -> desktop-win -> cli"]
    C2["链 2：五语种 + :lang() CJK + 内嵌引擎 + SSR Meta 链\n全代码树 .tsx AST 零裸英文门禁 · Univer/Excalidraw/18套模板/错误码"]
    C3["链 3：spaces.node-lifecycle-hooks@1 九大节点生命周期链\n子页嵌套 · 含记录正文与独立空答卷深拷贝 · 回收站冻结 · 检索/AI · 可读 ZIP · .kanri.url"]
    C4["链 4：desktop-win Local-First 离线 UUIDv7 建树对账链\n离线新建与双链直通 · 拓扑重放 · 父目录被删/撤权自动转入离线冲突恢复箱"]
    C5["链 5：三平面安全 × 内嵌独立鉴权 × 水印/DLP × 双轨签出审批 × console 治理链\n防借壳越权 · 在线毫秒级吊销切只读 · 制度空间签出草稿 · 后台表单治理与 Audit v2"]
    C6["链 6：实时 Yjs 增量流、演示 Follow Me 与全锚点深链\n持久 blockId · recordId 富文档 · 命令/元素级增量协同 · Side Peek 精准定位"]
    C7["链 7：runtimeconfig 热配投影与 Node 22 Nitro SSR + Wails 双窗交付链\nsite/config 热生效 · deploygen Node 22 容器 · Go embed 双窗静态包 · CI 全链路"]

    C1 --> C2 --> C3 --> C4 --> C5 --> C6 --> C7
```

### 关系链 1：单一机器契约派生链（彻底清零手写影子 DTO）

- **后端聚合契约真源**：所有扩展叶（含执行概念减法后的 `domains/library/forms`、扩展记录富文档与 21 字段/8 视图枚举的 `domains/library/bitable`、新增离线对账与双轨治理字段的 `domains/library/spaces`）保持实心 `openapi.yaml` 与同目录 `README.md` 同步，通过 `make surface-check` 与 `TestContextSyncFacets` 四方对账；
- **全客户端自动派生**：
  - `frontend/packages/contracts-sdk`：通过 `pnpm run sync:openapi` 与 `pnpm run sync:site-config` 直接从聚合 OpenAPI 与 `runtimeconfig/openapi.yaml` 生成强类型契约，同时服务 `apps/web` 与 `apps/desktop-win`；
  - `console/`：运行 `pnpm run api:generate` 更新 `src/lib/api-generated.d.ts`，**彻底清理 `console/src/lib/admin-api.ts` 中重复手写的影子接口类型**；
  - `desktop-win/`（Go 同步与离线对账层）与 `cli/`（`kanri-cli`）：建立与聚合 OpenAPI Schema 字段及枚举（`doc / form / bitable / sheet / board / mindnote / shortcut`）对齐的契约回归测试。

### 关系链 2：五语种、地区正统 CJK 字族、内嵌引擎与 SSR 首屏全链路本地化

完整覆盖 `zh-Hans`、`zh-Hant`、`en`、`ja`、`ko` 五种语言：

1. **自治领域词包与四端占位符 100% 对齐**：
   - `frontend/packages/{i18n,design-system,app-shell}` 与 14 个 `frontend/packages/domains/*/locales/{zh-Hans,zh-Hant,en,ja,ko}.json` 按域就近维护词包；同步对齐 `backend/`（含五语种错误目录与邮件通知模板）、`console/`（新增表单与云套件治理词条）与 `desktop-win/`（Win32 托盘右键菜单与系统通知本地化）；
2. **第三方重型引擎与内容资产全打通**：
   - Univer 电子表格动态加载五语种包（`zh-CN / zh-TW / en-US / ja-JP / ko-KR`）；Excalidraw 白板动态传入五语种 `langCode`；云文档 `/` 空白行提示、日期控件星期首日、18 套内置模板标题/说明/初始骨架及 AI 未配置引导空状态全部提供原生五语种资产；
3. **首帧 `:lang()` 正统 CJK 字族与 Node SSR 语言协商**：
   - `apps/web` Nitro SSR 根据 Cookie / `Accept-Language` 在首帧 HTML `<html lang="...">` 输出精确语言标记，配合 `:lang(zh-Hans | zh-Hant | ja | ko | en)` 字族栈根治日文、繁中、韩文退化为简中异体字形的问题；
4. **全代码树 TypeScript AST 零裸英文硬编码门禁**：
   - 扫描 `frontend/packages/**` 与 `frontend/apps/**` 全部非测试 `.tsx` 语法树，自动红灯拦截 JSX 文本节点、`placeholder / title / aria-label / alt` 属性及 `toast` 调用中的未国际化自然语言字面量。

### 关系链 3：六大云原生套件九大节点生命周期全闭环（`spaces.node-lifecycle-hooks@1`）

| 生命周期动作 | 全套件统一闭环保证 |
|---|---|
| **1. 无限子页嵌套（`canHostChildNodes`）** | 云文档（`.kdoc`）、专业表单（`.kform`）、多维表格（`.kbase`）、电子表格（`.ksheet`）、无限白板（`.kboard`）与思维笔记（`.kmind`）全部支持在知识空间页面树中直接挂载无限层级子页面。 |
| **2. 节点复制与存为模板（`CopyNode`）** | 深度克隆子域数据：**复制多维表格时完整深拷贝数据表、21 类字段、8 类视图、记录以及每条记录挂载的富文档正文（重映射 `blockId`）；复制专业表单时完整深拷贝多页题目树与跳题规则，同时强制生成全新空白答卷池与独立分享令牌**；复制云文档/白板/思维笔记时克隆初始协同快照并重映射内部 ID。 |
| **3. 跨空间移动与个人转团队发布** | 原子更新子域表记录与协同房间的 `spaceId` 归属索引，递增新旧空间 `SpaceACLEpoch` 与桌面端同步修订游标。 |
| **4. 软删进回收站与 `Undo Toast` 还原** | 节点处于回收站期间，自动冻结其关联的公开表单外链（访问返回体面的“表单已暂停”SSR 页）、跨文档同步块及内嵌引用；点击底角 `Undo Toast` 或回收站还原时 `1:1` 恢复全部关联状态。 |
| **5. 彻底清除与销户（`Purge`）** | 级联清除 `forms_*`、`bitable_*`（含记录富文档房间）、`collab_*`、`doc_suggestions`、`collab_tasks` 记录，并精准递减 `blobs.uses@1` 引用计数供孤儿 GC 回收。 |
| **6. 全文检索与权限感知 AI RAG 索引** | 抽取云文档正文（精确到 `blockId`）、表单标题与全部题干选项、多维表表名/字段值/**每条记录下方的富文档正文**（精确到 `recordId`）、电子表格单元格文本、白板文本与思维笔记全分支文字写入索引。 |
| **7. 目录流式 ZIP 归档下载与系统备份** | 空间目录打包下载 ZIP 时，将无原始 Blob 的云原生节点流式导出为通用可读文件（云文档 → `.md`、多维表 → 多页签 `.xlsx` + 记录正文附录、电子表格 → `.xlsx`、专业表单 → 问卷结构 `.md` + 答卷 `.xlsx`、白板/思维笔记 → `.svg` + 无损 `.json`）；跨库备份完整覆盖全部 `ds:` 集合。 |
| **8. `desktop-win` `.kanri.url` 桌面页签 `0ms` 秒开** | 同步盘将六大云原生节点与快捷方式统一物化为只读 `.kanri.url` 安全指针；双击或通过 `kanri://` 协议直接唤醒 `kanri-desktop.exe` 无边框主工作台窗口并在新页签秒开对应套件。 |
| **9. 历史版本快照与 Yjs 在线房间安全回滚** | 全套件统一接入不可变历史版本账本；执行版本回滚时，服务端原子回写快照、安全重置活跃 Yjs 内存房间并向全体在线客户端推送平滑重水合事件。 |

### 关系链 4：`desktop-win` Local-First 离线 UUIDv7 建树对账与零丢稿恢复链

- 客户端离线新建节点使用标准 UUIDv7 作为 `clientNodeId`，跨离线新文档互打的双链与块引用直接绑定该持久 ID；
- 联网后 `POST /api/v1/spaces/{spaceId}/offline-mutations/reconcile` 按父→子拓扑序幂等接纳 `clientNodeId` 为正式 `nodeId`；
- 针对“离线期间父节点已被删除”或“离线期间用户在目标团队空间被降级撤权”两类分布式冲突，服务端拒绝原位写入但返回明确对账码，桌面端自动将完整节点树与累积 Yjs 内容无损转存入该用户个人空间的**「离线冲突恢复箱（Offline Recovery Vault）」**并弹出亚克力引导通知，达成数学级零丢稿保证。

### 关系链 5：三平面安全 × 内嵌防越权 × 水印/DLP × 双轨签出审批 × `console/` 治理链

1. **内嵌套件跨节点独立实时鉴权**：文档 A 内嵌多维表 B 或表单 C 时，前后端均按当前访问者对 B / C 的自身 ACL 独立求值，严防借宿主文档越权窥探无权数据；
2. **动态水印、防下载与高密离线熔断全穿透**：无 `download` 能力或命中强制水印密级时，`<WatermarkShield>` 统一覆盖全部六大套件与一键演示舞台，后端同步拦截一切 `.xlsx/.csv/.md/.docx/.png/.svg` 导出接口，前端自动熔断 IndexedDB 与 `desktop-win` 本地离线缓存；
3. **在线协同与演示中途权限毫秒级收紧**：管理员后台改权限、移出部门或封禁会话时，`collab/engine` 订阅 `acl:invalidate` / `accounts:session-revoked` 即刻阻断对应 WebSocket 写帧，客户端平滑退回只读浏览态；
4. **受控制度空间签出审批与 WORM 法务锁闭环**：`controlled_checkout_publish` 空间严格隔离草稿协同房间与已发布正式版；处于 WORM / Legal Hold 保护下的空间节点全面拦截对子域表记录、表单答卷与协同房间的破坏性篡改或清除；
5. **`console/` 跨空间表单与套件治理对齐**：在保持 `console/` 高密度治理台原生视觉体系的前提下，新增公开/内部收集表单治理页（跨空间筛选、提交异常监控、访客附件配额统计、一键暂停/吊销违规外链）及新套件空间分布统计，关键治理动作全量落入 HashVersion v2 审计哈希链。

### 关系链 6 & 7：实时事件全锚点深链与 Node SSR / Wails / CLI 交付链

- **全锚点深链直达**：站内收件箱、邮件与 Webhook 通知深链统一携带 `?block=<blockId>`、`?recordId=<id>`、`?commentId=<id>`、`?suggestionId=<id>` 或 `?submissionId=<id>`，点开自动滚达高亮目标块或滑出对应 `AcrylicSidePeek`；
- **`runtimeconfig` 热配与全端交付同步**：表单配额、访客附件开关/单文件上限、离线缓存策略接入 `GET /api/v1/site/config` 热生效；`cli/`（`kanri-cli`）同步支持六大云原生节点列表识别、可读导出与健康巡检；`deploygen`、`dev-scaffold` 与 GitHub Actions 全链路切换至根级 `frontend/`（Node 22 Nitro SSR + Wails 双窗嵌入包）。

## 八项自动化静态架构红灯守卫矩阵

| 守卫套件路径 | 自动化阻断的违规行为（均含负向红灯对照断言） |
|---|---|
| `frontend/internal/lint-config/depcruise.json` + `tests/arch/boundaries.test.ts` | 阻断违反 `host-ports <- contracts-sdk <- i18n <- design-system <- app-shell <- domains/* <- apps/*` 单向依赖、业务域横向互导或 `host-ports / contracts-sdk` 混入 React/DOM 依赖。 |
| `frontend/tests/arch/design-system-encapsulation.test.ts` | 阻断业务域绕过 `@kanri/design-system` 直接导入 `@base-ui/react`、`@radix-ui/*`、`sonner`、任何 `CompoundPrimitives` 兼容壳，或书写 `<button>/<a>/role="button"` 非法交互套娃。 |
| `frontend/tests/arch/zero-top-toolbar-and-pure-blocks.test.ts` | 阻断 `domains/cloud-docs` 引入顶部格式工具栏组件或向 ProseMirror 画布插入 `:::columns`、`:::poll` 等裸指令文本字符串。 |
| `frontend/tests/arch/openapi-contract-derivation.test.ts` | 阻断 `frontend/` 与 `console/` 手写重复后端 HTTP DTO 接口定义。 |
| `frontend/tests/arch/host-ports-isolation.test.ts` | 阻断 `packages/app-shell` 与 `packages/domains/*` 直接裸调 `localStorage`、`sessionStorage`、`document.cookie`、`navigator.clipboard.writeText` 或 Wails 全局变量。 |
| `frontend/tests/arch/optical-compositor-safety.test.ts` | 完整继承 `project-dokidoki` 光学合成器守卫：校验 `#ffffff` 零色雾画布、`#f06e8e` 樱花粉默认种子色、亚克力层静态圆角防模糊掉帧、按钮触底收影、`AlertModal` 双层托盘阶梯令牌及 `prefers-reduced-motion` 双轨保活加载旋转器与呼吸进度条。 |
| `frontend/tests/arch/i18n-and-no-raw-literals.test.ts` | 校验全域五语种词包键集与 `{param}` 占位符 100% 对齐、`:lang()` CJK 字族声明完整，并**通过 TypeScript AST 全量扫描 `packages/**` 与 `apps/**` 拦截任何未国际化的裸英文/硬编码 UI 字符串**。 |
| `backend/tests/arch/context_sync_facets_test.go` | 校验全部后端扩展叶（含净版 `forms`、扩展 `bitable` 与离线对账 `spaces`）Go 路由/配置/错误码、`extension.json`、`openapi.yaml`、`README.md` 与五语种错误目录四方零漂移，以及 `spaces.node-lifecycle-hooks@1` 九大生命周期动作全覆盖。 |
