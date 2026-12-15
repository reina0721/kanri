---
name: lifecycle-adversarial-qa
description: >-
  Red-green TDD discipline and adversarial real-browser QA verification skill inspired by
  Kent Beck, obra/superpowers, and gstack (/qa). Activate when writing regression tests,
  running end-to-end UI verification, or stress-testing React SPAs and APIs against slow
  networks, rapid double-clicks, extreme inputs, and multi-viewport keyboard flows.
---

# 铁血红绿测试与真机浏览器破坏性挑刺官

专治「只测风和日丽 Happy Path，单测全绿但真人随便点两下就连发脏数据、丢表单或破版」。

## 一、测试两条铁血军规（拒绝常绿假测试）

1. **修 Bug 与加守卫必须亲眼见过红灯**：
   - 修复缺陷第一步绝不是改业务代码，而是**先写能稳定复现缺陷的自动化用例并观察它报错变红**，再修代码看它变绿。从第一秒起就绿的测试无法证明它锁住了漏洞。
2. **只断言外部可观测结果，不测“代码自己抄自己”**：
   - 断言真实 HTTP 状态码与载荷、落盘持久化记录、发出事件以及页面上用户可见可点的无障碍元素；
   - 严禁把函数内部私有调用顺序全 Mock 一遍写假测试——除了拖慢重构，拦不住真 Bug。

## 二、真机浏览器六路破坏性挑刺清单（UI 交付必过）

涉及前端界面与前后端联调，须用 Playwright / Vitest Browser Mode 按最暴躁用户习惯过完六关：

1. **连点狂魔与在途竞态**：
   - 提交保存、创建分享、回滚版本、权限修改按钮在 1 秒内狂点 5 次——是否发出重复写请求建出脏数据？按钮是否立即进入防重锁定？
   - 筛选栏或目录树快速连切 A → B → C，当 A 响应最慢最后返回时，视图是否被过期数据覆盖？
2. **弱网、断网与半途报错恢复**：
   - 人为延迟接口 2 秒，核查是否保持骨架/柔光稳态而非整页闪白重绘；
   - 填完长表单提交时遭遇 `400 / 409 / 429 / 500` 或断网：用户输入是否完整保留？是否展示可行动人话（零原始 JSON/堆栈）并支持原位重试？
3. **极端脏数据与多语种撑爆**：
   - 分别核查零记录冷库态与筛选无匹配态；
   - 注入 1 字符极短名、100 字符无空格路径/Hash、膨胀 40% 的英文/德文词条及特殊字符 `<>'"&`——验证零横向撑爆、零操作按钮挤出视口。
4. **全断点与纯键盘盲操**：
   - 实测 `1440px`、`1024px`、`820px` 与 `375px` 折叠布局；
   - 不碰鼠标纯用 `Tab` / `Shift+Tab` / `Enter` / `Space` / `Esc` 走完主路径：焦点框清晰、弹层锁焦点、`Esc` 逐层关闭归还焦点、中文输入法选词回车不误提交。
5. **强刷、前进后退与多标签页协同**：
   - 带筛选条件和页码按 `F5` 或前进后退，视图状态是否分毫不差？
   - 在第二个标签页登出或切主题，当前标签页是否及时感知并体面处理？
6. **控制台与网络零暗伤**：
   - 全程核查 Console 与 Network：**零 `Uncaught Error / Unhandled Rejection`、零 React 运行时警告、零无限循环死请求、零 `404` 静态资源**。

## 三、发现即闭环

挑出缺陷绝不止步于写测试报告：在授权范围内当场定位根因 → 补红灯自动化回归用例 → 修穿代码 → 复跑变绿。
