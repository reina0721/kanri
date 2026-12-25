# @dokidoki/i18n

跨端多语种基础设施与通用词条字典，覆盖 `zh-Hans`、`zh-Hant`、`en`、`ja`、`ko` 五语种规范化与参数插值。

## 模块分工

- `src/index.ts`：语言码标准化（含 `Accept-Language` 回退映射）与类型安全的 `translate()` 查词函数。
- `src/locales/*.json`：五语种共享壳与基础交互词条，由 `tests/arch/i18n-parity.test.ts` 校验键集合与占位符完全一致。
