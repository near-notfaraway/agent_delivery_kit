# Agent Delivery Kit

让编码 Agent 按确认的需求和方案开发，分批交审，按固定版本交付。

Agent Delivery Kit 是一组交付 Skills、文档模板和 Go CLI。它在你已有的编码 Agent 环境中使用：你提出业务需求、审阅方案和实现结果，Agent 负责整理材料、准备隔离工作区、按依赖开发，并组织验证和交接。

当一个需求涉及多个仓库或多个会话时，任务边界、评审结果和交付版本很容易散落在聊天里。工具包把这些信息保存在需求目录中，让接手的 Agent 有据可查，让你知道当前该审什么、下一步能做什么。

[快速开始](#快速开始) · [开发中的常用请求](#开发中的常用请求) · [交付材料](#交付材料) · [交付看板](#交付看板) · [CLI 参考](docs/cli.md)

![交付流程：需求确认、方案确认、仓库准备、逐任务技术评审与交付和集成验收。独立任务可并行，有依赖的任务等待上游完成。](docs/assets/delivery-flow.svg)

## 为什么使用 Agent Delivery Kit

**一份需求贯穿开发和验收。** 需求与方案分别确认后再准备开发；实现中发现范围、契约或验收变化时，回到对应材料处理。最终验收从真实应用或调用方入口核对需求场景，交付报告保留各仓库修订、验证结果和待完成事项。

**分批评审，也能看见完整改动。** 每轮交审同时提供本轮增量和相对固定开发基线的任务累计差异。评审者核对改动目的、需求依据和存量兼容行为，需求外修正单独核对授权。你可以逐轮确认结果，也能在最终提交前看清整项任务的变化。

**跨仓库按确切版本交接。** 上游交接包含固定提交、接口或数据契约，以及下游获取和解析该版本的验证。上游修复后，当前交付修订与首次完成记录分别保留，下游按核验后的版本继续。无依赖的任务可在宿主支持时并行，有依赖的任务等待前置就绪。

**换会话后核对记录，接着做。** 需求、方案、任务认领者、有效确认和验证证据保存在本地。新会话先核对记录、Git 和执行状态，只补未完成步骤；已有的有效批准和仍适用的验证结果可以复用。

**隔离开发，关键协作条件由 CLI 检查。** 各仓库使用需求独立的 worktree，保留原仓库的工作区和规则。`coordctl` 在任务写入时检查认领冲突、依赖状态、相关待批准决策及适用的提交证据；整体记录更新加锁并核对读取版本。

项目不绑定模型、IDE 或企业需求系统，沿用业务仓库的规则和工具链，默认使用通用 Agent；专业角色是可选项。

## 适用场景

- 一个需求同时修改 API、SDK 或其他业务仓库，需要协调依赖和交付版本。
- 多个 IDE / CLI 会话分别处理任务，需要共享范围、进度和评审结果。
- 一项较大的改动需要分批交审，并在最终提交前核对累计差异。
- 开发中断或更换 Agent 后，需要保留已有成果并继续原任务。

## 快速开始

准备能读取本地 Skills、读写授权文件和执行命令的编码 Agent，以及 Git、Go 和业务仓库所需工具链。具体版本见[运行要求](#运行要求)。

### 1. 安装入口 Skill

在终端执行，推荐全局安装。使用此安装方式需要 Node.js 22.20 或更新版本：

```bash
npx skills add near-notfaraway/agent_delivery_kit --skill agent-delivery-kit -g
```

只需安装 [agent-delivery-kit 入口 Skill](skills/agent-delivery-kit/SKILL.md)，其余阶段从工具包检出中按需读取。安装后确认你的 Agent 能发现该 Skill。

也可以让 Agent 代为安装：

> 请从 `https://github.com/near-notfaraway/agent_delivery_kit` 全局安装 `agent-delivery-kit` Skill，并核验当前环境能发现它。

手动安装时，在宿主的 Skill 管理界面导入 `skills/agent-delivery-kit/SKILL.md`，或将 `skills/agent-delivery-kit/` 复制到其支持的目录。

### 2. 让 Skill 初始化

在 Agent 对话中发送：

> 用 `agent-delivery-kit` Skill 初始化。

Agent 会复用有效的工具包检出；没有可复用检出时，默认检出到 `~/.local/share/agent-delivery-kit`，然后构建并试运行 `coordctl`。完成后会报告实际工具包位置和 CLI 检查结果。已有本地检出时，在请求中指定其绝对路径。

初始化只准备工具包，业务需求在下一步启动。默认使用现有通用 Agent；如需配置需求设计、评审或验收角色，可以在初始化时提出。

### 3. 提出你的第一个需求

在 Agent 对话中描述业务目标，提供仓库位置及已有约定。下面是一个虚构的订单导出需求，请替换为你的路径和业务规则：

```text
用 agent-delivery-kit 交付需求“订单导出”。

目标：在订单列表按日期导出 CSV，保留现有查询和权限规则。
涉及仓库：
- API：/absolute/path/to/orders-api
- Web：/absolute/path/to/orders-web
开发基线：两个仓库各自的 main 分支。
需求分支：feature/order-export。

请先整理需求和技术方案，确认后在隔离 worktree 中开发。
每个里程碑完成后交审；提交和推送由我另行授权。
```

业务目标和仓库位置足以开始需求整理；分支、基线和执行配置可以在准备开发前补齐。已有需求、参考方案或开发分支时，一并提供，Agent 会核对其与本次需求的关系。

在支持自动匹配 Skill 的宿主中，也可直接说“我有个需求需要实现……”。其他情况下，按宿主支持的方式选择 Skill 或在对话中直接点名调用。

### 4. 按交付结果推进开发

Agent 会依次交付以下材料。你围绕当前版本和范围确认结果，也可以直接提出修改意见：

| 你审阅或决定什么 | Agent 随后做什么 | 主要入口 |
|---|---|---|
| 需求范围、业务规则和验收条件 | 基于确认需求核查仓库并设计方案 | `requirement.md` |
| 技术方案、契约和验证计划 | 在授权范围内准备 worktree、任务依赖和里程碑，开始开发 | `design.md` |
| 每轮改动、评审问题及验证结果 | 修复本轮问题，或在通过后继续下一里程碑 | `reviews/<任务>.md` |
| 整项累计差异及提交范围 | 完成提交前检查，按授权提交并核验固定交接 | 评审稿、固定差异及验证记录 |
| 验收方案、本地或部署路径及执行操作 | 核验实际运行版本，执行需求场景，修复后复验 | `validation/integration.md` |
| 最终结果和收尾范围 | 汇总交付修订、遗留条件，按授权归档或清理 | `delivery-report.md` |

例如，需求稿通过后可以说“当前需求 v0.1 通过，请整理技术方案”；第一轮实现通过后可以说“M1 通过，继续下一轮”。中间里程碑通过放行下一轮开发，提交、推送、PR、合并和部署按实际范围分别授权。

相关固定版本和前置就绪后可先做局部联调；最终验收覆盖完整确认范围。任务完成和整体验收分别记录，代码已提交时仍可能有必需的运行场景待验。

## 开发中的常用请求

以下请求发给 Agent，由它读取记录并调用对应 Skill 或 CLI。

**查看进度与下一步**

> 查看需求目录 `/absolute/path/to/requirement-directory` 的当前进度，说明已完成、待评审、阻塞事项和下一步。

**换会话继续开发**

> 用 `agent-delivery-kit` 继续需求 `/absolute/path/to/requirement-directory`。先核对有效确认、任务状态和实际改动，再继续未完成步骤。

续接会沿用原材料位置、worktree 和任务认领者，核实原执行者已停止后再写入。有效的评审和验证可复用，已成功的提交或完成操作不重复执行。

**处理反馈或验收缺陷**

> 继续处理需求 `/absolute/path/to/requirement-directory`。验收中发现：……。请核对原场景和当前运行版本，处理后复验。

**只整理某个阶段的材料**

> 读取 `/absolute/path/to/agent_delivery_kit/skills/technical-design/SKILL.md`，基于已确认的需求 `/absolute/path/to/requirement.md` 整理技术方案。

各阶段可按输入和授权单独使用。临时试用或宿主不支持安装 Skill 时，也可直接读取本地 `skills/agent-delivery-kit/SKILL.md`，再附上初始化、新需求或续接请求。

**完成后收尾**

> 需求 `/absolute/path/to/requirement-directory` 已完成。请核对完成依据，整理最终报告，并列出可归档或清理的资源。

## 交付材料

每个需求有独立目录，默认在工具包检出的 `workspaces/<需求名>/`，也可指定其他位置。材料按阶段生成，你主要审阅需求、方案、评审稿、验收记录和最终报告：

| 材料 | 用途 |
|---|---|
| `AGENTS.md` | 需求级指令入口，引用交付规则；业务仓库自身的指令继续适用 |
| `requirement.md` / `design.md` | 各保留一份最新正文；两份文档可分别关联线上文档并按需同步 |
| `sources/` | 按需保存输入原文及来源索引，供复核及接手 |
| `delivery.json` | 协调者通过 `coordctl delivery-update` 维护的整体进度、确认记录和当前交付修订 |
| `control/bin/coordctl` | 建立需求时构建并登记，用于创建和维护交付记录 |
| `control/` 中的执行材料 | 方案确认、授权仓库就绪后生成 `execution.md` 和 `job.json`；决策按需记录在 `decisions.jsonl` |
| `reviews/` / `validation/` | 任务或里程碑的技术评审稿、固定差异、验证结果及证据；集成验收方案与结果默认在 `validation/integration.md` |
| `repos/` | 各业务仓库的隔离 worktree |
| `delivery-report.md` | 最终交付结果、各仓库修订及下游交接说明 |

`workspaces/` 已被工具包的 Git 忽略。真实需求材料和本地状态不应提交到公开仓库；业务代码在各仓库的授权 worktree 中交付。

需求和方案各维护一份最新正文，版本及确认依据由[整体交付记录](skills/delivery-flow/references/delivery_records.md#文档状态与版本)关联。技术方案保存设计与验证计划；开发进度、里程碑批准和实际测试结果保存在交付、执行、评审或验证材料中。文档已有明确线上关联时，按[文档线上同步规则](skills/_shared/references/document_sync.md)更新并回读。归档保留最新需求、方案、最终报告和必要交付证据。

## 交付看板

![交付看板需求总览：显示需求统计、阶段筛选、待处理事项和最近更新时间。](docs/assets/dashboard-overview.png)

*图：交付看板的需求总览（示例数据）。*

在工具包根目录启动 Dashboard：

```bash
go -C coordctl run . dashboard --root ../workspaces
```

打开终端打印的地址。总览默认按**最近更新降序**排列，可以搜索需求、按阶段筛选；打开详情可查看阶段历史、任务进展，以及已登记的评审和验收材料。也可在本机页面导入其他工作区或单个需求目录。

服务监听 `0.0.0.0`。在局域网的另一台设备查看时，将打印地址中的 `127.0.0.1` 替换为运行机器的局域网 IPv4，保留端口和会话路径。远程访问为只读，目录导入在本机完成。更多参数见 [Dashboard CLI 参考](docs/cli.md#dashboard本地交付看板)。

## 运行要求

- **Agent**：能阅读 Markdown Skills、读写授权文件并执行命令。可使用通用子 Agent、独立会话，或由同一执行者按依赖顺序处理。
- **CLI**：Go 1.23 或兼容工具链，支持 Unix `flock` 的系统，以及可读写的共享本地文件系统。Windows 尚未验证。
- **业务仓库**：Git、对应语言工具链、可获取的依赖和所需隔离验证环境。
- **评审证据工具**：使用自带 Python 脚本时，需要 Python 3.9+ 和 Git 2.33+。

无需安装外部 Skills 或自定义 Agent。可选的外部 Skills 由宿主环境管理，工具包不会自动安装。`agents/` 中的需求设计、任务评审和集成验收角色可按宿主能力安装，见[配置可选专业角色](skills/agent-delivery-kit/references/optional-agent-setup.md)。

## 使用边界

- 只支持共享本地文件系统上的协调，跨机器协作尚未验证。
- 没有任务租约、心跳、超时回收和自动重试；中断后按 [恢复约定](skills/delivery-flow/references/recovery_and_corrections.md) 继续。
- Agent 由宿主运行；CLI 不启动或托管 Agent，不生成文档，也不认证人工批准的真实性。
- CLI 在认领、首次完成和跳过时阻止相关待批准决策，认领时核验上游消费修订，首次完成时核验提交与登记基线、需求分支的关系；批准来源、差异覆盖、测试与下游消费仍须实际核验。
- 评审证据脚本核验差异重建、目的覆盖和授权登记条件，不运行测试或判断改动是否合理；目的覆盖检查尚未接入 `complete` 门禁。
- 认领互斥只覆盖同一控制文件内的任务操作。续接原 owner、返工或通过其他工具写入时，仍须由协调者核实旧 writer 已停止。

## 使用文档

| 文档 | 用途 |
|---|---|
| [入口 Skill](skills/agent-delivery-kit/SKILL.md) / [完整交付流程](skills/delivery-flow/SKILL.md) | 初始化、启动、续接及协调 |
| [需求分析](skills/requirement-analysis/SKILL.md) / [技术设计](skills/technical-design/SKILL.md) | 整理需求、制作原型、核查实现及形成方案 |
| [仓库准备](skills/repository-preparation/SKILL.md) / [控制准备](skills/delivery-flow/references/control_preparation.md) | 固定基线、隔离 worktree、任务与里程碑规划 |
| [任务执行](skills/task-execution/SKILL.md) / [调用模板](skills/task-execution/assets/task_input_template.md) | 编码、验证、交审及固定交接 |
| [任务评审](skills/task-review/SKILL.md) / [集成验收](skills/integration-validation/SKILL.md) | 差异评审、功能验收和缺陷复验 |
| [验证规则](skills/_shared/references/validation.md) / [证据工具](skills/_shared/references/evidence_freezing.md) | 运行条件、证据冻结、结果复用和目的覆盖 |
| [恢复与返工](skills/delivery-flow/references/recovery_and_corrections.md) / [交付收尾](skills/delivery-flow/references/delivery_closeout.md) | 中断续接、修复交付、报告与归档 |
| [CLI 参考](docs/cli.md) | 命令、状态字段、程序检查和退出码 |
| [整体交付状态机](docs/delivery-state-machine.md) | 整体阶段、合法跳转、进入条件和写入行为 |

模板与扩展规则从对应 Skill 的相对链接进入，按当前阶段读取。维护工具包自身的代码、Skills 或文档时，遵循根目录 [AGENTS.md](AGENTS.md)。

## 工作原理

Skills 指导 Agent 执行各阶段，模板组织输入和产出，`coordctl` 保存任务事实并检查可核验的状态条件：

| 组件 | 职责 |
|---|---|
| 协调 Agent | 维护整体交付记录，组织用户确认、任务分派和结果接手 |
| 阶段执行者 | 在分配范围内整理文档、编码、评审或验收，并返回证据 |
| `coordctl` | 管理任务认领、依赖、完成和决策日志，提供整体状态查询及加锁更新入口 |

[`review_evidence.py`](skills/_shared/scripts/review_evidence.py) 从同一候选重建累计与增量差异；[`review_scope.py`](skills/_shared/scripts/review_scope.py) 检查累计或增量的变更块目的覆盖及需求外授权关联。[交接产物增量检查](skills/_shared/references/artifact_management.md#增量检查)用于发现本轮新增材料和必需证据缺口。工具帮助执行者定位遗漏，实际业务判断和批准仍由相应执行者及用户完成。

你通常通过对话使用工具包，无需手写任务图或逐条运行状态命令。需要查看或接入自动化时，再查 [CLI 参考](docs/cli.md)。

### 任务与交接示例

以虚构的 Item v1 契约为例：`api` 先发布稳定的 `id` 和 `name` 字段，`sdk` 再按该固定契约适配公开类型。SDK 任务依赖 API 任务。

![API 与 SDK 交接示例：上游 complete 保存修订、验证与交接记录；协调者同步当前修订后，下游核对证据和当前修订，再认领实施。](docs/assets/task-handoff.svg)

`api` 完成实现、验证和评审，获授权提交后核验固定交接并执行 `complete`。协调者核实结果、同步当前交付修订，再分派 `sdk`；SDK 执行者核对当前版本及交接证据，成功认领后继续。上游修复时保留原完成记录，当前修订和修复证据另行维护。

<details>
<summary>查看 version 1 任务图和完成记录示例</summary>

任务 ID 使用仓库别名，路径需替换为实际授权 worktree；示例不代表需求、方案或提交已经获批。

```json
{
  "version": 1,
  "name": "item-contract",
  "tasks": [
    {
      "id": "api",
      "repo": "/absolute/path/to/requirement/repos/api",
      "title": "api：发布 Item v1 契约",
      "objective": "定义稳定的 id 和 name JSON 字段",
      "acceptance": ["契约测试通过，JSON 字段名保持稳定"],
      "handoff_requirements": ["固定提交、契约版本及获取方式"],
      "depends_on": [],
      "status": "pending"
    },
    {
      "id": "sdk",
      "repo": "/absolute/path/to/requirement/repos/sdk",
      "title": "sdk：适配 Item 类型",
      "objective": "按 api 的固定契约版本实现公开类型",
      "acceptance": ["SDK 序列化与上游契约一致"],
      "handoff_requirements": ["固定提交、验证结果及下游使用说明"],
      "depends_on": ["api"],
      "status": "pending"
    }
  ]
}
```

在整体交付允许调度且没有其他阻塞时，初始 `status.ready` 只有 `api`。它完成后，CLI 保存的任务字段片段如下，尖括号内容需替换为真实值：

```json
{
  "id": "api",
  "status": "completed",
  "owner": "api-agent",
  "result": {
    "commit": "<首次完成时的完整 Git SHA>",
    "validation": ["<实际运行的契约测试及结果>"],
    "handoff": "<Item v1 的固定依赖版本、获取方式及验证证据>"
  }
}
```

`context --task sdk` 返回任务边界及 API 的原完成证据；当前交付修订及有效修复另行核对。

`ready` 是查询结果，任务仍为 `pending`；实际认领以 `claim` 的写入检查为准。任务和决策的写入参数见 [CLI 参考](docs/cli.md)。Git commit 本身不解锁依赖，必须成功执行 `complete`；活跃任务状态通过 CLI 修改，不能直接套用示例编辑控制文件。

</details>

## 开发与共创

### 构建并试运行 CLI

克隆仓库后，在项目根目录执行：

```bash
CLI_DIR="$(mktemp -d "${TMPDIR:-/tmp}/agent-delivery-kit-cli.XXXXXX")" &&
go -C coordctl build -o "$CLI_DIR/coordctl" . &&
printf '%s\n' '{"version":1,"name":"smoke-test","tasks":[]}' > "$CLI_DIR/smoke-job.json" &&
"$CLI_DIR/coordctl" summary --job "$CLI_DIR/smoke-job.json"
```

空任务图的输出为：

```json
{
  "counts": {},
  "ready": []
}
```

构建使用 Go 默认缓存；需要指定缓存位置时，在当前会话设置 `GOCACHE` 为可写的绝对路径。已有配置直接沿用，同一交付的后续构建使用相同配置，不要求创建固定名称或位置的缓存目录。

这一步只检查 CLI 是否可运行。试运行二进制和空任务图位于 `$CLI_DIR`，用完可删除该临时目录；正式交付使用需求独立的控制目录和二进制。命令、控制文件字段和退出码见 [CLI 文档](docs/cli.md)。

Go 代码改动的交接检查见 [AGENTS.md 的测试要求](AGENTS.md#测试)。脚本回归使用 Python 3.9+ 和 Git 2.33+。共享脚本另需 Go，用于验证现有 CLI 的授权结果：

```bash
python3 -B -m unittest discover -s skills/_shared/scripts
python3 -B -m unittest discover -s skills/technical-design/scripts
```

### 项目进展

当前已具备本地需求交付所需的流程、模板、CLI 和评审证据工具，已有真实跨仓库交付验证。

| 范围 | 当前完成情况 |
|---|---|
| 需求交付流程 | 需求与方案确认、仓库准备、任务执行、分批评审、跨仓库交接和本地集成验收已有实际使用验证 |
| 全新环境使用 | 不配置自定义 Agent、不安装外部 Skills，使用通用执行者完成交付已验证 |
| 产物管理 | 材料准入、证据保留与复用、临时资源处理约定已在实际执行中验证 |
| CLI 与自动化回归 | version 1 的任务操作、整体状态查询和带版本核对的整体记录写入已实现，测试覆盖依赖门禁、当前修订核验及并发认领 |
| 评审证据工具 | 累计与增量差异重建、变更块目的覆盖、验证结果分类和需求外授权关联已实现，并有脚本回归覆盖 |

CLI 独立进程回归覆盖完成重放、决策去重、非法跳过和并发认领。后续按实际交付缺口和验证证据完善流程，范围保持为本地交付工具包。

### 反馈与贡献

使用本工具包实现业务需求时发现的共性问题和发生次数记录在 [PROBLEMS.md](PROBLEMS.md)，供后续分析高频问题。

欢迎通过仓库 Issues 提交使用问题、缺陷和真实复用反馈，通过 Pull Request 提交改进。问题报告请包含工具链、复现步骤、预期与实际结果，并使用可公开的虚构任务数据。

贡献前阅读 [AGENTS.md](AGENTS.md)。当前优先处理正确性、兼容性、已有行为的测试和使用文档改进；功能扩展需有实际使用依据。

## 许可证

采用 [MIT License](LICENSE)。
