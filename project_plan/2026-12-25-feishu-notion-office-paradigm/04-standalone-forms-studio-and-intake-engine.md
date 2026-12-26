# 卷 04：独立高颜值问卷与业务收集引擎（概念减法净版）及三栏工作台

[← 上一卷：云文档零顶栏亚克力交互与双轨治理](03-cloud-docs-zero-toolbar-and-dual-track-governance.md) · [返回总契约](README.md) · [下一卷：Notion × 飞书融合三层表格与记录富文档 →](05-three-tier-tables-and-record-rich-pages.md)

知识空间一等公民**「表单（`.kform`）」**由独立自治后端扩展叶 **`backend/extensions/domains/library/forms`** 与前端 **`frontend/packages/domains/forms-studio`** 协同承载。遵循概念减法准则，**彻底剔除在线考试标准答案判分与主观题阅卷评分冗余模块**，将全部打磨心血倾注于媲美 Tally × 飞书问卷 × Notion Forms 的高颜值问卷调研、业务数据收集、复合条件跳题、受控访客安全附件、实时图表统计大盘与向多维表格的无缝数据流转。

## 后端 `domains/library/forms` 概念减法与纯净契约

### 1. 概念净除与单叶自治边界

- **清理考试阅卷臃肿残留**：
  - 从 `backend/extensions/domains/library/forms/{api/types.go,openapi.yaml,internal/store/store.go,internal/httpapi/handler.go}` 及 `surface-lock.json` 中物理移除 `quiz_exam`、`weighted_assessment`、`ScoringConfig`、`ScoreBand`、`QuizResult`、选项 `isCorrect / points / dimension / weight` 字段以及 `PATCH /api/v1/spaces/{spaceId}/nodes/{nodeId}/form/submissions/{submissionId}/score` 阅卷路由；
  - `FormMode` 纯净收敛为 `"survey" | "intake"`（问卷调研 / 结构化业务提报）。
- **单叶自治窄接口装配**：
  - 薄入口 `extension.go` 保持零 I/O；通过消费方就地窄接口静态绑定：`spaces.node-lookup@1`、`spaces.node-lifecycle-hooks@1`（复制表单仅深拷贝题目树与跳题规则，自动初始化**全新空白答卷池与新分享令牌**；软删回收站期间自动冻结公开收集链接；硬删除级联释放答卷与独占附件引用；向全文检索贡献表单标题与全部题干选项文本）、`acl.evaluator@1`、`dlp.evaluator@1`、`blobs.uses@1`、`blobs.ingestion-gates@1` 与 `bitable.form-sync-sink@1`。

### 2. 引擎无关持久化集合（`ds:"..."`，SQLite / PostgreSQL / MongoDB 一致）

1. **`forms_definitions`**：`formId`、`spaceId`、`nodeId`、`mode`（`"survey" | "intake"`）、`schemaVersion`、`headerConfig`（封面预设或 CAS 哈希、纵向取景 `focalY`、品牌徽标、富文本导语、局部主题色种子）、`pages`（多页分节数组：`pageId / title / description / orderIndex`）、`linkedBitable`（可选绑定的多维表 `nodeId / tableId / fieldMapping / autoSync`）、`updatedAt`；
2. **`forms_questions`**：`questionId`、`formId`、`pageId`、`orderIndex`、`type`（18 类控件枚举）、`title`、`description`、`placeholder`、`required`、`validation`（字数/数值区间、正则/邮箱/手机号/网址校验、多选最少最多项数、附件 MIME 白名单与单文件字节上限）、`options`（支持带图卡片选项与“其他”自由补充填空槽）、`defaultPrefillKey`（支持 URL 查询参数 `?prefill_<key>=...` 预填）；
3. **`forms_logic_rules`**：`ruleId`、`formId`、`conditions`（`AND / OR` 复合条件组：`equals / not_equals / contains / is_empty / is_not_empty / gt / lt`）、`actions`（动态显示或隐藏指定题目/整节、答完本页跳往指定页、或提前跳转至指定致谢结束卡）；
4. **`forms_share_policies`**：`formId`、`shareToken`（信封加密存储）、`status`（`"draft" | "collecting" | "paused" | "closed"`）、`accessScope`（`"org_authenticated" | "org_scoped_teams_roles" | "public_anonymous"`）、`accessPasswordHash`、`maxSubmissionsTotal`、`maxSubmissionsPerUser`（登录态绑定 `accountId` 强去重，匿名态结合签名访客回执 Cookie 与每 IP 速率限制）、`opensAt`、`closesAt`、`allowSubmitterViewOwn`、`allowSubmitterEditOwn`、`recordSubmitterIdentity`（匿名问卷开启后服务端严格将 `submitterAccountId` 置空防反查）、`thankYouConfig`（自定义致谢图文、跳转按钮或再次填写开关）；
5. **`forms_submissions`**：`submissionId`、`formId`、`spaceId`、`nodeId`、`submitterAccountId`、`answers`（`questionId -> 类型化 JSON 值`）、`durationSeconds`、`version`、`submittedAt`、`updatedAt`；
6. **`forms_guest_upload_grants`（访客零越权 CAS 附件安全闸口）**：
   - 外部访客或无空间写权限的填表人在上传附件题时，先调用 `POST /api/v1/forms/public/{shareToken}/upload-grant` 获取绑定单道 `questionId`、限定 MIME 类型、最大字节数与 15 分钟有效期的单次上传令牌；
   - 上传流强制穿过 ClamAV/ICAP 病毒扫描与 DLP 内容安检，仅返回受 HMAC 签名的附件提交凭据供本次 `submitPublicForm` 消费，**全程不暴露任何空间目录枚举或任意 Blob 读取权限**。

### 3. HTTP 接口表面

| 路由与方法 | 鉴权与策略 | 职责 |
|---|---|---|
| `GET / PUT /api/v1/spaces/{spaceId}/nodes/{nodeId}/form` | 空间节点 `preview` / `edit` | 读取或原子保存表单完整页结构、18 类题目树与复合条件跳题规则 |
| `GET / PATCH /api/v1/spaces/{spaceId}/nodes/{nodeId}/form/policy` & `POST .../regenerate-token` | 空间节点 `edit`（公开匿名范围受组织 DLP 外发策略上限钳制） | 配置收集状态、实名/部门/匿名范围、限填配额、定时起止与重置外链 |
| `POST /api/v1/spaces/{spaceId}/nodes/{nodeId}/form/sync-bitable` | 源节点 `edit` + 目标空间 `create/edit` | 一键在同空间自动生成字段匹配的多维表格并回填存量答卷，或绑定既有表开启实时入表 |
| `GET .../form/analytics` & `GET / DELETE .../form/submissions*` & `GET .../submissions/export` | 空间节点 `preview` / `edit`（导出需 `download` 能力） | 获取完成率/平均耗时与分题聚合分布统计、分页筛选答卷明细、导出防公式注入（转义前导 `= + - @`）的 `.xlsx / .csv` |
| `GET / POST /api/v1/forms/public/{shareToken}`（及 `/my-submissions`、`/upload-grant`） | 按 `accessScope` 校验 + 速率限制 | 支撑 `apps/web` `/form/:token` 原生 Node SSR 首屏直出、签发单题访客附件令牌、提交答卷或按策略查看/修改本人回执 |
| `GET /api/v1/admin/forms` & `POST /api/v1/admin/forms/{formId}/status` | 管理控制台 `admin.shares.read / write` | 供 `console/` 跨空间审计全站收集中的表单、提交速率、访客附件占用，并支持一键暂停或关停违规外链表单（记入 Audit v2 哈希链） |

## 与多维表共源的 18 类 `dokidoki` 光学亚克力表单控件库

`packages/domains/forms-studio` 与 `packages/domains/bitable`（表单视图）100% 共用同一套无框内凹亚克力表单控件原语，彻底终结旧版降级为单行裸 `<Input>` 的粗糙体验：

1. **文本与数值校验族**：① 单行文本（底部中心展开 `2px` 樱花粉/珊瑚红焦点条 + 实时字数胶囊）；② 多行自适应长文本；③ 等宽数值与货币步进框（`NumberField` 极值双曲橡皮筋回弹）；④ 邮箱 / ⑤ 手机号 / ⑥ 网址专用校验槽；
2. **视觉选择与级联族**：⑦ 单选组（横排 / 竖排 / **带高清封面图的亚克力视觉卡片三态**，勾选“其他”经 `CollapsibleRegion` 平滑展开补充框）；⑧ 多选复选组（内凹呼吸光晕圈 + 最少/最多项实时温和提示）；⑨ 镜面亚克力可搜索下拉框 `Combobox`；⑩ 多级分类级联选择器；
3. **量表、NPS 与响应式矩阵族**：⑪ 多构件动效星级 / 爱心 / 表情评分器（`1~5` 或 `1~10`）；⑫ **NPS 净推荐值 `0~10` 渐变胶囊刻度条**（自动归类贬损者/被动者/推荐者）；⑬ **矩阵单选** / ⑭ **矩阵量表题**（宽屏呈现清晰对齐的斑马微光行列网格，窄屏 `@container < 560px` 自动折叠为逐行独立卡片，零横向滚动挤压）；
4. **时空、组织、附件与签名族**：⑮ 五语种本地化日期时间与区间拾取器 `DateTimePicker`；⑯ 组织架构员工/部门检索拾取器（仅内部实名范围启用，防外部枚举组织架构）；⑰ 带拖拽缩略图与双波病毒扫描进度条的 **CAS 多附件上传槽 `FileDropzone`**；⑱ Canvas 压感平滑手写确认签名板（加富文本分节图文说明卡）。

## 三栏可视化表单工作台与 `/form/:token` Node SSR 填报舞台

```mermaid
flowchart LR
    Design["1. 可视化设计画布 (Design)\n左：18 类题型积木 + 行业问卷模板 + AI 一句话生题\n中：所见即所得亚克力仿真舞台（跟手 Segmented 切桌面/手机预览，支持头图 CoverAtmosphereScope）\n右：字段校验 · 默认预填键 · 可视化 AND/OR 条件跳题编排器"] --> Publish["2. 投放、权限与流转 (Publish)\n收集开关 · 组织全员/指定部门/公开匿名范围 · 访问密码\n总份数与每人限填 · 定时开启截止 · 高清二维码分享海报\n云文档一键内嵌代码 · 多维表格实时入表绑定"]
    Publish --> Analytics["3. 统计大盘与答卷明细 (Analytics)\n总回收量/完成率/平均耗时 RollingNumber 翻牌卡片\n选择题占比环形与水平条形图 · NPS 净推荐值仪表卡\n答卷明细虚拟表 + 右侧 Side Peek 单份答卷详情检视 + XLSX 导出"]
```

- **填报端零丢稿与立体物理反馈（`/form/:token` & 云文档内嵌态）**：
  - `apps/web` 对 `/form/:token` 执行 TanStack Start 原生 Node SSR：微信、飞书、Slack 或浏览器打开链接首帧即呈现带封面局部柔光与五语种字族的清透表单（密码保护或内部表单直出体面的双层亚克力解锁/登录引导卡）；
  - 填报人每答一题实时写入 `host-ports` 按 `shareToken` 隔离的本地草稿槽——无论中途刷新、手机切后台还是跳登录页返回，**100% 自动恢复已填内容、已传附件凭据与当前页码**；
  - 多页问卷顶缘配备 `4px` 樱花粉双波追逐进度条；条件跳题触发新题浮现采用 `0fr -> 1fr` 平滑呼吸展开；漏填必填项提交时平滑滚至首道未填题并触发立体 3D 阻尼摇头提醒，提交成功呈现轻盈克制的完成回执卡（支持按策略一键查看或修改本人回执）。
