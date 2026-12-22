# coordctl CLI

`coordctl` 管理 version 1 `project.json` 中的任务认领、依赖、完成证据、上下文和设计偏离记录。`status` 只读汇总整体交付，`delivery-update` 为协调者提供统一的整体记录写入入口。构建与试运行见 [README 的构建说明](../README.md#构建并试运行-cli)，实际交付准备见 [delivery-flow](../skills/delivery-flow/SKILL.md)。

## 使用已有控制目录

以下命令在需求的控制目录已准备完成后使用。将路径替换为实际值：

```bash
CONTROL_DIR=/absolute/path/to/requirement/control
COORD="$CONTROL_DIR/bin/coordctl"
PROJECT="$CONTROL_DIR/project.json"
DELIVERY=/absolute/path/to/requirement/delivery.json
```

`KIT_DIR` 在流程中表示工具包的绝对路径。需求与方案、整体记录和控制材料的位置由交付流程定义。任务命令读取指定的控制文件，写入任务状态时还读取整体记录；`status` 与 `delivery-update` 操作 `delivery.json`，均不解析 Markdown 正文。恢复已有需求时沿用其入口和任务二进制；新版 CLI 可单独查询或更新旧整体记录。

`claim`、`complete`、`skip` 必须同时传入 `--delivery` 和 `--project`。整体记录须通过 `control.project`、`control.directory` 或默认位置登记该任务图；文件别名按实际目标核对，不能借用另一份整体记录。旧记录可沿用已有版本及字段，不要求迁移任务图；位置未登记时，由协调者核实后通过 `delivery-update` 补齐。旧二进制不具备以下门禁，切换前停止旧写入者，在安全交接点更新 CLI 和调用参数，不覆盖活跃二进制。

这三个写入入口按“整体记录 → 决策日志 → 任务图”顺序持有目标文件名加 `.lock` 的锁，读取当前记录、核验条件并写入状态。任一检查失败退出 `1`，原记录内容不变；缺少必填参数退出 `2`。`status` 的查询结果不能替代写入时的检查。

## 命令

### delivery-update：统一写入整体记录

```bash
coordctl delivery-update \
  --delivery /path/to/delivery.json \
  --patch /path/to/patch.json \
  --expected-sha256 "<读取快照的 SHA-256>"
```

通用写入使用上述三个必填参数。`--patch` 为 JSON 对象，按 JSON Merge Patch 语义递归合并：未涉及字段保留，`null` 删除字段，数组整体替换；修改数组时必须保留仍有效的历史项及未修改的未知字段。数值精度不因解析而丢失。

按以下顺序保存读取快照、据此核对事实并准备 `/path/to/patch.json`，再从这份快照计算摘要并写入：

```bash
DELIVERY=/path/to/delivery.json
SNAPSHOT="$(mktemp "${TMPDIR:-/tmp}/delivery-read.XXXXXX")" &&
cp "$DELIVERY" "$SNAPSHOT"

# Read SNAPSHOT and prepare the patch before continuing.
EXPECTED_SHA256="$(shasum -a 256 "$SNAPSHOT")" &&
EXPECTED_SHA256="${EXPECTED_SHA256%% *}" &&
coordctl delivery-update \
  --delivery "$DELIVERY" --patch /path/to/patch.json \
  --expected-sha256 "$EXPECTED_SHA256"
rm "$SNAPSHOT"
```

CLI 解析实际目标路径，使目录和文件的符号链接别名共用目标文件名加 `.lock` 的锁，通常为 `delivery.json.lock`。锁覆盖版本核对、读取、合并与同目录临时文件刷新后的原子替换。版本不匹配时退出 `1`，原记录不变；重新读取、合并后再更新，不能用写前重算当前文件摘要的方式绕过冲突。

创建记录时，以填好的交付模板作为补丁，传 `--expected-sha256 absent`。目标已存在时拒绝覆盖；父目录须先存在。损坏的 JSON、非对象补丁或记录、无效摘要和读写失败都返回 `1`，不覆盖原记录。命令不核验批准真实性、不自动推断阶段或追加历史。

#### 方案可行性门禁

门禁核验技术设计阶段的[核查与复核输出结构](../skills/technical-design/references/feasibility_review.md#2-记录结构与一致性)父节正文；输入含 `document_review` 时，还核验其中[等价文档维护](../skills/technical-design/references/feasibility_review.md#等价文档维护)的输出。延期项使用[显式延期与放行](../skills/technical-design/references/feasibility_review.md#4-显式延期与放行)提供的当前版本批准依据。

创建处于 `awaiting_design_review / design_confirmed / preparing_repos / repos_ready / preparing_control / control_ready / developing / awaiting_code_review / releasing / verifying / completed`，或 `blocked` 中以这些阶段为恢复目标的记录时执行完整门禁；进入上述阶段、新登记当前方案确认，以及在这些状态或方案 `awaiting_review / awaiting_confirmation / confirmed` 状态下修改方案字段或核查清单，也会检查。失败退出 `1` 且记录不变。

已有需求按[用户确认结项](../skills/delivery-flow/references/delivery_closeout.md#5-同步报告状态与引用)归档时，迁移到 `completed` 不要求补做方案核查。合并后的记录须清除 `resume_status`、设置有效的 `completed_at` 和 `control.state: archived`，在 `completion` 中填写 `basis: user_confirmed_requirement_complete`、非空的 `evidence` 和 `scope`，并以 `report` 指向需求目录内已落盘的非空报告。该路径不用于初始化、其他阶段推进或同时更新方案与核查清单；`status` 仍可读出历史核查缺口。确认真实性由协调者核验。

新阻塞登记、批准撤销及进入 `blocked` 可先保存事实；同阶段事实维护不视为推进，不要求整体退回设计。恢复执行、正常阶段推进、登记新方案确认仍执行完整门禁；受保护状态中的方案字段或核查清单修改也需通过门禁。

`status.design_check_issues` 保留完整诊断。任务查询及 `claim / complete / skip` 的实际写入按已知方案前置的 `task_ids` 限定关联核查项的影响范围，`resolved_task_ids` 表示已解除的任务；新前置尚未补入清单或延期批准被撤销时，只阻止受影响任务。未限定任务的前置、未关联已知前置的核查项，以及方案版本、文件、清单结构或独立复核失效，均按整体缺口处理。完整阶段门禁检查全部前置，不用任务范围豁免整体推进。

有效延期的方案前置可保留未解除事实，查询和写入均不将其当作普通任务阻塞；延期不解除其他阶段的阻塞。三个任务写入入口还核对当前证据及其他关联阻塞，且只允许 `control_ready / developing` 阶段。精确重放已完成结果保持原有只读语义。

旧记录的查询和不涉及受保护方案字段、核查清单的事实维护仍可执行，也可显式退回 `designing` 和方案修订状态；推进及任务写入没有旧记录豁免。CLI 校验记录和本地文件的一致性，不认证 reviewer；证据真实性、遗漏、编辑等价性和用户延期原话由协调者及独立复核者核验。直接改文件或使用旧二进制仍能绕过门禁，执行者须使用已更新的统一入口。

控制目录尚未生成、旧二进制缺少此命令或归档已移除二进制时，在 `KIT_DIR` 运行 `go run ./cmd/coordctl delivery-update` 并传相同参数，不重建控制目录或覆盖活跃二进制。快照和补丁放在临时目录，用后清理。接入旧写入方式前先停止旧协调者和脚本；确认无人打开或使用后才删除 `.delivery.lock` 等旧锁，CLI 不自动删除它们。所有写入者必须切换到该命令，直接写文件仍能绕过文件锁。

#### 记录修复提交与推送

已形成修复提交，且 `corrections` 中已有对应修复记录时，用以下参数代替 `--patch`：

```bash
"$COORD" delivery-update \
  --delivery "$DELIVERY" --expected-sha256 "$EXPECTED_SHA256" \
  --correction "$CORRECTION_ID" --commit "$COMMIT" \
  --push-evidence "$PUSH_EVIDENCE"
```

`--commit` 为完整本地 Git SHA；`--push-evidence` 可省略，路径相对整体记录或使用绝对路径，实际文件须位于需求目录内。摘要仍从此前读取并核验的快照取得；这些参数不能与 `--patch` 混用。

命令核对唯一修复及仓库、关联本次修复的有效批准记录、非空评审和验证引用，以及提交对原任务、记录父提交和当前交付修订的包含关系。沿用现有 Git 及等价 rebase 核验，集中更新该 correction 的 `commit`、仓库的 `delivery_commit` / `delivery_review` / `delivery_validation` 和 `updated_at`，保留未知字段、数值精度和历史项。

可选推送 JSON 使用已有 `pushes` 字段：`repo`、`remote`、完整 `ref`、`commit`、`remote_commit`、`purpose`、`result`、`verified_at`。仅接受 `pushed` / `already_synced`，仓库、提交与分支须一致，时间为 RFC 3339；`purpose` 采用既有三种用途。CLI 以仓库、remote/ref 和完整 commit 匹配已有项，补齐同一事件或追加新修订，将输入文件登记为 `evidence`，不复制命令日志到整体记录。已有成功且远端 SHA 一致的项只补缺失字段，保留首次结果、用途和证据。

修复和推送补丁经同一版本检查、文件锁及原子写入一次保存；任一条件失败均不更新记录。命令不执行 commit、push 或网络查询，不认证批准人、审阅正文或日志真实性，也不推定阶段、验收通过或修改原任务结果。实际 Git 和远端核验仍由协调者先完成；其他整体字段继续使用通用补丁。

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
| `design_checks_sha256`、`design_check_issues` | 当前清单的规范化摘要及完整可行性诊断；无任务图也输出。任务按实际影响范围判断 `ready`，局部缺口不阻止独立任务 |
| `tasks`、`ready` | 当前任务、owner、前置依赖和阻塞原因；仅在允许调度的阶段列出无已知阻塞的 `pending` 任务 |
| `revisions` | 按已完成任务列出 `original_commit`（首次完成）、`delivery_commit`（当前记录）、`consume_commit`（本地核验后可选用的提交）、来源和 `next_action` |

如果只缺当前指针、历史结果唯一且本地 Git 可核验，`status` 给出历史结果及 `record_delivery_commit` 提示，无需重放 `complete`。如果已有相关修复而指针、修复包含关系或评审/验证/批准记录不齐，就不给出 `consume_commit`，只提示补齐，不从 HEAD 猜测，也不回退到历史结果。

已批准的 rebase 可按[恢复与返工](../skills/delivery-flow/references/recovery_and_corrections.md)登记两组基线和等价标记。CLI 实际比较完整补丁，并核对批准与证据；等价重写可消费，缺记录或差异不一致时继续阻止依赖消费。

`status` 不创建锁、不修改文件、不从远端获取对象。成功读取并返回诊断时退出码为 `0`，因此自动化应检查 `design_check_issues`、`graph_issues`、`blocked_by` 和 `next_action`；无法读取或解析记录时退出码为 `1`。这是查询时的视图，不能替代实际 `claim`、批准真实性核验或下游依赖解析验证。

### summary：查看状态

```bash
"$COORD" summary --project "$PROJECT"
```

返回 JSON：`counts` 按实际任务状态计数，`ready` 列出依赖均已 `completed` 或 `skipped`、且 worktree 未被其他任务认领的 `pending` 任务。没有可开始任务时，`ready` 为 `[]`。它是查询时的快照，实际能否开始以 `claim` 为准。输出不包含文档评审状态或待审批决策汇总。

### context：读取任务与上游交接

```bash
"$COORD" context --project "$PROJECT" --task T1
```

返回 JSON：`task` 包含任务目标、仓库、验收与交接要求，`dependencies` 包含直接上游任务及其已保存的完成结果。它不自动纳入后续修复；当前修订和有效批准按 [恢复约定](../skills/delivery-flow/references/recovery_and_corrections.md) 读取。

### task-add：新增任务

已确认的开发范围需要扩展时，协调者可向已登记的任务图追加一个 `pending` 任务：

```bash
"$COORD" task-add --project "$PROJECT" --delivery "$DELIVERY" --task-file /path/to/task.json
```

输入是一个符合下文任务字段的 JSON 对象，`status` 必须为 `pending`，且不能指定 owner、结果或处置结论。交付应处于 `control_ready` 或 `developing`；仓库工作区须先登记到交付记录。命令校验任务 ID 和依赖图，在同一锁内原子写入。既有任务、批准和决策日志保留。新增后按正常流程认领。

### claim：认领任务

```bash
"$COORD" claim --project "$PROJECT" --delivery "$DELIVERY" --task T1 --owner api-agent
```

任务必须为 `pending`，且全部依赖已 `completed` 或 `skipped`。成功后状态为 `claimed`，`owner` 保存认领者标识。同一任务的并发认领只有一个成功；同一控制文件内，指向同一实际 worktree 的不同任务也不能同时被认领，包括通过符号链接访问该目录。重复认领已 `claimed` 的任务会失败，不能用于恢复；续接前仍须核实原 writer 已停止。

本任务或直接上游有待批准决策时拒绝认领；已完成上游还须有可核验的当前消费修订，判断与 `status.revisions` 一致。历史结果满足回退条件时允许认领，不因缺少当前指针的提示而阻塞；修复记录或提交包含关系未核实时拒绝。`skipped` 上游保持原含义。无关任务的待批准决策不阻塞本任务。

### complete：保存完成证据

```bash
"$COORD" complete \
  --project "$PROJECT" --delivery "$DELIVERY" --task T1 --owner api-agent \
  --commit "<本任务已核验的完整 Git SHA>" \
  --validation "<实际运行的验证及结果>" \
  --handoff "<固定依赖版本、获取方式及下游说明>"
```

任务必须为 `claimed`，`owner` 必须与记录中的认领者一致。`commit`、`validation` 和 `handoff` 均为必填；成功后状态为 `completed`，证据保存到 `result`。同一 owner 使用完全相同的证据重试时，命令成功且不改写记录；提交、验证或交接内容不同则报冲突，原结果保留。`--validation` 接收一个字符串，保存为含该字符串的数组。

首次完成前，CLI 拒绝本任务或直接上游的待批准决策，并核验完整 Git SHA 在指定 worktree 中确为本地 commit 对象；不从远端获取对象。提交不存在或检查失败时，任务保持 `claimed`，下游不解锁。已完成任务的完全相同重试仍直接成功，不因后续决策或工作区变化改写历史结果。

验证和交接字段只检查非空。按[单仓交接步骤](../skills/task-execution/SKILL.md#5-授权提交与完成交接)核验真实提交、授权、验证和下游获取证据；[集成验收](../skills/integration-validation/SKILL.md)另核对实际功能。提交本身不解锁依赖。`complete` 使任务满足依赖的状态条件；协调者核验结果并同步当前交付修订后再调度，下游仍须通过 `claim` 的实际检查。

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

`--needs-approval` 默认为 false。为 true 时，后续 `claim`、首次 `complete` 和 `skip` 会拒绝本任务及其直接下游，直到 `delivery.json.approvals` 中存在引用该决策 ID 的可用批准记录。已撤销、被替代、仍待确认或缺少 Reviewer、时间、证据的记录不放行。CLI 核验登记条件，不认证批准来源；真实确认及方案同步按 [delivery-flow](../skills/delivery-flow/SKILL.md#8-处理设计偏离阻塞与返工) 执行。

### skip：跳过无需实施的条件任务

仅对实际任务图中无需实施的条件任务使用，将任务 ID 替换为真实值：

```bash
"$COORD" skip \
  --project "$PROJECT" --delivery "$DELIVERY" --task "<条件任务 ID>" \
  --reason "现有公开类型已兼容新契约，无需修改"
```

任务必须为 `pending`，`reason` 必填。本任务或直接上游有待批准决策时拒绝，不能借跳过操作绕过决策门禁。成功后状态为 `skipped`，理由保存到 `resolution`；下游依赖检查将该任务视为已满足。合法条件任务仍可在上游未完成时跳过，不要求取得无需使用的上游修订。CLI 不判断跳过理由和下游产物是否充分，这项核查由协调者负责。

## 控制文件字段

[空任务模板](../templates/project_template.json) 和 [两任务示例](../README.md#任务与交接示例) 展示了 version 1 格式。初始化任务图按确认方案生成；运行后通过 CLI 修改任务状态。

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

整体阶段、文档确认和当前交付修订保存在协调者通过 `delivery-update` 维护的 `delivery.json` 中，不属于 CLI 任务格式。`status` 只读这些记录，现有需求的材料位置及版本 1 用法保持有效，无需迁移状态。

## 输出与退出码

`status`、`summary` 和 `context` 成功时向标准输出写入 JSON；其余命令成功时输出操作结果文本。错误写入标准错误。

| 退出码 | 含义 |
|---|---|
| `0` | 命令成功 |
| `1` | 读写、任务、依赖、所有者或 JSON 输出等操作失败 |
| `2` | 命令不存在、参数解析失败或必填参数缺失 |

CLI 不自动重试。中断、部分成功、已认领任务和已完成任务的修复按 [恢复与返工](../skills/delivery-flow/references/recovery_and_corrections.md) 核对实际状态后续接。同一控制目录的所有写入者应使用同一版本的 `coordctl`；现有需求的旧二进制不会自动获得这些保护。
