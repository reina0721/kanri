# 卷 02：根级 `frontend/` Monorepo、Node SSR、飞书双轨壳层与双窗 Local-First 桌面端

[← 上一卷：源码 X 光审计与清退台账](01-codebase-xray-and-retirement-ledger.md) · [返回总契约](README.md) · [下一卷：云文档零顶栏亚克力交互与双轨治理 →](03-cloud-docs-zero-toolbar-and-dual-track-governance.md)

Kanri 终端用户界面全面重构至与 `project-dokidoki/frontend` 1:1 同构的根级 **`frontend/` pnpm Monorepo**。通过严格的单向包依赖与跨宿主窄插口（`host-ports`），在同一套设计系统、空间编排原语与自治业务域之上，同时驱动 **`apps/web`（TanStack Start + Nitro Node 22 混合 SSR/CSR）** 与 **`apps/desktop-win`（Wails v3 双窗口二合一全量 Local-First 离线优先桌面客户端）**。

## 根级 `frontend/` Monorepo 单向依赖拓扑

```mermaid
flowchart BT
    Ports["packages/host-ports（零 React 纯 TS 跨宿主窄插口）\n7 大基础端口 + WindowChromePort + LocalFirstVaultPort\nadapters-web（浏览器/SSR 安全降级） · adapters-desktop-win（Wails v3 IPC & SQLite 离线账本）"]
    SDK["packages/contracts-sdk（零 React 纯 TS 契约与传输底座）\nOpenAPI 3.1 派生客户端 · site-config 派生契约 · Step-Up 原位单飞重放\n16 频道分片实时池 · CAS 指纹秒传与受控访客上传器"]
    I18N["packages/i18n\n五语种（zh-Hans / zh-Hant / en / ja / ko）协商 · 日期/相对时间/字节本地化格式器"]
    DS["packages/design-system（原汁原味 dokidoki 鲜活灵动设计系统）\n首帧 boot-script 与 #f06e8e 樱花粉领衔 7 套 OKLab 色板 · 五语种 :lang() CJK 字族\n50+ 无框双层亚克力/触底收影/水波纹/跟手滑块/多剧种编排/颜文字/微斜切与装饰原语"]
    Shell["packages/app-shell（飞书双轨多页签分屏光学外壳）\n窄胶囊应用轨（含常驻 AI 助手 & Agent）· 可折叠/悬停亚克力无限页面树\n无边框标题栏融合弹性多页签栏 · 左右无级分屏器 · 右侧亚克力 Side Peek · 跨域意图插槽"]
    Domains["packages/domains/*（14 个物理隔离自治业务域，零跨域私有导入，自持五语种词包）\ncloud-docs · forms-studio · bitable · sheets · whiteboard · mindnotes · presentation\nai-agent · drive · office-preview · calendar-tasks · inbox · templates · auth-settings"]
    WebHost["apps/web\nTanStack Start + Nitro Node 22 SSR/CSR 混合宿主\n/_web/healthz · 同源 API 代理 · 公开分享/表单原生 SSR"]
    WinHost["apps/desktop-win\nTanStack Router 纯静态双窗 SPA 宿主（workspace 主窗口 + tray 托盘窗）\n定向输出至 ../desktop-win/internal/webui/dist 供 Go embed"]

    SDK --> Ports
    DS --> I18N
    DS --> Ports
    Shell --> DS
    Shell --> I18N
    Shell --> Ports
    Shell --> SDK
    Domains --> Shell
    Domains --> DS
    Domains --> I18N
    Domains --> Ports
    Domains --> SDK
    WebHost --> Domains
    WebHost --> Shell
    WebHost --> Ports
    WinHost --> Domains
    WinHost --> Shell
    WinHost --> Ports
```

### 目录结构与工程链对齐

```text
frontend/
├── apps/
│   ├── web/                    # TanStack Start (Vite 8 + Nitro) Web 服务端与客户端混合宿主
│   └── desktop-win/            # Wails v3 双窗静态 SPA 宿主（主工作台窗口 + 460x680 托盘同步浮窗）
├── packages/
│   ├── host-ports/             # 跨宿主窄插口（adapters-web + adapters-desktop-win）
│   ├── contracts-sdk/          # OpenAPI 3.1 与 site-config 强类型派生客户端、实时连接池与离线队列协议
│   ├── i18n/                   # 五语种协商、RTL 镜像与本地化格式器
│   ├── design-system/          # 原汁原味 dokidoki 光学亚克力、OKLab 色阶、触觉物理与空间编排组件库
│   ├── app-shell/              # 飞书双轨多页签分屏壳层、Active Engine Cap=3 内存调度器与跨域意图总线
│   └── domains/                # 14 个自治办公与协作业务域（各域自持 locales/{zh-Hans,zh-Hant,en,ja,ko}.json）
├── internal/
│   ├── lint-config/            # dependency-cruiser 单向图规则、oxlintrc.json 与 eslint.config.ts
│   └── scripts/                # sync-openapi.ts、sync-site-config.ts 与 build-desktop-embed.ts
├── tests/
│   ├── arch/                   # 8 项静态架构、光学合成器安全与全代码树零裸英文 AST 守卫
│   └── e2e/                    # Playwright Chromium + WebKit 双引擎端到端实跑套件
└── Dockerfile                  # Node 22 Alpine 多阶段 Nitro SSR 生产构建镜像
```

- **构建、容器与发布流水线全链路同步**：
  - `deploy/web/Dockerfile` 与 `backend/tools/deploygen` 由静态 Nginx 切换为 **Node 22 Alpine Nitro SSR 运行时镜像**（监听可配置 `HOST:PORT`，内置同源 `/api/**`、`/healthz`、`/readyz` 及 WebSocket 流式反向代理或网关衔接，暴露自身探针 `GET /_web/healthz`，通过请求期服务端环境变量读取 `KANRI_API_TARGET`、`KANRI_PUBLIC_URL`、`KANRI_CONSOLE_URL`，彻底省去旧镜像 `sed` 改写静态 `index.html` 的脆弱脚本）；
  - `dev-scaffold/compose.yaml` 中 `web` 服务挂载 `../frontend` 工作目录执行 `pnpm --filter @kanri/web dev` 热重载；
  - `.github/workflows/backend.yml` 与 `release.yml` 切换至 `pnpm --dir frontend run verify`（构建 `kanri-web-ssr.tar.gz` Node Nitro 独立产物包，并在 `desktop-win` 构建前先执行 `pnpm --dir frontend run build:desktop` 生成嵌入静态包）。

## `apps/web` 按路由混合渲染（TanStack Start + Nitro SSR）

| 路由族 | 渲染策略 | 首屏与安全契约 |
|---|---|---|
| **公开外链分享（`/share/:token`）与公开收集表单（`/form/:token`）** | **原生 Node SSR + 短周期 SWR** | 首屏服务端携带 `Accept-Language` 与访客凭据直出完整语义 HTML、预编译双态色板 `<style data-dkf-palette="true">` 及 OpenGraph / Twitter Card 社交预览卡片（标题、摘要、安全封面图），实现社交软件粘贴链接即显精美卡片与首屏 `0ms` 秒开；**对设置了访问密码、仅组织内部可见、已停用或开启高密防泄漏（DLP）的资源，服务端严格脱敏 `<meta>` 标签，绝不向匿名爬虫暴露真实标题或正文片段**。 |
| **登录认证流（`/login`、`/register`、`/forgot-password`、`/auth/*`）** | **轻量 SSR 直出** | 首字节锁定浅/深主题与站点品牌配置（`site/config`），零闪白、零水合抖动。 |
| **核心办公工作台（`/`、`/s/:spaceId/**`、`/drive`、`/inbox`、`/tasks`、`/calendar`、`/templates`、`/ai`、`/settings`）** | **零等待 CSR（客户端直绘）** | 跳过无收益的重型富文本/表格服务端 HTML 拼装，首帧经 `<head>` 内联 `getCriticalBootCss()` 与 `getThemeBootInlineScript()` 锁定画布，冷启动按需启用清透无框开幕帷幕 `StageBootVeil`（退场首帧立即 `pointer-events: none`）；`apps/desktop-win` 100% 复用同一套 TanStack Router 强类型路由树。 |

## 原汁原味 `dokidoki` 鲜活灵动设计系统 × 飞书双轨多页签壳层

### 1. 原汁原味 `dokidoki` 视觉与器物触觉全量保留

不做任何“企业后台灰化阉割”，将 `project-dokidoki/frontend/packages/design-system` 全部光学、动效与灵动细节原汁原味注入办公舞台：

1. **90%+ 净白/曜黑零色雾画布与清透樱花粉默认主色**：
   - 浅色画布严守纯净 `#ffffff`、内凹槽采用无色相极浅净灰 `rgb(0 0 0 / 0.034)`，深色画布采用净曜黑 `#141416` 与微提亮层 `#1e1f23`；
   - 默认主交互色锁定**清透樱花粉 `#f06e8e`**（完整保留海天蓝 `#4581e1`、紫罗兰 `#9b5de5`、薄荷绿 `#3eb489`、暖琥珀 `#f59e0b`、清透青 `#199bb6`、珊瑚红 `#ef476f` 七套 `OKLab` 鲜活色板供用户在外观工作台毫秒级圆形 `ViewTransition` 切换）；
   - 全局文本选区采用清透樱花柔色高亮，所有输入框与云文档正文激活时呈现**柔和渐变的主题色呼吸光标**；文档与表单头图挂载 `CoverAtmosphereScope`，在 `OKLCH` 内双钳制提取封面氛围色仅注入局部 `--dkf-local-*` 柔光，绝不污染根级画布。
2. **三级无框表面纵深与双层托盘视线阶梯**：
   - 块级表面统一 `border: 0`（仅在多维表格与电子表格数据网格内部使用极低对比度光学微界线辅助万行横向视线对齐）；卡片遵循 `<article>` 主动作伪元素铺满热区 + 兄弟子控件抬高层级与 `:has()` **焦点礼让（Focus Deference）**；
   - 一级弹出浮层（菜单、划词浮岛、斜杠面板、选择器）统一采用高饱和镜面亚克力（`blur(20px) saturate(180%)` + 顶部镜面微高光 + 银灰主导 `20%` 主题色空气浮影，锁定静态圆角保帧率，右键及级联子菜单 `0ms` 瞬开）；
   - 全部确认与风险提示窗统一采用**无框双层托盘 `AlertModal`**（上半截温润半透信纸阅读区 + 下半截高通透光学亚克力底托，入场执行 `0ms 圆形语义图标弹入 → ~70ms 标题右滑 → ~140ms 正文与底栏错落落定` 的 `--dkf-ease-out-max` 阅读视线阶梯编舞；阻断态点遮罩触发顶部轴心钟摆摇晃，脏草稿点右上角 `×` 顺畅唤起双路径确认，退场首帧 `pointer-events: none` 走快收曲线并冻结载荷）。
3. **器物物理触感与鲜活社区微温度**：
   - 实心按钮细指针悬停混白提亮并抬升彩色空气柔影，按下 `95ms` 微沉并**即刻收拢消隐底影（`box-shadow: none` 触底收影）**，叠加 `O(1)` 委托柔边水波纹；异步加载态保持 100% 清晰文案并在底缘滑行双波不定态流光带（严格区分活跃 `aria-busy="true"` 与显式 `disabled` 粉彩态）；高危清理动作采用 `HoldButton` 按住慢蓄快退防误触；
   - `Switch`、`Segmented` 与桌面 `Dialog` 标题栏支持 `setPointerCapture` `1:1` 直接按住跟手拖拽吸附（严守仅激活滑块起拖、`offsetLeft/offsetWidth` 布局测量与主键位掩码防幽灵拖拽四条底线）；
   - 工作台首页、空间门户与模板中心融入**微斜切主标题字姿、镂空描边副标精神气与角落 16 步弹性旋转的半透装饰大图标 `ShadingIcon`**；文档表态、页边批注与记录评论全面启用 **`EmojiKaomojiPicker`（精选 Emoji + 温暖颜文字）** 与 `RollingNumber` 等宽滚轮计数；五语种严格通过 `:lang(zh-Hans | zh-Hant | ja | ko | en)` 路由正统地区 CJK 字族与垂直居中省略号 `⋯⋯`。

### 2. 飞书双轨多页签分屏空间外壳（`packages/app-shell`）

```mermaid
flowchart LR
    subgraph DualRail["左侧双轨导航区"]
        AppRail["窄胶囊应用轨（56px 无框悬浮亚克力）\n首页 · 收件箱(滚轮角标) · 任务 · 日历\n知识空间 · 物理云盘 · 模板中心\n常驻一级：AI 助手 & Agent\n底部：个人设置 / 主题色板 / 账号"]
        PageTree["无限无后缀页面树（可拖拽调宽 / 一键收起）\n空间切换器 · 收藏夹 · 无限嵌套云套件树\n（收起态移至左缘自动浮出镜面亚克力悬浮树）"]
    end

    subgraph Stage["主工作台（无边框标题栏融合多页签 + 双分屏 + 快览）"]
        TabBar["WorkspaceTabStrip（桌面端与原生窗口拖拽标题栏一体化融合）\n后退/前进 · 固定常驻页签(Pin) · 非对称弹性胶囊活动页签（跟手拖拽重排 / 中键秒关 / 离线状态点） · + 新建 · 分屏切换 · 窗口控制避让槽"]
        Panes["自适应并行主画布\n左主舞台 PrimaryPane  <-- 无级拖拽分屏手柄（双击 50:50 / 一键互换） -->  右并排舞台 SplitPane"]
        SidePeek["右侧镜面亚克力快览窗 AcrylicSidePeek\n收件箱原位批复 · 多维表『上属性+下富文档』记录页 · 双链与 #blockId 溯源（一键钉入右分屏或放大为主页签）"]
        TabBar --> Panes
        Panes -.-> SidePeek
    end

    AppRail --> PageTree --> Stage
```

- **多页签与分屏确定性内存预算（`Active Engine Cap = 3`）**：
  - 无论用户同时打开 15 个还是 30 个工作页签，同一时刻最多仅**当前可见主舞台**、**当前可见右分屏**与**展开态 `Side Peek`** 保活重型编辑器/WASM 画布与活跃 Yjs WebSocket 订阅；
  - 退入后台的页签立即将滚动锚点与选区路径快照存入内存会话表，确定性调用 Tiptap / Univer / Excalidraw / `@silurus/ooxml` 的 `destroy()` 释放内存与 Worker（保留 TanStack Query 热数据与本地加密 WAL）；切回时从热缓存 `< 120ms` 原位无感还原。

## 「无后缀知识空间（Spaces）」与「独立物理云盘（Drive）」双场域契约

| 契约维度 | 知识空间（`/s/:spaceId` 页面树） | 物理云盘（`/drive` 及空间物理文件库） |
|---|---|---|
| **承载资产** | 云文档（`.kdoc`）、专业表单（`.kform`）、多维表格（`.kbase`）、在线电子表格（`.ksheet`）、无限白板（`.kboard`）、双向思维笔记（`.kmind`）及跨空间快捷引用 | 二进制办公原件（`.pdf/.docx/.xlsx/.pptx`）、设计稿、音视频、`.zip` 压缩包、工程源代码与配置文件（`.json/.yaml/.toml/.env/.kanriignore`）、**需与本地磁盘编辑器 `1:1` 字节双向同步的纯 `.md` 文件** |
| **界面心智与层级** | **100% 隐去扩展名与字节大小**；任意页面/表单/表格/白板/导图节点自身均可直接挂载无限层级子页面，点 `+` `0ms` 无弹窗直入无标题画布 | 传统文件夹树，完整展示格式徽章、扩展名、等宽体积、哈希版本、排他签出锁与 `.kanriignore` 四层忽略规则预检工作台 |
| **Windows 同步盘映射** | 在本地同步目录投射为只读 `.kanri.url` 安全云指针（内含签名 `kanri://open?spaceId=...&nodeId=...` 元数据，**双击直接在 `kanri-desktop.exe` 主工作台窗口新页签 `0ms` 秒开**） | 通过 Windows CFAPI（`cldapi.dll`）与 NTFS FileIndex 追踪执行 `1:1` 真实物理文件按需水合与双向增量同步 |
| **双向无缝互转** | 云文档 `/` 菜单可直接嵌入云盘附件预览卡/灯箱 | 云盘预览 `.md / .docx / .xlsx / .csv` 时，顶栏主色按钮一键**「升级为知识空间云文档 / 多维表格 / 电子表格」**并在新工作页签打开 |

## `apps/desktop-win` 双窗口二合一与全量 Local-First 离线优先建档架构

### 1. Wails v3 双窗口协调契约（`desktop-win/internal/app/wails_app.go` 演进）

`kanri-desktop.exe` 托管同一嵌入式 SPA 的两个独立窗口实例，通过 `WindowChromePort`（Wails Event Bus + 本地 Loopback IPC）通信：

1. **桌面主工作台窗口（`kanri-main-workspace`，默认 `1360×860`，最小 `960×640`）**：
   - 启用 Windows 原生无边框窗口（Frameless + DWM 圆角阴影），将 `WorkspaceTabStrip` 顶栏空白区映射为原生拖拽区（`--wails-draggable: drag`），右侧通过 `--dkf-window-controls-inset` 精准内聚自定义亚克力最小化/最大化/关闭按钮；
   - 点击右上角关闭默认顺滑隐藏至后台托盘保活同步（支持在设置中切换关闭行为），接收资源管理器双击 `.kanri.url`、右键「在 Kanri 中打开」及 `kanri://` 单实例唤醒信号，直接在活跃主窗口新建或聚焦对应页签。
2. **系统托盘同步小浮窗（`kanri-tray-popover`，`460×680` 依附托盘图标弹出）**：
   - 100% `dokidoki` 光学亚克力表面：顶部空间同步总开关、等宽 `RollingNumber` 实时上下行速率与双波流光传输条、中部四页签跟手 `Segmented`（已挂载空间 / 待决冲突双栏 Diff 决策 / 同步历史与一键批次 `rollback` / 多账号 Profile 与带宽设置），每一空间卡片附带一键「在桌面主窗口打开空间」按钮。

### 2. 全量 Local-First 离线优先建档与因果对账状态机

为支持用户在飞机/高铁完全无网环境下打开 `kanri-desktop.exe` 依然能在知识空间内自由新建云文档、思维笔记、无限白板并互相打双向链接，建立端到端 Local-First 账本契约：

```mermaid
sequenceDiagram
    participant User as 离线桌面主窗口 (apps/desktop-win)
    participant Vault as 本地加密离线库 (desktop-win SQLite WAL)
    participant Engine as 对账协调器 (Reconciler)
    participant API as 后端 domains/library/spaces & collab/engine

    Note over User,Vault: 飞行无网阶段（校验空间缓存 ACL 含 create 且非 DLP 禁离线）
    User->>Vault: 1. 离线新建云文档 A(clientNodeId=UUIDv7) 与思维笔记 B(clientNodeId=UUIDv7)
    User->>Vault: 2. 在文档 A 内插入指向笔记 B(UUIDv7) 的双链并持续编辑 Yjs 增量流
    Vault-->>User: 页面树与页签显示柔和琥珀「本地离线草稿」呼吸圆点，双链跳转 0ms 本地直通

    Note over Vault,API: 恢复联网阶段（单飞幂等因果拓扑重放）
    Engine->>API: 3. POST /api/v1/spaces/{spaceId}/offline-mutations/reconcile（按父->子拓扑序提交 clientNodeId 建树批次）
    alt 父节点正常且写权限仍有效
        API-->>Engine: 4a. 原样采纳 clientNodeId 作为权威 nodeId 幂等落库（双链零改写天然闭合！）
        Engine->>API: 5a. 建立 Yjs 房间流式推送本地累积 CRDT 更新并归档首版快照
    else 离线期间父目录已被他人物理清除或当前用户在目标空间被降级撤权
        API-->>Engine: 4b. 返回受阻状态码（parent_deleted | permission_revoked）
        Engine->>API: 5b. 自动转投用户个人空间『离线冲突恢复箱 (Offline Recovery Vault)』创建保底节点并同步全部 Yjs 内容
        Engine-->>User: 6b. 弹出双层亚克力对账回执卡（提供一键打开恢复箱迁往新位置，100% 零丢字！）
    end
```

- **核心工程不变量**：
  1. **客户端幂等 UUIDv7 主键直通**：扩展后端 `CreateNodeInput` 接受客户端生成的符合规范的 `clientNodeId`（UUIDv7，按 `(spaceId, clientNodeId)` 唯一幂等校验）；由于正式入库后服务端直接沿用该 `nodeId`，**离线期间跨多篇离线新文档互打的 `@页面` 双链、块深链与内嵌引用在联网转正后无需二次全文替换即可 100% 原生闭合**；
  2. **DLP 高密空间严格熔断**：凡空间或节点有效策略包含 `disableOfflineCache: true` 或无 `download` 能力（如机密水印仅在线预览空间），`LocalFirstVaultPort` 自动切换为纯内存瞬态且在断网时置灰离线建档入口，严守企业防泄密边界；
  3. **凭据与本地落盘安全**：离线缓存与待对账 Yjs 增量在 `desktop-win` 本地 SQLite 中使用绑定当前 Windows Credential Manager 账号会话派生密钥的 AEAD 信封加密存储；一旦收到管理员远程擦除（`client:revoked / remoteWipe`）或账号登出，立即原子销毁密钥与离线库。
