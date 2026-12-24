# Kanri 管理控制台（`console/`）

面向系统初始化、员工与层级部门全生命周期、三平面权限中心（`Teams × RBAC × 细粒度 ACL`）、桌面同步设备编队、内容级 DLP 与防病毒隔离区、防篡改审计哈希链验真及异构多存储拓扑在线编排（`/storage`）的企业级治理工作台。

## 容器部署

使用单条命令即可[安装或升级控制台容器](../deploy/README.md#console)，通过 `--api-target` 指定容器内网访问后端的地址，通过 `--web-url` 指定跳转至用户工作区的公开地址。[部署参数与默认值](../deploy/README.md#参数) · [生产 Dockerfile](../deploy/console/Dockerfile) · [部署脚本](../deploy/console/deploy.sh)

## 快速开始

本地开发代理默认转发至 `http://127.0.0.1:30000`。若需连接其他后端实例，将 [`.env.example`](.env.example) 复制为 `console/.env.local` 并设置 `KANRI_API_TARGET`（修改后重启开发服务）：

```sh
cd console
pnpm install
pnpm dev      # http://localhost:5174（自动代理 /api）
```

## 常用命令

| 命令 | 用途 |
| --- | --- |
| `pnpm dev` | 启动本地热更新开发服务器（端口 `5174`） |
| `pnpm build` | 执行 TypeScript 严格类型检查与生产构建 |
| `pnpm lint` | 运行 ESLint 静态检查 |
| `pnpm test` | 运行五语种词条对齐测试与 Headless Chromium 真实浏览器组件测试 |
| `pnpm api:check` | 核验 OpenAPI 派生类型声明与后端聚合契约一致 |
| `pnpm knip` | 检测未使用的导出、孤儿文件与冗余依赖 |

## 目录结构

```text
console/src/
├── components/     # 高密度表格、树形选择器、ElevatedBearerBar 二次提权状态栏与通用治理控件
├── features/       # 初始化向导、用户与五步离职交接、部门树、空间托管、ACL 与 RBAC、多存储拓扑与在线迁移、DLP/合规/审计/运维面板
├── lib/            # OpenAPI 生成类型契约、管理端请求管线与错误语义映射
├── locales/        # 五语种管理台词条（en、zh-Hans、zh-Hant、ja、ko）
├── routes/         # TanStack Router 文件路由树与鉴权守卫
└── stores/         # 管理员基础会话、Step-Up 短周期提权令牌与界面偏好状态
```

## 文档

- [管理控制台文档索引](docs/README.md)
- [管理控制台架构总览](docs/architecture/overview.md)
- [管理控制台已实现功能台账](../backend/docs/plans/console-features-implemented.md)
- [管理控制台演进路线清单](../backend/docs/plans/console-features-unimplemented.md)
