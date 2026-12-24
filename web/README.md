# Kanri Web 知识工作区（`web/`）

面向团队成员的知识创作与文档协作前端工作区，基于 React 19、TypeScript、Vite 8、Zustand、Tiptap、CodeMirror 6、`@silurus/ooxml` 与 Radix UI 构建。站点品牌、分片上传阈值、搜索防抖、分享默认值、水印样式、客户端 Office 渲染策略与实时通道开关均通过 `GET /api/v1/site/config` 动态下发。

## 容器部署

使用单条命令即可[安装或升级 Web 容器](../deploy/README.md#web)，通过 `--api-target` 指定后端代理地址，通过 `--console-url` 指定管理台与初始化向导入口。[部署参数与默认值](../deploy/README.md#参数) · [生产 Dockerfile](../deploy/web/Dockerfile) · [部署脚本](../deploy/web/deploy.sh)

## 快速开始

本地开发代理默认转发至 `http://127.0.0.1:30000`。若需连接其他后端实例，将 [`.env.example`](.env.example) 复制为 `web/.env.local` 并设置 `KANRI_API_TARGET`（环境变量优先级高于本地文件，修改后重启开发服务）：

```bash
cd web
pnpm install
pnpm dev      # http://localhost:5173（自动代理 /api，含 WebSocket 与 SSE）
```

## 常用命令

| 命令 | 用途 |
| --- | --- |
| `pnpm dev` | 启动 Vite 本地开发服务器（含 `/api` HTTP、WebSocket 与 SSE 代理） |
| `pnpm build` | 执行 TypeScript 编译检查与 Vite 生产分包构建 |
| `pnpm lint` | 运行 ESLint 静态代码检查 |
| `pnpm test` | 运行 Vitest 单元、组件、无损编解码往返与五语种词条对齐测试 |
| `pnpm api:check` | 核验前端 OpenAPI 生成类型与后端聚合契约零漂移 |
| `pnpm site-config:check` | 核验公开站点配置声明与 `runtimeconfig` OpenAPI 契约一致 |
| `pnpm format:check` | 运行 Prettier 代码格式检查 |

## 目录结构

```text
web/src/
├── components/     # 通用界面原语、WatermarkShield 水印护盾、StepUpDialogHost 二次验证宿主、成员与目录选择器
├── features/
│   ├── acl/        # 侧滑权限抽屉（预设角色、12 项原子权限、继承阻断、Explain 决策链诊断）
│   ├── activity/   # 空间修订时间线与桌面同步批次一键回滚抽屉
│   ├── auth/       # 动态品牌登录页（密码、TOTP/邮箱双因素、通行密钥、SSO）与桌面端 PKCE 授权确认页
│   ├── editor/     # Markdown 可视化/源码双模编辑器、CSV/TSV 表格与 JSON/YAML/TOML/ENV 结构化可视化编辑器、409 冲突合并
│   ├── history/    # 单文件版本历史抽屉、并排与统一视图差异对比、历史版本只读预览与回滚
│   ├── preview/    # 多格式只读预览器（@silurus/ooxml Word/Excel/PPT 画布、PDF 画布与安全光栅化、邮件归档、EPUB、图片灯箱）
│   ├── search/     # Ctrl+K 全局命令与检索面板
│   ├── settings/   # 个人资料、五语种与明暗主题同步、双因素认证、个人访问令牌、同步设备与空间治理设置
│   ├── shares/     # 文件/文件夹外链创建弹窗与访客提取码浏览落地页
│   ├── sidebar/    # 空间切换器、隐式穿越目录树、收藏夹与搜索侧栏
│   ├── trash/      # 回收站原路径/指定目录恢复与彻底清除
│   └── workspace/  # 个人工作台首页、目录列表/网格视图、文档阅读编辑舞台与断点续传队列面板
├── lib/            # API 客户端、hash-wasm 流式 SHA-256 秒传与分片上传管理器、WS/SSE 实时客户端与本地草稿存储
├── locales/        # 五语种词条目录（en、zh-Hans、zh-Hant、ja、ko），受自动化键集对齐测试保护
└── stores/         # 客户端会话、站点配置、目录树展开态、实时连接与抽屉瞬态存储
```

## 运行时配置契约

管理员在控制台修改运行时策略后，后端通过 `GET /api/v1/site/config` 投影公开字段，Web 与控制台共享同一份生成类型声明。修改后端响应结构后，在 `web/` 下运行 `pnpm site-config:generate`（生成器位于 [`tools/site-config`](tools/site-config/package.json)），测试套件会自动对照 [`runtimeconfig/openapi.yaml`](../backend/extensions/domains/site/runtimeconfig/openapi.yaml) 核验一致性：

- `site.branding`：站点名称、标语、徽标、页脚信息、支持入口、默认语言与全站公告横幅。
- `site.portal`：控制台跳转地址、外链分享策略、默认分页大小、分片上传并发度、目录可见性、搜索防抖与实时连接开关。
- `security.login` 与 `pats`：密码复杂度、多因素登录策略及个人访问令牌签发上限与有效期范围。
- `storage.quotas`：全局与单空间单文件体积上限。
- `preview.renderer` 与 `office.editor`：浏览器本地 `@silurus/ooxml` Office 优先渲染开关、格式白名单、服务端安全光栅化水印策略及外置 OnlyOffice 在线编辑协同开关（外置节点离线时自动无感退回浏览器只读预览）。

## 文档

- [Web 知识工作区文档索引](docs/README.md)
- [交互细节与联动不变量备忘录](docs/architecture/interaction-details-and-invariants.md)
- [Web 工作区已实现功能台账](../backend/docs/plans/web-features-implemented.md)
- [Web 工作区演进路线清单](../backend/docs/plans/web-features-unimplemented.md)
- [HTTP 响应信封、鉴权与流式安全规范](../backend/docs/specs/http-and-auth.md)
