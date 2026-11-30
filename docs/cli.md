# coordctl CLI

`coordctl` 管理 version 1 `project.json` 中的任务认领、依赖、完成证据、上下文和设计偏离记录。`status` 还能只读汇总整体交付。构建与试运行见 [README 的构建说明](../README.md#构建并试运行-cli)，实际交付准备见 [delivery-flow](../skills/delivery-flow/SKILL.md)。

## 使用已有控制目录

以下命令在需求的控制目录已准备完成后使用。将路径替换为实际值：

```bash
CONTROL_DIR=/absolute/path/to/requirement/control
COORD="$CONTROL_DIR/bin/coordctl"
PROJECT="$CONTROL_DIR/project.json"
```

`KIT_DIR` 在流程中表示工具包的绝对路径。需求与方案、整体记录和控制材料的位置由交付流程定义。任务命令读取指定的控制文件；只有 `status` 读取 `delivery.json`，仍不解析 Markdown 正文。恢复已有需求时沿用其入口和二进制；需要 `status` 时，也可用新版 CLI 单独读取旧记录。

## 命令

### status：检查整体交付和恢复位置

```bash
coordctl status --delivery /path/to/delivery.json
coordctl status --delivery /path/to/delivery.json --project /path/to/legacy/project.json
```

优先读取显式的 `--project`，其次按 `delivery.json` 的 `control.project`、`control.directory` 或默认的 `control/project.json` 查找任务图。记录里的相对路径以 `delivery.json` 所在目录为准。尚未生成任务图的交付仍可查看阶段、阻塞和待评审文档。

命令输出 JSON：

| 字段 | 用途 |
|---|---|
| `stage`、`resume_stage` | 整体阶段和已记录的恢复阶段 |
| `blockers`、`pending_documents`、`pending_decisions` | 未解除的阻塞、待评审/确认的文档，以及缺少可用批准记录的决策 |
| `graph_issues` | 任务图缺失、v1 格式不符、身份不匹配、重复 ID、悬空或循环依赖、非绝对 worktree 路径等问题。有问题时不给出可认领任务 |
| `tasks`、`ready` | 当前任务、owner、前置依赖和阻塞原因；仅在允许调度的阶段列出无已知阻塞的 `pending` 任务 |
| `revisions` | 按已完成任务列出 `original_commit`（首次完成）、`delivery_commit`（当前记录）、`consume_commit`（本地核验后可选用的提交）、来源和 `next_action` |

如果只缺当前指针、历史结果唯一且本地 Git 可核验，`status` 给出历史结果及 `record_delivery_commit` 提示，无需重放 `complete`。如果已有相关修复而指针、修复包含关系或评审/验证/批准记录不齐，就不给出 `consume_commit`，只提示补齐，不从 HEAD 猜测，也不回退到历史结果。

`status` 不创建锁、不修改文件、不从远端获取对象。成功读取并返回诊断时退出码为 `0`，因此自动化应检查 `graph_issues`、`blocked_by` 和 `next_action`；无法读取或解析记录时退出码为 `1`。这是查询时的视图，不能替代实际 `claim`、批准真实性核验或下游依赖解析验证。

### summary：查看状态

```bash
"$COORD" summary --project "$PROJECT"
```

返回 JSON：`counts` 按实际任务状态计数，`ready` 列出依赖均已 `completed` 或 `skipped`、且 worktree 未被其他任务认领的 `pending` 任务。没有可开始任务时，`ready` 为 `[]`。它是查询时的快照，实际能否开始以 `claim` 为准。输出不包含文档评审状态或待审批决策汇总。

### context：读取任务与上游交接

```bash
"$COORD" context --project "$PROJECT" --task T1
```

返回 JSON：`task` 包含任务目标、仓库、验收与交接要求，`dependencies` 包含直接上游任务及其已保存的完成结果。它不自动纳入后续修复；当前修订和有效批准按 [恢复约定](../skills/delivery-flow/references/recovery-and-corrections.md) 读取。

### claim：认领任务

```bash
"$COORD" claim --project "$PROJECT" --task T1 --owner api-agent
```

任务必须为 `pending`，且全部依赖已 `completed` 或 `skipped`。成功后状态为 `claimed`，`owner` 保存认领者标识。同一任务的并发认领只有一个成功；同一控制文件内，指向同一实际 worktree 的不同任务也不能同时被认领，包括通过符号链接访问该目录。重复认领已 `claimed` 的任务会失败，不能用于恢复；续接前仍须核实原 writer 已停止。

### complete：保存完成证据

```bash
"$COORD" complete \
  --project "$PROJECT" --task T1 --owner api-agent \
  --commit "<已验收的完整 Git SHA>" \
  --validation "<实际运行的验证及结果>" \
  --handoff "<固定依赖版本、获取方式及下游说明>"
```

任务必须为 `claimed`，`owner` 必须与记录中的认领者一致。`commit`、`validation` 和 `handoff` 均为必填；成功后状态为 `completed`，证据保存到 `result`。同一 owner 使用完全相同的证据重试时，命令成功且不改写记录；提交、验证或交接内容不同则报冲突，原结果保留。`--validation` 接收一个字符串，保存为含该字符串的数组。

CLI 检查证据字段非空，不检查 Git 修订是否存在、测试是否真实运行或提交是否获批。实际差异评审、验证与授权由 [delivery-review](../skills/delivery-review/SKILL.md) 和交付流程落实。仅有 Git commit 不解锁依赖，成功执行 `complete` 后下游才可认领。

### decide：记录设计偏离

```bash
"$COORD" decide \
  --project "$PROJECT" --id D1 --task T2 \
  --original "原计划直接引用上游仓库" \
  --problem "会导致两个仓库的发布周期耦合" \
  --choice "改用本地 DTO，并通过契约测试保护" \
  --needs-approval
```

除 `--needs-approval` 外，上述参数均为必填。决策追加到 `project.json` 同目录的 `decisions.jsonl`，每行一个 JSON 对象，包含 `id`、`task_id`、`original`、`problem`、`choice` 和 `needs_approval`。

相同 ID 和内容重试时成功但不追加记录；相同 ID、不同内容报冲突并保留原日志。如果既有日志有无法解析的行，命令报错并指出行号。

`--needs-approval` 默认为 false，只记录人工审批要求，不会阻止后续命令执行。真实确认及方案同步按 [delivery-flow](../skills/delivery-flow/SKILL.md#8-处理设计偏离阻塞与返工) 执行。

### skip：跳过无需实施的条件任务

仅对实际任务图中无需实施的条件任务使用，将任务 ID 替换为真实值：

```bash
"$COORD" skip \
  --project "$PROJECT" --task "<条件任务 ID>" \
  --reason "现有公开类型已兼容新契约，无需修改"
```

任务必须为 `pending`，`reason` 必填。成功后状态为 `skipped`，理由保存到 `resolution`；下游依赖检查将该任务视为已满足。CLI 不判断跳过理由和下游产物是否充分，这项核查由协调者负责。

## 控制文件字段

[空任务模板](../templates/project.template.json) 和 [两任务示例](../README.md#任务与交接示例) 展示了 version 1 格式。初始化任务图按确认方案生成；运行后通过 CLI 修改任务状态。

| 项目字段 | 含义 |
|---|---|
| `version` | 当前格式为 `1` |
| `name` | 需求名称 |
| `tasks` | 任务数组 |

| 任务字段 | 含义 |
|---|---|
| `id` | 稳定、唯一的任务编号 |
| `repo` | 本任务唯一授权 worktree 的绝对路径 |
| `title` / `objective` | 任务名称与目标边界 |
| `acceptance` | 验收要求的字符串数组 |
| `handoff_requirements` | 下游交接要求的字符串数组 |
| `depends_on` | 直接前置任务 ID 数组 |
| `status` | `pending`、`claimed`、`completed` 或 `skipped` |
| `owner` | 认领者标识，由 `claim` 保存 |
| `result` | 完成证据，由 `complete` 保存 |
| `resolution` | 跳过理由，由 `skip` 保存 |

`result` 包含 `commit` 字符串、`validation` 字符串数组和 `handoff` 字符串。初始化时用 `status` 检查任务图结构；路径是否属于授权范围仍由协调者核对。

整体阶段、文档确认和当前交付修订保存在协调者维护的 `delivery.json` 中，不属于 CLI 任务格式。`status` 只读这些记录，现有需求的材料位置及版本 1 用法保持有效，无需迁移状态。

## 输出与退出码

`status`、`summary` 和 `context` 成功时向标准输出写入 JSON；其余命令成功时输出操作结果文本。错误写入标准错误。

| 退出码 | 含义 |
|---|---|
| `0` | 命令成功 |
| `1` | 读写、任务、依赖、所有者或 JSON 输出等操作失败 |
| `2` | 命令不存在、参数解析失败或必填参数缺失 |

CLI 不自动重试。中断、部分成功、已认领任务和已完成任务的修复按 [恢复与返工](../skills/delivery-flow/references/recovery-and-corrections.md) 核对实际状态后续接。同一控制目录的所有写入者应使用同一版本的 `coordctl`；现有需求的旧二进制不会自动获得这些保护。
