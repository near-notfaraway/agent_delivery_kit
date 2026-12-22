---
name: delivery-flow
description: Internal Agent Delivery Kit workflow for coordinating requirement stages, worktrees and task handoffs with coordctl. Read after agent-delivery-kit routes a request here, or when this workflow is explicitly requested. Exclude isolated code edits, generic reviews and Kit maintenance.
---

# 完整交付流程

由通用 mainAgent 承担协调职责，维护整体交付记录，按依赖组织执行者并核验交付证据。CLI 管理任务持久状态，Agent 的启动与运行由宿主提供。

## 1. 确认本次请求与执行边界

- 遵守宿主及实际读写位置的适用指令，读取需求目录及目标仓库各自的 `AGENTS.md`（如有）。工具包根目录的开发规则仅用于工具包自身维护。
- 定位工具包绝对路径 `KIT_DIR`，按第 2 节区分新建、续接和仅收尾。
- 执行时读取当前阶段 Skill 和对应动作指定的小节，无需注册这些阶段 Skill 或预读后续阶段。缺失时先定向查找，仍找不到只阻塞受影响步骤。

用户要求完整交付时，方案确认后继续已授权的准备和开发，不因阶段 Skill 的职责终点重复请求相同授权。仅分析或设计不自动扩展为开发；Git commit、push、PR、合并、部署及对外发送分别核对实际授权。

## 2. 定位交付入口并判定新建或恢复

从用户输入和现有材料提取需求名、所有开发仓库共用的分支名，以及用户指定的保存位置。只询问影响当前阶段的必要信息，未明确的分支和执行配置可以留到执行准备阶段；用户未指定位置时直接使用默认目录，不额外请求位置确认。

定义：

- `WORKSPACES_ROOT`：默认 `$KIT_DIR/workspaces`；用户指定其他根目录时沿用。
- `DELIVERY_DIR`：默认 `$WORKSPACES_ROOT/<需求名>`；用户直接指定需求目录时使用该目录，不重复追加需求名。
- `CONTROL_DIR`：`$DELIVERY_DIR/control`，只在方案确认后创建。

真实需求默认保存在本项目的 `workspaces/`，确认根 `.gitignore` 包含 `/workspaces/`。不要强制暂存该目录或把其中的私有材料复制到公开跟踪文件。Git 可用时检查忽略规则及是否已有被跟踪内容；忽略规则不会移除已有跟踪。恢复已有需求时沿用记录的位置，不因默认值变化自动迁移。

按[产物路径规则](../_shared/references/artifact_management.md#1-创建前先分类)校验需求名及实际目录位置；需要改名时先对齐实际名称，不静默替换。使用 `git check-ref-format --branch` 校验分支名。所有路径、变量都要正确引用。

先检查指定或默认 `DELIVERY_DIR`，再核对该入口的 `delivery.json`、人工评审文档及真实确认依据：

| 实际情况 | 处理与阶段依据 |
|---|---|
| 无已核实的同一交付记录，入口不存在或只有来源、参考文件 | 新建，从 `init` → `analyzing_requirement` 开始，保留已有材料 |
| 当前入口有匹配的 `delivery.json`、文档和确认依据 | 恢复同一交付，从第 3 节核实的续接位置继续 |
| 当前入口有本次需求/方案正文，但缺少 delivery.json 或确认依据 | 核实确为当前交付材料；缺少 delivery.json 时由协调者初始化整体记录，再按第 3 节核实续接位置；没有真实确认时恢复到首个未确认阶段，不能因文件存在而跳过评审 |
| 用户明确续接指定旧交付，或已有本次交付记录明确指向旧位置 | 沿原入口恢复；材料找不到或无法核验时保留缺口 |
| 用户指定已完成需求，只要求补全交付报告、归档或清理 | 核对原入口、完成依据及本次清理范围，直接进入第 10 节；不初始化控制、重建 worktree 或恢复任务调度 |
| 用户明确将某份旧文档作为本次基线 | 核对确切原文及版本，记录本次采用范围；只有明确覆盖该整稿的真实确认才可沿用批准 |

记忆、未指定续接的同名历史交付、外部方案、已有分支和参考任务图只用来定位或提供输入，不自动带入批准、任务图、owner、`result` 或发布授权。开发意图也不等于批准当前需求和方案。

确认为新建后，检查父目录和目标位置，有冲突时不覆盖。以 [delivery_template.json](assets/delivery_template.json) 为基础填写真实名称、绝对路径、已明确的分支、时间和授权依据，初始 `status` 为 `init`，以 `--expected-sha256 absent` 创建 `delivery.json`。此时尚无需求独立 CLI，直接使用 [CLI 文档中的源码调用方式](../../docs/cli.md#delivery-update统一写入整体记录)。新需求的文档版本按各模板起步。

新需求的整体记录创建成功后，将 [AGENTS_template.md](assets/AGENTS_template.md) 原样复制为需求根目录的 `AGENTS.md`，在委派阶段 Agent 前完成。模板只定义通用规则，不填写具体分支、版本、进度或授权。恢复开发时只补缺失文件，已有常规文件直接读取并保留；符号链接或其他类型按路径冲突处理。仅归档或清理旧需求时不补文件，不覆盖业务仓库自身的指令。

```bash
if [ -e "$DELIVERY_DIR/AGENTS.md" ] || [ -L "$DELIVERY_DIR/AGENTS.md" ]; then
  test -f "$DELIVERY_DIR/AGENTS.md" && test ! -L "$DELIVERY_DIR/AGENTS.md"
else
  cp "$KIT_DIR/skills/delivery-flow/assets/AGENTS_template.md" "$DELIVERY_DIR/AGENTS.md"
fi
```

新复制的文件检查退出码和模板内容一致性；已有文件核对适用范围，不要求与模板一致。复制失败时保留已建记录，按第 3 节恢复。

创建材料时，mainAgent 按[产物分类](../_shared/references/artifact_management.md#1-创建前先分类)核对本阶段对应类别。

## 3. 管理状态与确认依据

按[状态与确认依据](references/delivery_records.md#状态与确认依据)核实需求身份、当前阶段、等待事项和实际阻塞，恢复执行阶段时对照控制记录核实任务状态。核对文档、同步结果或接入旧记录时查[文档状态与版本](references/delivery_records.md#文档状态与版本)：沿用覆盖同一版本和范围的真实确认，正文变化由所属阶段判断受影响的确认。通过 `coordctl delivery-update` 按[字段与写入](references/delivery_records.md#字段与写入)登记实际事实；仅查询时先核验已有记录，旧字段和缺失记录按对应兼容路径处理。

基线变更可以显式退回需求或方案阶段，保留历史及受影响确认记录，不静默回退或跳过门禁。

中断可能已留下副作用时，按[部分成功后的恢复](references/recovery_and_corrections.md#3-部分成功后的恢复)核对实际结果，只补未完成步骤。等待用户确认或缺少前置时，仅暂停受影响范围，保存现有证据及恢复条件，并继续推进已有授权且前置齐备的独立工作。需要用户接手或决定时，一次说明已确认的事项、已备妥的输入、现在需要谁做什么，以及收到结果后由谁继续。不轮询等待。

选择或委派执行者时，mainAgent 读[选择执行者](references/agent_delegation.md#1-选择执行者)的父节正文及当前工作对应行，只有需要替代路径或用户要求配置专业角色时才读相应子节。准备调用时按[调用输入](references/agent_delegation.md#2-提供完整调用输入)定位本次阶段的输入约定，并按[写入分配](references/agent_delegation.md#3-保持写入与状态边界)指定执行者与资源；收到结果后再按[接手与反馈](references/agent_delegation.md#4-返回结果与反馈)核对材料。受委派者进入分配的阶段，按该阶段的执行步骤和读取要求工作。

## 4. 需求分析与技术评审

1. 进入 `analyzing_requirement`，安排执行 [requirement-analysis](../requirement-analysis/SKILL.md)。
2. 需求稿就绪且尚未整稿确认时进入 `awaiting_requirement_review`；实际整稿确认后同步 `delivery.json` 并进入 `requirement_confirmed`。
3. 进入 `designing`，安排执行 [technical-design](../technical-design/SKILL.md)。设计发现需求变化时，先安排需求分析修订并取得受影响确认，再恢复相关设计。
4. 技术方案完全就绪后，将方案交用户并进入 `awaiting_design_review`；实际整稿确认后同步为 `design_confirmed`，继续已授权的仓库准备。

返回材料涉及来源时，按[来源维护与交接](../_shared/references/artifact_management.md#来源维护与交接)核验来源交接。

## 5. 调用仓库准备

核对需求和方案均有对应版本的真实确认，且已同步到 `design_confirmed`，才进入 `preparing_repos`，调用 [repository-preparation](../repository-preparation/SKILL.md)。未确认时只做只读核查。

按[仓库记录字段](references/delivery_records.md#字段与写入)同步 `delivery.json.repositories`。全部获准修改的仓库通过 worktree 核验才进入 `repos_ready`；执行环境缺口单独记录，限制依赖该环境的工作。

## 6. 构造 coordctl 控制文件

从 `repos_ready` 进入 `preparing_control`，执行[控制文件初始化](references/control_preparation.md)，登记实际入口。初始化完成、任务图覆盖方案且诊断通过后进入 `control_ready`。

续接已初始化的交付时沿用核实过的控制材料；只有初始化尚未完成才读取参考中的缺项步骤，按第 3 节恢复。

## 7. 调度多个仓库 Agent

1. **分派或续接。** 从 `control_ready` 进入 `developing`。新任务以 `summary.ready` 为候选，对照确认方案、有效决定和实际前置；续接时沿用原任务及持久 owner。调用 [task-execution](../task-execution/SKILL.md)，在 `delivery.json.agents` 登记真实会话与 owner。需细化里程碑时按[规划规则](references/control_preparation.md#1-核定任务与里程碑)核定并写回 `control/execution.md`。
2. **交审与技术复核。** 本轮实现和验证就绪后，安排 [task-review](../task-review/SKILL.md)。评审发现实现缺陷时交当前 writer 修复并由评审者复核；前提或契约有变化时先走第 8 节。有失败、缺检或例外时按[例外规则](../_shared/references/validation.md#4-检查失败和例外)判断受影响范围是否可交接。
3. **取得真实确认并决定放行。** 每轮就绪即交审，沿用用户指定批次。将覆盖本轮冻结候选的真实批准按稳定 ID、范围和证据记入 Review 和 `delivery.json`。通过的中间里程碑只放行该任务下一轮；尚未通过只安排本轮修复或补验。待 Review 或提交授权时按第 3 节留存续接点。
4. **放行提交与交接。** 核实全部里程碑仍有有效通过依据、累计差异经过最终评审、必需提交前检查已满足，并有覆盖实际冻结差异的提交授权；再按[写入分配](references/agent_delegation.md#3-保持写入与状态边界)安排授权提交与完成交接。中间里程碑通过本身不授权提交或完成任务；已有中途提交授权时按其范围办理，最终交接另核验。固定交接确需上游推送时，按[推送规则的依赖交接用途](references/repository_push.md)核查并安排；已完成任务的修复走第 8 节。
5. **核实任务完成并调度下游。** 核验实际 `complete` 已生效，Git、最终 Review、验证和可消费 handoff 对得上；按[当前交付修订](references/recovery_and_corrections.md#1-历史任务与当前交付)同步 `delivery_commit` 及证据入口，再立即重读 `summary` 分派依赖已满足的任务。提交、Agent 返回或单独的技术通过都不代表任务完成；结果不一致或同步中断按第 3 节只补缺项，相关下游等实际修订与证据可消费后再调度。

## 8. 处理设计偏离、阻塞与返工

执行中发现方案偏离，先通过 CLI 记录：

```bash
"$COORD" decide --project "$PROJECT" --id "$DECISION_ID" --task "$TASK_ID" \
  --original "$ORIGINAL" --problem "$PROBLEM" --choice "$CHOICE" --needs-approval
```

确实无需审批的局部实现选择可省略 `--needs-approval`，仍记录依据。影响需求、跨仓库契约、兼容、权限或发布方式的变化必须暂停受影响任务并取得确认；独立任务可继续。CLI 按[决策门禁](../../docs/cli.md#decide记录设计偏离)阻止相关认领、首次完成和跳过；实际写入暂停、批准来源与范围仍由协调者核验。

实际审批写入 Review 和 `delivery.json.approvals`，引用决策 ID；不改写历史 `decisions.jsonl`。确认后安排所属阶段 writer 修改受影响正文，协调者更新相应执行说明。

用户纠正或新证据推翻前提时，mainAgent 在派修前先重新判断相关改动是否仍有必要，再核查当前及累计差异中使用同一前提的设计、委派、代码、断言、评审结论和下游依赖。一次交代保留、撤销或修正的范围及依据，撤回失效结论，只补验受影响部分；不要只修反馈点名的位置。复核时确认依赖该前提的内容均已处理，再集中同步所属材料。

需要修改活跃任务图时先停止受影响调度，保留控制文件副本，核对无并发写入。已确认范围只需新增任务时，核实仓库登记后使用 [task-add](../../docs/cli.md#task-add新增任务)，再按正常流程认领。其他计划编辑或迁移仍须记录所需变更并请求独立维护方案，不直接手改活跃状态，也不让用户手工编辑控制文件。

条件任务确实不需要实施时，协调者核对范围与下游所需证据，再运行：

```bash
"$COORD" skip --project "$PROJECT" --delivery "$DELIVERY" --task "$TASK_ID" --reason "$REASON"
```

流程中仅对仍为 `pending`、未执行且判断依据充分的条件任务使用 `skip`，不能借此结束失败、遗漏或仍有人执行的任务。CLI 将 skipped 依赖视为满足，必须确认下游不依赖被跳过任务的实际产物；本流程约束不代表 CLI 已强制全部条件。

修复未完成任务时续接本轮 writer 和评审。若原任务已完成，按[已完成任务的修复](references/recovery_and_corrections.md#2-已完成任务的修复)安排本轮修复及受影响下游，修复交付后回到第 9 节复验。

## 9. 整体验收与交付

1. **确定本轮范围。** 单仓、多仓均执行 [integration-validation](../integration-validation/SKILL.md)。相关固定输入和前置就绪后可先做局部联调；全部任务实际 `completed` 或有充分依据地 `skipped` 后进入 `verifying`，安排完整确认范围的最终验收。
2. **安排方案与执行。** 收取验收方案，沿用或确认 `local` 或 `deployed` 路径及执行方式，再按实际授权安排启动、测试写入、前置推送或部署。部署路径先明确操作者和发布方式；若由用户从远端分支自行部署，先完成获授权的提交、前置推送和远端回读，再把仓库、远端分支及完整 SHA 交给用户。若从已有固定产物部署，则交付经核实的产物标识及来源。交接时说明部署完成后需提供的运行证据入口；收到后安排验收者核验实际运行版本。环境或测试资源有缺项时，按其所影响的动作处理；仅当缺项决定发布目标或导致部署不可执行时，才需要在部署交接前补齐。
3. **登记结论与安排复验。** 按[提交后的集成验收记录](references/delivery_records.md#提交后的集成验收记录)登记本轮结果。实现缺陷交第 8 节，核实修复修订后安排原失败场景及受影响范围的功能复验。夹具、环境或未定位问题按返回的范围补齐前置或取证；沿用有效的修复或暂停安排。

### 推送与最终完成

实际需要推送时，mainAgent 读[推送规则](references/repository_push.md)的通用条件、适用用途和“共同步骤”，核验授权及远端修订。

按[整体完成条件](references/delivery_records.md#整体完成条件)核验本轮最终交付。

按[交付报告规则](references/delivery_closeout.md#5-同步报告状态与引用)生成或更新 `delivery-report.md`，满足上述门槛后才同步为 `completed`。证据不足或必需联调未做时，区分代码已交付与整体验收待完成，按实际情况保留 `verifying` 或 `blocked`。

## 10. 需求完成后的归档与清理

整体完成时，在同一轮沿原入口启动[交付收尾](references/delivery_closeout.md)，推进归档与清理，不等用户另提清理请求。仅收尾请求按同一入口核对本次范围。开发中的局部清理按[临时资源生命周期](../_shared/references/artifact_management.md#4-临时资源生命周期)处理，沿用当前阶段。
