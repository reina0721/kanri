# 邮箱两步验证升级

## 变更

邮箱验证分两次提交。已登录的旧客户端调用 `POST /api/v1/me/2fa/email` 会收到 HTTP 410。已有邮箱和身份验证器因子仍可使用。升级前签发且尚未使用的邮箱登录码需要重新申请。公开站点配置 `auth.mailDeliveryEnabled` 表示当前 SMTP 配置已就绪，控制台的测试邮件用于验证实际投递。

## 迁移

1. 滚动升级前，在入口层阻止旧的单步开启请求。升级所有后端实例并完成账号存储准备，再发布 Web 和 Console。账号域新增重置回执集合 `factor-reset-receipts`，历史账号缺省的因子修订号按零处理。
2. 自有客户端向 `POST /api/v1/me/2fa/email/prepare` 提交当前密码，按响应中的 `cooldownSeconds` 和 `expiresInSeconds` 提示重发时间与有效期。向 `POST /api/v1/me/2fa/email/confirm` 提交 `verificationCode`，以确认成功作为启用完成。关闭时申请 `delete-email-2fa` 验证码。
3. 内置超级管理员重置其他员工的因子时，每次独立确认生成一个 UUID `requestId`。网络中断或分库清理失败时，用原管理员身份和原请求 ID 重试。强制 MFA 的员工用密码重新登录并登记因子。邮件服务不可用时可登记身份验证器，确认后保存一次性返回的备用码和恢复码。
4. 自定义扩展升级到 `account.factor@2`、`verification.factor-storage@2` 和 `verification.committed-delivery@2`，在登记写入时传递读取到的因子修订号。协作扩展使用 `locks.store@2` 的 `JoinCollabRoom` 获得房间参与者句柄，在 HTTP 适配层处理 WebSocket 连接。邮件投递提供方实现 `mail.delivery` 2.1 的 `Ready(ctx)`，供公开站点配置和验证服务判断有效 SMTP 配置。仅投递邮件的 DLP 和通知模块兼容 2.0 和 2.1。替换账号凭据存储的扩展如提供提权登录，需实现 `api.ElevatedSessionStore.CreateElevatedSession`，在创建短时会话的同一事务中校验父会话。

## 回切与双向兼容

回切前暂停新登记和新重置，在新版服务上完成已开始的重置。停止签发登记凭据，等已签发凭据及待确认邮箱验证码过期，再回切服务和客户端。保留因子修订字段和重置回执集合，供再次升级时识别重试。旧服务会恢复单步绑定行为，回切期间持续在入口层阻止 `POST /api/v1/me/2fa/email`。

[登记与恢复契约](../../specs/http-and-auth.md)
