---
name: repo-facade-design
description: >-
  Repository entry-page information architecture and top-level directory cleanliness skill.
  Activate when creating, redesigning, or updating root README.md, subproject README.md files,
  or top-level workspace directory layouts.
---

# 仓库门面结构与目录整洁设计（Repository Facade Design）

本 Skill 约束仓库根主页、子工程入口 `README.md` 的信息组织结构及顶层物理目录卫生（行文与标题语感同步遵循 [direct-technical-writing](../direct-technical-writing/SKILL.md)）。

## 1. 根主页信息层级（`README.md`）

根 `README.md` 面向首次打开仓库的读者，按以下五个板块依次展开，不堆砌内部模块计数或底层协议槽名：

1. **首屏定性区**：项目名称、一句平实准确的产品定义、精简技术标识（语言版本、运行平台、构建形态、API 与多语言范围）及页内章节锚点；
2. **`## 功能`**：以双栏表格归纳用户可感知的核心业务板块与具体能力，不罗列内部包路径；
3. **`## 架构`**：用一张层次清晰的 Mermaid 拓扑图呈现「接入端 → 在线服务 → 异步工作进程 → 底层内核与扩展模块」关系，配 3 至 4 条平实工程特质说明；
4. **`## 快速开始`**：给出 4 行以内的默认 Linux 原生启动命令，附一行容器开发环境（`.devcontainer`）说明；
5. **`## 仓库结构` 与 `## 文档`**：简明列出顶层子工程职责及核心文档直达链接。

## 2. 子工程入口结构（`<subproject>/README.md`）

子工程入口（如 `backend/README.md`、`web/README.md`、`console/README.md`）只聚焦该子工程日常研发所需的最短路径：

1. 一段两句以内的子工程架构与交付物概述；
2. `## 快速开始` 与 `## 常用命令`（统一默认 Linux 原生命令，单列清晰呈现，表格严禁遗留 `—` 空白缺口）；
3. `## 目录结构`（顶层源码树与一句话职责注释）；
4. `## 文档`（按主题分组的文档链接表）。

> 根主页与各子工程入口 `README.md` 的标题一律使用不带 `一、二、三、` 公文序号的纯短词标题。

## 3. 顶层物理目录整洁红线

- **零残留与零重复编排**：仓库根与子工程顶层严禁遗留未跟踪编译二进制、临时调试文件或功能重复的双份任务编排配置；
- **隐藏私有编辑器配置**：编辑器工作区配置统一置于标准点前缀隐藏目录（如 `.vscode/`、`.zed/`），保持语法合法并在 `.gitignore` 中明确受管或忽略策略，禁止无点号配置目录与源码子工程并排混放。
