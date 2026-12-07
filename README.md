# Agent Delivery Kit

组织 AI 编码 Agent 从需求到代码交付，支持跨仓库协作、人工评审和跨会话续接。

一个需求涉及多个仓库时，常常需要反复解释：每个 Agent 改什么、哪个任务可以开始、上游交付了哪个版本、上次评审停在哪里。Agent Delivery Kit 将这些信息保存在本地，让不同 IDE、CLI 或独立会话中的 Agent 按同一份需求和方案继续工作。

![交付流程：需求确认、方案确认、仓库准备、逐任务交付和集成验收。独立任务可并行，有依赖的任务等待上游完成。](docs/assets/delivery-flow.svg)

需求和方案分别确认后，再准备仓库和执行控制材料。各任务按实际范围评审、验证和授权提交；全部任务结束后，进行集成验收并汇总交付结果。

## 适用场景

适合需要协调多个编码 Agent 的技术负责人和工程师，尤其是以下场景：

- 一个需求同时修改 API、SDK 或其他业务仓库，需要明确先后依赖和交付版本。
- 多个 IDE / CLI 会话分别处理不同任务，需要共享边界、进度和评审结果。
- 工作中断或更换 Agent 后，需要从已有记录恢复，保留原任务的认领和交接事实。

项目不绑定模型、IDE 或企业需求系统。Agent 由使用者所在的环境运行，用户参与需求、方案和代码评审，并按实际范围授权提交及发布。

## 核心能力

| 能力 | 解决的问题 |
|---|---|
| 需求、方案与逐项评审 | 用固定文档保留交付范围、确认依据和评审结果，减少反复传递上下文 |
| 任务认领与依赖检查 | 核验依赖状态、当前消费修订和待批准决策，同一控制文件内一个 worktree 同时只允许一个任务被认领 |
| 跨仓库交接 | 保存上游的固定修订、验证结果和使用说明，让下游按确切版本继续 |
| 跨会话续接 | 本地文件保留任务状态和设计偏离；新的会话核对记录后，可继续原任务 |
| 整体状态查询与记录写入 | `status` 汇总阶段、任务图问题和恢复建议；`delivery-update` 加锁并核对记录版本，避免覆盖并发更新 |

## 运行要求

- **CLI**：Go 1.23 或兼容工具链，支持 Unix `flock` 的系统，以及可读写的共享本地文件系统。Windows 尚未验证。
- **交付流程**：能阅读 Markdown、读写授权文件和执行命令的编码 Agent，以及参与评审和确认的用户。
- **业务仓库**：Git、对应语言工具链、可获取的依赖和任务所需的隔离验证环境。

项目 Skills 保存在 `skills/`，由 Agent 直接读取。无需安装外部 Skills 或自定义 Agent；可使用通用子 Agent、独立会话，也可由一个执行者按依赖顺序串行处理。`agents/` 中的专业角色 prompt 是可选增强项，具体配置见 [Agent 委派与可选角色配置](skills/delivery-flow/references/agent-delegation.md)。

## 快速开始

### 1. 安装入口 Skill

以下方式任选一种，只安装 [agent-delivery-kit 入口 Skill](skills/agent-delivery-kit/SKILL.md)。完整工具包在首次初始化时获取，也可以复用现有检出。

#### 用 `npx skills` 安装

推荐全局安装，安装后可在支持该安装位置的 Agent 中跨项目使用。需要 Node.js 22.20 或更新版本。

```bash
npx skills add near-notfaraway/agent_delivery_kit --skill agent-delivery-kit -g
```

#### 让 Agent 安装

> 请从 `https://github.com/near-notfaraway/agent_delivery_kit` 全局安装 `agent-delivery-kit` Skill。

#### 按 Agent 的方式手动安装

在 Agent 的 Skill 管理界面导入 `skills/agent-delivery-kit/SKILL.md`，或按其文档将 `skills/agent-delivery-kit/` 复制到它识别的 Skill 目录。

### 2. 让 Skill 初始化

按你的 Agent 支持的方式选择 `agent-delivery-kit`，或在对话中直接点名：

> 用 `agent-delivery-kit` Skill 初始化。

Skill 会复用有效的本地检出；没有可复用检出时，将完整工具包检出到 `~/.local/share/agent-delivery-kit`，再编译并试运行 `coordctl`。如果已有本地检出，可以在初始化时指定目录。默认使用通用 Agent；想配置需求设计、评审或验收 Agent 时，在同一轮告诉它。初始化核验工具包和 CLI，需求材料在新需求启动时创建。

`delivery-flow` 和各阶段 Skills 由 Agent 从工具包中按需读取，无需另行安装。只需要某个阶段时，直接读取同一检出中的对应 `SKILL.md`，提供该阶段的输入和授权即可；独立整理需求或方案不会自动启动开发。`skills/_shared/` 是跨阶段参考资料，按当前角色和动作读取相关小节。

### 3. 启动或续接需求

使用同一个入口，发出本次请求即可：

> 用 `agent-delivery-kit` Skill 交付新需求。原始需求：……。涉及仓库：……。

> 用 `agent-delivery-kit` Skill 继续处理需求，需求目录 `/absolute/path/to/requirement-directory`。这次继续：……。

新需求初始化时会原样复制[通用 AGENTS 模板](skills/delivery-flow/assets/AGENTS.template.md)到需求根目录，供所有执行者读取。恢复开发只补缺失文件，保留已有需求指令和业务仓库自身的规则；具体状态与授权仍从交付记录读取。

续接时核对当前入口的记录、有效确认、Git 和 CLI 状态，再继续未完成步骤。正常启动或续接复用现有工具包，不自动更新检出或重复初始化。仅维护工具包代码、Skills 或文档时，按根目录 [AGENTS.md](AGENTS.md) 工作，无需启动需求交付流程。

不支持安装 Skill 或临时试用时，可以让 Agent 直接读取 `/absolute/path/to/agent_delivery_kit/skills/agent-delivery-kit/SKILL.md`，再附上初始化、新需求或续接请求。

### 4. 按阶段评审与确认

1. 审阅 `requirement.md`，确认本次范围、业务规则和验收条件。
2. 需求确认后审阅 `design.md`，确认实现方案；协调 Agent 随后在授权范围内准备仓库和执行材料。
3. 开发中按任务和里程碑评审具体差异与验证结果，完成提交前检查，再按实际范围授权提交。
4. 选择在本地运行固定提交，或在部署环境核对运行版本后测试。按确认的[集成验收方案](skills/integration-validation/SKILL.md)逐项验证，修复后复验，最后确认交付结果。推送、PR、合并和部署分别授权。
5. 审阅最终报告，确定需要清理的仓库资源。已完成的旧需求也可直接[归档收尾](skills/delivery-flow/references/delivery-closeout.md)。

## 交付材料

材料默认保存在被 Git 忽略的 `workspaces/<需求名>/`，按阶段生成：

| 材料 | 用途 |
|---|---|
| `AGENTS.md` | 需求级指令入口，引用交付规则；业务仓库自身的指令继续适用 |
| `requirement.md` / `design.md` | 各保留一份最新正文，可分别关联线上文档并在更新时一并同步 |
| `delivery.json` | 协调者通过 `coordctl delivery-update` 维护的整体进度、确认记录和当前交付修订 |
| `control/` | 全部授权仓库就绪后生成的执行说明、任务图及需求独立的 CLI，引用最新确认正文 |
| `reviews/` / `validation/` | 各任务的评审结论、验证结果和必要证据 |
| `repos/` | 各业务仓库的隔离 worktree |
| `delivery-report.md` | 最终交付结果、各仓库修订及下游交接说明 |

恢复已有需求时沿用原材料位置。真实需求材料和本地状态不应提交到工具包的公开仓库。

指定文档 writer 维护唯一正文并完成关联线上文档的同步与回读；协调者核验返回结果，登记版本、确认依据和同步结果。技术方案保存设计与验证计划，开发进度、里程碑批准和实际测试结果写入交付、执行、评审或验证材料。具体见[正文同步规则](skills/_shared/references/document-sync.md)和[整体交付记录](skills/delivery-flow/references/delivery-records.md#文档状态与版本)。归档保留最新需求、方案、最终报告和必要交付证据。

## 使用边界

- 只支持共享本地文件系统上的协调，跨机器协作尚未验证。
- 没有任务租约、心跳、超时回收和自动重试；中断后按 [恢复约定](skills/delivery-flow/references/recovery-and-corrections.md) 继续。
- CLI 不会启动或托管 Agent，也不自动生成文档或落实人工评审、提交及发布授权。
- CLI 在认领、首次完成和跳过时阻止相关待批准决策，认领时核验上游消费修订，首次完成时核验本地提交；批准来源、差异覆盖、测试与下游消费仍须实际核验。
- 认领互斥只覆盖同一控制文件内的任务操作。续接原 owner、返工或通过其他工具写入时，仍须由协调者核实旧 writer 已停止。

## 使用文档

| 文档 | 用途 |
|---|---|
| [agent-delivery-kit](skills/agent-delivery-kit/SKILL.md) | 首次配置、新建、续接或收尾需求的用户入口 |
| [delivery-flow](skills/delivery-flow/SKILL.md) | 工具包内部的交付协调指令，按当前阶段调度、恢复或收尾 |
| [requirement-analysis](skills/requirement-analysis/SKILL.md) / [需求模板](skills/requirement-analysis/assets/requirement_template.md) | 从原始需求和来源材料整理需求稿，返回真实评审状态 |
| [technical-design](skills/technical-design/SKILL.md) / [方案模板](skills/technical-design/assets/design_template.md) | 从已确认需求和仓库事实形成方案、模块契约与验证计划 |
| [repository-preparation](skills/repository-preparation/SKILL.md) | 需求和方案确认后，由协调者核查基线、准备授权 worktree 并保存准备证据 |
| [控制文件初始化](skills/delivery-flow/references/control-preparation.md) / [单仓任务执行](skills/delivery-flow/references/task-execution.md) | 全部授权仓库就绪后构造任务图，按依赖认领、逐里程碑开发和交接 |
| [delivery-review](skills/delivery-review/SKILL.md) / [评审模板](skills/delivery-review/assets/review_template.md) | 对里程碑、整项任务或修复的固定差异核验设计符合度、缺陷和验证证据 |
| [integration-validation](skills/integration-validation/SKILL.md) / [验收模板](skills/integration-validation/assets/integration_template.md) | 依赖就绪后验证固定版本的实际生产者与消费者，返回验收或复验结果 |
| [Agent 委派与可选角色配置](skills/delivery-flow/references/agent-delegation.md) | 执行者职责、调用输入与专业角色配置 |
| [来源材料](skills/_shared/references/source-materials.md) / [文档润色](skills/_shared/references/document-editing.md) / [正文同步](skills/_shared/references/document-sync.md) | 来源收录、文字整理及唯一正文的线上同步与回读 |
| [验证与证据](skills/_shared/references/validation-and-evidence.md) / [产物管理](skills/_shared/references/artifact-management.md) | 验证标准、替代路径与资源管理 |
| [交付收尾](skills/delivery-flow/references/delivery-closeout.md) | 完成依据、材料保留、仓库及过程材料清理、最终报告与归档核验 |
| [CLI 文档](docs/cli.md) | 命令、控制文件字段、输出和退出码 |

## 工作原理

工具包由 Markdown Skills、文档模板和 Go CLI `coordctl` 组成。协调 Agent 按 Skills 整理需求、推进评审并安排任务；`coordctl` 保存任务状态、检查依赖并提供上游交接上下文，同时为整体交付记录提供统一的加锁、版本核对与原子写入入口。

各阶段执行者返回本轮文档、差异或验证证据，由协调者组织确认并决定后续阶段。编码 writer 执行获授权的提交和任务完成交接；评审与验收执行者只写分配的证据和隔离验证资源。完整分工见[委派约定](skills/delivery-flow/references/agent-delegation.md)。

[控制文件模板](templates/project.template.json)提供 version 1 的空任务图，实际任务图按确认方案生成。

### 任务与交接示例

以虚构的 Item v1 契约为例：`api` 先发布稳定的 `id` 和 `name` 字段，`sdk` 再按该固定契约适配公开类型。SDK 任务依赖 API 任务。

![API 与 SDK 交接示例：api-agent 完成上游任务后，通过 complete 保存修订、验证与交接记录；sdk 进入 ready 列表，读取 context 并成功 claim 后实施。](docs/assets/task-handoff.svg)

下面展示 version 1 的任务图。任务 ID 使用仓库别名，路径需替换为实际授权 worktree；示例不代表需求、方案或提交已经获批。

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

初始 `summary` 的 `ready` 列表只有 `api`。API 任务认领、实现、验证、评审并获提交授权后，先提交获批内容并核对提交与评审差异一致，再验证 SDK 能获取并解析该提交对应的固定依赖，最后持真实修订、验证和交接证据执行 `complete`。CLI 保存的任务字段片段如下，尖括号内容需替换为真实值：

```json
{
  "id": "api",
  "status": "completed",
  "owner": "api-agent",
  "result": {
    "commit": "<已验收的完整 Git SHA>",
    "validation": ["<实际运行的契约测试及结果>"],
    "handoff": "<Item v1 的固定依赖版本、获取方式及验证证据>"
  }
}
```

随后重新运行 `summary`，`sdk` 进入 `ready` 列表；`context --task sdk` 返回 SDK 的任务边界及 API 的完成证据。SDK 任务成功 `claim` 后，按上游固定版本继续实施。完整命令见 [CLI 文档](docs/cli.md)。

`summary.ready` 只按任务状态、依赖状态和 worktree 占用计算，任务此时仍为 `pending`；`status.ready` 另包含整体诊断，实际能否认领以 `claim` 的写入检查为准。`claim`、`complete`、`skip` 须传入登记该任务图的 `--delivery`，用法见 CLI 文档。Git commit 本身不解锁依赖，必须成功执行 `complete`；活跃任务状态通过 CLI 修改，不能直接套用示例编辑控制文件。

## 开发与共创

### 构建并试运行 CLI

克隆仓库后，在项目根目录执行：

```bash
CLI_DIR="$(mktemp -d "${TMPDIR:-/tmp}/agent-delivery-kit-cli.XXXXXX")" &&
go build -o "$CLI_DIR/coordctl" ./cmd/coordctl &&
"$CLI_DIR/coordctl" summary --project templates/project.template.json
```

空任务模板的输出为：

```json
{
  "counts": {},
  "ready": []
}
```

构建使用 Go 默认缓存；需要指定缓存位置时，在当前会话设置 `GOCACHE` 为可写的绝对路径。已有配置直接沿用，同一交付的后续构建使用相同配置，不要求创建固定名称或位置的缓存目录。

这一步只检查 CLI 是否可运行。试运行二进制位于 `$CLI_DIR`，用完可删除该临时目录；正式交付使用需求独立的控制目录和二进制。命令、控制文件字段和退出码见 [CLI 文档](docs/cli.md)。

### 项目进展

当前已具备本地需求交付所需的流程、模板和 CLI，并完成真实跨仓库交付验证。

| 范围 | 当前完成情况 |
|---|---|
| 需求交付流程 | 需求与方案确认、仓库准备、任务执行、逐项评审、跨仓库交接和本地集成验收已验证 |
| 全新环境使用 | 不配置自定义 Agent、不安装外部 Skills，使用通用执行者完成交付已验证 |
| 产物管理 | 材料准入、证据保留与复用、临时资源处理约定已在实际执行中验证 |
| CLI 与自动化回归 | version 1 的任务操作、只读整体状态查询和带版本核对的整体记录写入已实现，已有测试覆盖核心行为及并发认领 |

CLI 独立进程回归覆盖完成重放、决策去重、非法跳过和并发认领。后续按实际交付缺口和验证证据完善流程，范围保持为本地交付工具包。

### 反馈与贡献

工具包在实际使用中暴露的共性问题和发生次数记录在 [PROBLEMS.md](PROBLEMS.md)，供后续迭代分析。

欢迎通过仓库 Issues 提交使用问题、缺陷和真实复用反馈，通过 Pull Request 提交改进。问题报告请包含工具链、复现步骤、预期与实际结果，并使用可公开的虚构任务数据。

贡献前阅读 [AGENTS.md](AGENTS.md)。当前优先处理正确性、兼容性、已有行为的测试和使用文档改进；功能扩展需有实际使用依据。

## 许可证

采用 [MIT License](LICENSE)。
