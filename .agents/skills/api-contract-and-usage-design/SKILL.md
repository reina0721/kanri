---
name: api-contract-and-usage-design
description: >-
  Universal first-principles specification discipline for external interfaces
  (HTTP/REST, streaming WebSocket/SSE, webhooks, RPC, and SDKs), independent of
  language or stack. Activate before authoring, updating, or reviewing machine-readable
  interface schemas (OpenAPI/JSON Schema) or consumer usage docs to enforce full schema
  fidelity, shared-base inheritance, capability choreography, and real error counterexamples.
---

# 接口契约与消费说明书设计准则（API Contract & Usage Design）

对外暴露的 HTTP、WebSocket/SSE、Webhook 或 RPC 接口，其契约与说明资产须同时满足**机器强类型代码生成**与**调用方零踩坑对接**双重标准。

## 一、双真源互补（机器结构契约 vs 行为编排说明书）

1. **机器契约（OpenAPI / Protobuf / JSON Schema）独占「结构真相」**：
   - 精确声明每个端点的路径、方法、唯一 `operationId`、鉴权方案、路径/查询/请求体类型、必填项、枚举值、长度/数值边界，以及成功与错误响应的全部属性；
   - **拒绝空心契约**：禁止用无字段定义的裸 `object` 或占位描述糊弄响应体，确保下游直接生成强类型客户端而无需翻服务端源码猜字段。
2. **调用说明独占「动态行为与防呆真相」**：
   - 专注 Schema 表达不了的动态信息：前置鉴权与状态门槛、跨端点多步调用时序、幂等与乐观锁冲突语义、配额与缓存可见性窗口、跨模块副作用、高频踩坑反例与错误码恢复策略。

## 二、共性协议单点下沉，单模块只写增量

1. 跨模块共享的响应信封、基础 HTTP 状态码、标准会话/令牌传递、CSRF 校验头、通用分页与多语言协商规则，**仅在公共协议规范中定义一次**。
2. 单模块文档通过链接继承公共基座，**严禁在各模块中重复粘贴公共信封与通用分页**；只写本模块独有的领域语义、标识寻址差异、特殊鉴权通道（如仅限 `Bearer` + 二次提权、单次流式握手票据、Webhook 验签头）与状态机约束。

## 三、按能力闭环颗粒化展开（拒绝 URL 流水账）

1. **端点与鉴权总表**：全量端点与源码注册集合 1:1 对齐，列明方法与路径、凭据通道与权限/风控前置守卫、幂等与频控特征、核心职责。
2. **分能力深描与多步编排**：
   - **前置条件**：调用前必须满足的会话态、权限码、资源 ACL、策略开关或二次认证门槛；
   - **多步调用时序**：如“批检 SHA-256 去重 → 申请直传授权 → 分片上传 → 原子提交版本”、“签发短效单次票据 → 建立 WS/SSE 连接”、“拉取同步清单 → `plan` 冲突预检 → `commit` 原子提交”，按先后顺序写清输入输出衔接；
   - **关键字段边界**：点明极易混用的参数细节——如稳定节点 ID 与路径的适用端点、`PATCH` 局部更新中“未传保留 / 显式 `null` 清空 / 传值覆盖”三态、多态鉴别字段的组合必填规则；
   - **真实请求与响应示例**：所有字段名与服务端传输 DTO 100% 一致；
   - **配额、缓存窗口与联动副作用**：写明字节/条数/频率上限、缓存刷新窗口与联动副作用（如权限变更刷新 `SpaceACLEpoch`、员工离职自动吊销会话与同步设备）。

## 四、源自真实拒绝分支的错误示范与错误码对照

1. **反面示范 100% 植根真实源码分支（禁编造假反例）**：
   - 优先覆盖高频踩坑：**凭据通道误用**（向 `Bearer-Only` 管理接口传 Cookie）、**标识类型混传**、**跳步调用**（未完成直传校验直接提交或复用已核销流式票据）、**高危/越界输入**（未知字段严格拒绝、非法路径/文件名）、**状态机或乐观锁冲突（`409`）**、**忽略 `429 Retry-After` 盲目重试**；
   - 每条反例固定给三要素：**① 错误请求 → ② 精确状态码与语义错误载荷 → ③ 触发根因与正确恢复写法**。
2. **模块全量语义错误码表**：列出模块对外全部业务错误码、HTTP 状态码、触发条件与客户端建议处置（标红字段、引导重登、按 `Retry-After` 退避、刷新基线版本合冲突），确保源码抛出的错误码零遗漏、已退役错误码零残留。
