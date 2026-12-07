# 外部发行的具名扩展模板

外部归档任务从文件源读取内容，由摘要单元校验并写入报告。这个目录给出了该任务两个叶的格式 2 注册绑定和清单。完整的运行入口、业务实现及原版格式 1 清单在相邻的独立归档样例中。创建新扩展时使用本页的具名声明。[归档命令](../../../compat/testdata/archive/cmd/archive/main.go) · [原版完整输入](../../../compat/testdata/archive/extensions/catalog/archive/profile.json)

| 作者要实现的接口 | 可直接参照的文件 |
| --- | --- |
| 输入记录的两个字段分别消费文件源与报告输出，具名结果发布校验能力 | [摘要注册代码](domains/archive/digest/bindings.go) · [摘要清单](domains/archive/digest/extension.json) |
| 注册函数无输入，直接发布一个具名输出 | [报告注册代码](integrations/report/bindings.go) · [报告清单](integrations/report/extension.json) |

摘要清单先列 `archive.report → in.Report`，后列 `archive.input → in.Input`；Go 输入记录先声明 `Input`，后声明 `Report`。生成器用协议键取得值，再以字段名构造输入。模板里的 `Bind` 把命名字段传给同叶原有 `Register`，使同一套业务实现可以对照两代声明。自建叶可以在 `Bind` 中直接构造业务对象。输出能力 `archive.check` 直接绑定具名结果 `check`。若需发布多个能力，同样以一个记录返回并为每个能力填写 `from`。用于回调、汇聚和两种同型能力时，在消费端断言实际行为。[同型反序与混合代际](../../../../tools/extcatalog/named_wiring_test.go)

外部产品拥有自己的扩展树、命令与 `extensions/assemble`。独立试验在临时模块中复制归档业务代码、从同一版本 `assemble.Template()` 取得本地装配器，以公共 kernel/contracts 和固定的生成器构建。复制本目录两个叶的 `bindings.go` 和 `extension.json` 到对应原版叶后，继续沿用格式 1 的 profile 和其余老叶。完整生成、严格检查、冷编译和进程消费可从仓库根运行。[装配器模板](../../../../extensions/assemble/template.go) · [独立消费者](../../archive_consumer_test.go)

```sh
./tools/go -C tests/arch test -count=1 -run '^TestExternalArchiveConsumption$/^external-named-readers$' .
```

纯 v1 对照冻结了原归档清单、注册符号、实参及结果顺序和所生成目录的摘要。新工具同时读 v1/v2；未知格式或缺失具名字段会给出诊断。仍运行 v1 工具的部署可把 `KANRI_V1_EXTCATALOG` 指向归档中的绝对路径，额外验证旧工具拒绝 v2 后仍能还原原版选集与生成结果。兼容窗口的最后外部读者由部署方登记。当前没有预设删除版本；最后消费者采用具名声明、归档回切也完成退役后再撤除 v1 读者。[旧读者与实物回切](../../archive_reader_test.go)
