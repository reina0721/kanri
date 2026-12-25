# 卷 04：独立专业表单与测评引擎（`domains/library/forms`）及三栏可视化工作台

[← 上一卷：云文档 Block AST 与亚克力工具栏](03-cloud-docs-block-ast-and-acrylic-toolbars.md) · [返回总契约](README.md) · [下一卷：飞书级三层表格体系 →](05-three-tier-tables-base-sheet-and-inline.md)

打破当前表单仅作为多维表格内部简陋子页签的局限，新建完全符合微内核单叶自治规范的后端扩展叶 **`backend/extensions/domains/library/forms`** 与前端 `dokidoki` 亚克力**三栏可视化表单工作台（`web/packages/domains/forms-studio`）**，完整覆盖信息收集、复杂多页逻辑跳转问卷、考试计分/权重测评、访客安全附件收集、实时可视化统计大盘及向多维表格的数据流转。

## 一、后端自治扩展叶 `domains/library/forms` 架构契约

### 1. 模块边界、持久化集合与跨叶窄接口

- **单叶自治与零跨叶直接导入**：
  - 目录：`backend/extensions/domains/library/forms/`（薄入口 `extension.go` 零 I/O、`extension.json`、`openapi.yaml`、`README.md`、`api/types.go`、`internal/{store,logic,scoring,httpapi,locales,maintenance}`）；
  - 通过消费方就地声明的窄接口静态绑定：`spaces.node-lookup@1`（节点归属与存在性）、`spaces.node-lifecycle-hooks@1`（节点深拷贝、软删恢复、彻底清除与全文检索文本贡献）、`acl.evaluator@1`（空间编辑与审阅鉴权）、`dlp.evaluator@1`（敏感词/防病毒与外发限制）、`blobs.uses@1`（保护题干插图与答卷上传的 CAS 附件不被孤儿 GC 清理）、`bitable.form-sync-sink@1`（可选将回收答卷实时投递或一键建表同步至多维表格）。
- **引擎无关持久化集合（`ds:"..."` 标签，兼容 SQLite / PostgreSQL / MongoDB）**：
  1. `forms_definitions`：`formId`、`spaceId`、`nodeId`、`mode`（`"survey" | "intake" | "quiz_exam" | "weighted_assessment"`）、`schemaVersion`、`headerConfig`（封面 CAS 哈希/预设、品牌徽标、富文本导语、主题色种子）、`pages`（多页/分节数组）、`scoringConfig`（总分、及格线、即时公布分数/解析开关、多维度测评结果区间评语）、`linkedBitable`（可选绑定的目标多维表 `nodeId/tableId` 与字段映射）、`updatedAt`；
  2. `forms_questions`：`questionId`、`formId`、`pageId`、`orderIndex`、`type`（18 类题型枚举）、`title`、`description`、`placeholder`、`required`、`validation`（字数/数值上下界、正则/邮箱/手机/身份证格式、选项最少最多勾选数、文件类型与体积上限）、`options`（含图片选项、“其他”自由填空槽、考试标准答案标记与分值/测评维度权重）、`defaultPrefillKey`；
  3. `forms_logic_rules`：`ruleId`、`formId`、`conditions`（`AND / OR` 复合条件组：等于/不等于/包含/为空/大于小于）、`actions`（显示/隐藏指定题目或整节、答完跳转至第 N 页、或直接跳至指定结束致谢页）；
  4. `forms_share_policies`：`formId`、`shareToken`（信封加密存储可复现明文链接）、`status`（`"draft" | "collecting" | "paused" | "closed"`）、`accessScope`（`"org_authenticated" | "org_scoped_teams_roles" | "public_anonymous"`）、`accessPasswordHash`、`maxSubmissionsTotal`、`maxSubmissionsPerUser`（登录态按 `accountId` 强校验，公开匿名态结合签名访客票据与速率限制）、`opensAt`、`closesAt`、`allowSubmitterViewOwn`、`allowSubmitterEditOwn`、`recordSubmitterIdentity`、`thankYouConfig`；
  5. `forms_submissions`：`submissionId`、`formId`、`spaceId`、`nodeId`、`submitterAccountId`（匿名策略或显式开启匿名收集时严格落空防反查）、`answers`（`questionId -> 类型化值`）、`quizResult`（得分、客观题逐题判分明细、测评命中维度与评语）、`durationSeconds`、`version`、`submittedAt`、`updatedAt`；
  6. `forms_guest_upload_grants`：针对含附件题目的表单，由 `POST /api/v1/forms/public/{shareToken}/upload-grant` 签发绑定单道附件题 MIME 白名单、单文件字节上限与短时有效期的受控上传会话令牌——**访客仅能上传单个合规附件并拿回受签名保护的附件引用凭证，绝不暴露空间读取或通用存储枚举接口**，且上传字节自动经过 `blobs.ingestion-gates@1`（ClamAV/ICAP 病毒扫描与 DLP 隔离拦截）。

### 2. 核心 HTTP 路由表面（纳入 `openapi.yaml` 与 `surface-lock.json`）

| 路由前缀与方法 | 鉴权边界 | 职责说明 |
|---|---|---|
| `GET / PUT /api/v1/spaces/{spaceId}/nodes/{nodeId}/form` | 空间节点 `preview` / `edit` | 读取或原子保存表单完整题目树、分节、逻辑跳题规则与测评计分配置 |
| `GET / PATCH / POST .../form/policy`（含 `/regenerate-token`） | 空间节点 `edit`（公开外链受组织 DLP 外链策略钳制） | 配置投放状态、实名/匿名范围、限填次数、定时开关与重置分享链接 |
| `POST .../form/sync-bitable` | 空间节点 `edit` + 目标空间 `create/edit` | 一键在当前空间自动创建关联多维表格并回填历史答卷，或绑定已有表开启实时增量入表 |
| `GET .../form/analytics` & `GET / PATCH / DELETE .../form/submissions*` | 空间节点 `preview` / `edit` | 获取实时聚合统计图表数据、分页筛选答卷明细、人工批改主观题分数、导出防公式注入 `.xlsx / .csv` |
| `GET / POST /api/v1/forms/public/{shareToken}`（及 `/my-submissions`、`/upload-grant`） | 按 `accessScope` 动态校验（公开态含防刷限流；内部态校验登录与部门范围） | 填报端拉取脱敏题目定义（**考试模式下服务端严格剥离标准答案与解析字段，提交交卷后才按策略下发判分结果！**）、申请访客附件令牌、提交或修改本人回执 |
| `GET / POST /api/v1/admin/forms*` | 管理台 `admin.shares.read / write` | 供 `console/` 跨空间审计全站收集中的公开/内部表单、回收量、访客附件占用与一键紧急关停违规公开表单 |

## 二、18 类全覆盖精致表单控件库（与多维表表单视图共源复用）

全部控件基于 `dokidoki` `design-system` 打造，彻底消灭旧版退化为单行 `<Input>` 的粗糙现象：

1. **文本与数值族**：单行文本（实时字数角标与格式掩码）、多行富韵律长文本（自适应增高）、数值与货币步进框（`NumberField` 极值橡皮筋反馈）、邮箱 / 手机号 / 网址专用校验输入槽；
2. **选择与视觉卡片族**：单选按钮组（支持横排/竖排/带图卡片三态与“其他”平滑展开填空框）、多选复选组（最少/最多项实时提示）、高可读亚克力搜索下拉框（`Combobox`）、多级省市区/分类级联选择器；
3. **量表与矩阵族**：星级/爱心/表情评分器（`1~5` 或 `1~10`）、**NPS 净推荐值 `0~10` 渐变胶囊刻度条**、**矩阵单选 / 矩阵量表题**（桌面端清晰对齐行列网格，移动端 `@container` 自动优雅折叠为分题卡片拒绝横向挤爆）；
4. **时空、组织与文件族**：五语种本地化日期/时间/区间选择器（`DateTimePicker`）、组织架构员工/部门选择器（内部实名表单可用）、带拖拽缩略预览与病毒扫描进度条的 **CAS 多附件上传槽（`FileDropzone`）**、手写确认/电子签名画板、富文本图文说明分隔块。

## 三、三栏可视化表单工作台与填报端细腻体验

```mermaid
flowchart LR
    Tab1["1. 可视化设计器 (Design)\n左：18 类题型积木 + 题库模板\n中：所见即所得亚克力仿真画布（桌面/手机实时预览切换）\n右：题目校验 · 测评赋分 · 可视化条件跳题流"] --> Tab2["2. 投放、权限与自动化 (Publish)\n实名/部门/匿名范围 · 限填与定时截止\n二维码海报与链接复制 · 云文档原位嵌入\n提交通知与多维表格实时同步开关"]
    Tab2 --> Tab3["3. 统计大盘与答卷明细 (Analytics)\n实时完成率/平均耗时 RollingNumber\n各题占比环形/条形图 · NPS 与测评分布\n单份答卷侧滑检视/主观题批改 · 一键导出 XLSX"]
```

- **填报端防丢稿与无感续接（`/form/:token` 与文档内嵌态）**：
  - 填报者每答一题实时暂存至浏览器按 `shareToken` 隔离的本地草稿槽，中途刷新、手机锁屏或触发登录鉴权跳回后**100% 自动恢复已填答案与当前页码**，绝不让人重填第二遍；
  - 多页长问卷顶部配备 `4px` 双波平滑进度条与分节标题导航；条件显隐触发新题目出现时采用 `CollapsibleRegion`（`0fr → 1fr`）柔和呼吸展开，必填漏填提交时自动平滑滚至首道漏填题并触发立体 3D 阻尼摇头提醒。
