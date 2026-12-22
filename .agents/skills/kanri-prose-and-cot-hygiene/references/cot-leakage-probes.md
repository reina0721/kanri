# AI 思维链与会话视角残留扫描探针

配合 [kanri-prose-and-cot-hygiene](../SKILL.md) 使用，用于快速定位可疑残留（命中后逐处语义核验，切勿盲目批量删除合法说明）。

## 1. 常用检索模式

在目标目录检索四类高频泄露：
1. **悬空会话与草稿引用**：`\(决策\s*\d+\)|审计项\s*[A-Z0-9]+|设计稿|本轮修改|本次提交|当前 PR|后续 PR`
2. **当前态表面新旧对比**（排查 `kernel/`、`contracts/`、`extensions/`、`architecture/`、`specs/`）：`以前是|原先会|旧版中|不再使用|used to|no longer|this cut`
3. **面向评审者的自我辩护**：`是安全的，因为|之所以正确是因为|this is safe because|simply forwards`
4. **含糊拖延词**：`应该够用|暂时先这样|probably fine|should be enough`

## 2. 合法保留项（防误杀）

以下内容**不属于**思维链泄露，审计时保留：
- **反事实回归约束注释**：如 `若释放锁前不校验随机令牌，崩溃重入的旧调用方会误删他人持有的锁`；
- **实测标定常数依据**：如 `重试上限 3s（实测 Windows Defender 扫描期间句柄占用峰值约 180ms）`；
- **运行期状态切换描述**：如 `旧连接排空后新连接池接管流量`（描述运行态而非提交史）；
- **空白错误丢弃理由注释**：`_ = os.Remove(tmp) // 临时文件无外部读取者，残留不影响一致性`；
- **`backend/docs/changelog/` 下的 ADR 备选方案与 Postmortem 事故时间线**。
