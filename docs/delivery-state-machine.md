# 整体交付状态机

本页定义 `delivery.json.status` 的含义、合法跳转和写入行为。协调者根据真实进展决定是否推进，通过 [`coordctl delivery-update`](cli.md#delivery-update统一写入整体记录) 提交变更；CLI 检查跳转及可核验的条件。文档的 `review_status` 和任务图中每项任务的 `status` 各有自己的含义，不能用它们替代整体阶段，也不会由它们自动推进整体阶段。

## 正常路径

新记录以 `schema_version: 1` 和 `status: init` 创建，不设 `resume_status`。正常路径只允许按下表逐步前进；偏离这一路径时查[例外跳转](#例外跳转)。

![正常路径：按编号和箭头依次完成需求确认、方案确认、仓库和控制文件准备、开发、验收与结项。每张卡片标注对应的 status 值。](assets/delivery-state-normal.svg)

| 当前状态 | 状态含义 | 正常下一状态 |
|---|---|---|
| `init` | 已建立交付记录，登记名称、目录和已知配置 | `analyzing_requirement` |
| `analyzing_requirement` | 整理或澄清需求 | `awaiting_requirement_review` |
| `awaiting_requirement_review` | 可审阅需求稿已交给用户，等待澄清或确认整稿 | `requirement_confirmed` |
| `requirement_confirmed` | 需求关键问题已解决，当前整稿已获确认 | `designing` |
| `designing` | 基于已确认需求形成或修订技术方案 | `awaiting_design_review` |
| `awaiting_design_review` | 必要事实已核验，方案已交给用户评审或确认 | `design_confirmed` |
| `design_confirmed` | 当前需求及方案均有真实确认，技术评审问题已解决 | `preparing_repos` |
| `preparing_repos` | 正在核对开发基线并准备获准修改的仓库 | `repos_ready` |
| `repos_ready` | 所有改动仓库的来源、工作树、分支、基线及写入占用已核验；执行环境缺口另行记录 | `preparing_control` |
| `preparing_control` | 正在根据已确认材料编制执行说明和任务图 | `control_ready` |
| `control_ready` | 任务图已登记、覆盖确认范围并通过检查，可以分发任务 | `developing` |
| `developing` | 正在按依赖调度、开发、评审或验证任务 | `verifying` |
| `verifying` | 任务已全部结束，正在准备或执行最终集成验收、部署核验、缺陷复验和结果确认 | `completed` |
| `completed` | 已满足[正常完成条件](#正常完成条件)，或用户已确认指定旧需求结项；最终报告已落盘 | 无 |

局部联调可在固定输入和前置就绪后开始，无需提前切到 `verifying`。单任务等待 Review 或提交授权时保留任务的 `claimed`，在任务评审入口和整体记录中登记等待事项。

## 例外跳转

`blocked` 表示整个当前阶段无法继续推进。局部受阻时留在当前阶段，在 `blockers` 记录影响范围和解除条件，继续有授权且前置齐备的工作。需求或方案的正常整稿评审等待使用表中的 `awaiting_*`。

| 情况 | 允许的跳转及补丁要求 |
|---|---|
| 整个阶段受阻 | 正常路径上 `init` 至 `verifying`，以及下述三个历史阶段，可进入 `blocked`。CLI 将原阶段写入 `resume_status`；如提供非空值，必须与原阶段相同。`completed` 不能直接进入 `blocked`。 |
| 解除阻塞 | 从 `blocked` 回到写入前保存的 `resume_status`，也可按以下两条文档退回规则把该保存阶段当作起点。不得在恢复补丁中指定新的非空恢复目标；CLI 清除 `resume_status`，并重新检查目标阶段的门禁。同在 `blocked` 时不得改恢复目标。 |
| 需求修订 | 从 `awaiting_requirement_review` 至 `verifying`，或从任一历史阶段，可退到 `analyzing_requirement`。保留原批准和历史，按实际影响处理后续工作。 |
| 方案修订 | 从 `awaiting_design_review` 至 `verifying`，或从任一历史阶段，可退到 `designing`。 |
| 验收返工 | `verifying` 可退回 `developing`。 |
| 结项后修复 | `completed` 可进入 `developing` 或 `verifying`。合并后的 `corrections` 须有带 ID、未取消、未被替代且状态仍有效的记录；具体修复仍遵循[已完成任务的修复](../skills/delivery-flow/references/recovery_and_corrections.md#2-已完成任务的修复)。 |
| 旧流程续接 | 历史 `awaiting_confirmation`、`awaiting_code_review`、`releasing` 可进入 `developing` 或 `verifying`。新流程不进入这些历史阶段；中断前已处于历史阶段仍可按原目标解除 `blocked`。 |
| 用户确认旧需求结项 | 已有非空且非 `completed` 阶段（含 `blocked`）可按[旧交付归档例外](#旧交付归档例外)进入 `completed`。 |

其他跳转由 CLI 拒绝。除进入或离开 `blocked` 的规则外，普通跳转不带非空 `resume_status`。恢复只记录真实发生的跳转，不补造早期历史。

### 示例：验收环境中断，恢复后发现缺陷

![验收环境故障时从 verifying 进入 blocked；环境恢复后回到 verifying；发现缺陷后退回 developing，修复后重新验收，达到结项条件后进入 completed。](assets/delivery-state-example.svg)

1. 最终验收期间，测试环境停机，且没有其他验收工作可推进。协调者将 `verifying` 改为 `blocked`，CLI 保存 `resume_status: verifying`。
2. 环境恢复后，协调者申请回到 `verifying`。CLI 重新检查进入条件；通过后清除 `resume_status`，继续验收。
3. 验收发现缺陷，则按返工路径回到 `developing`。修复后重新进入 `verifying`，对当前交付提交复验；满足正常完成条件后才进入 `completed`。

## 进入条件

协调者按状态含义核对实际交付事实。CLI 在合法跳转后追加以下检查；进入方案受保护阶段还须通过[方案可行性检查](#方案可行性检查)。审核人身份、批准是否覆盖整稿、任务图是否覆盖确认范围、验收结果是否真实及完整，仍由协调者核实。

| 目标阶段 | CLI 核验 |
|---|---|
| `requirement_confirmed` | 需求整稿记录通过下方文档确认检查。 |
| `design_confirmed`、`preparing_repos` | 需求和方案整稿均通过文档确认检查；同一条有效方案批准的 `requirement_version` 必须等于当前已确认的需求版本。 |
| `repos_ready` | 存在改动仓库；仓库标识和 `worktree` 指向的本地 Git 工作树根路径各自唯一，当前检出分支等于 `branch`，`HEAD` 包含 `base_commit` 指定的完整本地提交。兼容 `worktree_path` 和 `baseline_commit`。CLI 不检出分支、不获取远端对象。 |
| `control_ready` | 登记的任务图是可读取的非空 version 1 任务图，通过名称、任务和依赖关系检查；各任务路径匹配唯一已登记仓库并指向其 Git 工作树根目录。仍在本阶段但修改图位置登记时也执行检查。 |
| `developing`、`verifying` | 跳转不能同时更换已登记的任务图；同阶段维护 `verifying` 时也不能改图位置。进入 `verifying` 时，按[验收交接](#验收交接)核验任务及修订。 |
| `completed`（正常路径） | 按[正常完成条件](#正常完成条件)核验验收轮次、最终确认、任务及修订、待批决策和报告。 |

文档确认检查要求 `version` 非空、与 `confirmed_version` 相同且 `review_status: confirmed`；`approvals` 中有同类 `stage`（`requirement` 或 `design`）、同版本且仍有效的批准，含 Reviewer、RFC 3339 时间和证据。关联决策、任务、修复或方案延期项的批准不能用于整稿确认。记录结构见[文档状态与版本](../skills/delivery-flow/references/delivery_records.md#文档状态与版本)。

`repos_ready` 与正常 `completed` 检查使用仓库 `alias`，旧记录可用 `repo`。明确标为 `role: read_only_reference` 或 `role: external` 的仓库不纳入改动仓库集合。

### 验收交接

在同一次持锁写入中，CLI 重读已登记的任务图：须非空、结构有效且没有 `pending` 或 `claimed`；每个 `completed` 任务必须能用已有任务结果、仓库交付指针及已批准修复证据解析出可用修订。`task-add` 与进入 `verifying` 共用整体记录锁。正常结项时对同一登记路径重新执行这套检查，已完成任务须有登记的 `delivery_commit`，不再回退到单任务原始提交。

### 方案可行性检查

进入 `awaiting_design_review`，或进入 `design_confirmed` 至 `completed` 的任一正常阶段，以及恢复到 `awaiting_code_review` 或 `releasing` 时，执行完整方案可行性检查。完整检查覆盖全部方案前置，不能按任务范围豁免。

新登记当前方案版本的确认也须通过检查。对方案字段或 `design_checks` 的修改，在以下任一情况同样受检：处于上述受保护阶段、处于以它们为恢复目标的 `blocked`，或方案 `review_status` 为 `awaiting_review`、`awaiting_confirmation` 或 `confirmed`。仅记录新阻塞、撤销批准或先进入 `blocked` 可保存真实事实；之后恢复或推进到受保护阶段时再按完整条件检查。

门禁消费[方案可行性登记](../skills/delivery-flow/references/delivery_records.md#方案可行性登记)中的当前版本证据。显式登记作者自查时，检查决定理由、当前稿摘要和清单证据；需要独立复核或旧记录未登记决定时，还须有有效的独立复核记录。CLI 核对记录和证据的一致性，复核决定是否合理由执行者判断。旧记录查询照常保留诊断；推进没有免补门禁的通用旧记录例外。

### 正常完成条件

协调者根据验收者交回的场景事实和运行证据，核实全部必需功能验收已通过、无未解决缺陷，所需推送和部署已核验；同时核实任务图覆盖确认范围、跳过项不影响所需产物、最终差异完整且技术评审有效。对延期项，核实用户明确同意的范围，保留原始失败或未执行的事实；延期记录不能代替本次仍必需的功能验收。具备完成依据后取得覆盖本轮和当前修订的真实用户最终确认，按[交付报告规则](../skills/delivery-flow/references/delivery_closeout.md#5-同步报告状态与引用)落盘报告。

CLI 核验以下记录的一致性。`passed_with_approved_deferral` 是可识别的结果值，CLI 接受该值不证明延期获准或必需场景已执行：

- `completion.validation_round` 指向 `integration_validation.rounds` 中唯一一轮。该轮有证据，`result` 为 `passed` 或 `passed_with_approved_deferral`，其 `commits` 精确匹配所有改动仓库当前的 `delivery_commit`（完整提交 SHA）。
- `completion.approval_id` 指向 `approvals` 中唯一一条有效的 `stage: completion` 整体确认。该记录的 `validation_round` 和 `commits` 分别匹配最终轮次和当前交付提交，并带 Reviewer、RFC 3339 时间和证据。
- 重读任务图并完成[验收交接](#验收交接)复核。任务图旁的决策日志中不能有仍待批准的决策；`decide` 与结项共用整体记录锁。
- `report` 指向需求目录中已落盘的非空普通文件。

旧记录查询和同阶段维护无需补造旧证据；正常推进时，只补登记能核实的方案基线或确认依据。不能把旧批准静默改成对新基线或新修订的批准。

### 旧交付归档例外

用户明确确认指定旧需求已完成、要求收尾时，协调者可以直接结项。补丁须包含本次 `completion`，填写 `basis: user_confirmed_requirement_complete` 和非空字符串 `evidence`、`scope`；清除 `resume_status`，登记 RFC 3339 格式的 `completed_at` 和 `control.state: archived`，并用 `report` 指向需求目录中已落盘的非空普通文件。不得同次修改方案字段或提交 `design_checks`。报告保留原失败、未运行、未验证和延期范围。

此路径不要求补做方案可行性检查或补造最终验收轮次。仅要求清理仍在开发的需求时不改变整体阶段；已有记录为 `completed` 时按同阶段维护补齐归档事实。

## 阶段写入

通过 [`delivery-update`](cli.md#delivery-update统一写入整体记录) 提交目标 `status` 和适用的证据。初始化或切换阶段时，在补丁中保留既有 `history` 前缀，末尾追加一条含非空 `reason` 和 `evidence` 的事件。CLI 核对跳转和门禁，按[例外跳转](#例外跳转)处理 `resume_status`；通过后填写事件的 `from`、`to`、`at` 及整体 `updated_at`。初始化的 `from` 为 `null`，并写入 `created_at`。

同阶段补事实不追加或改写 `history`，不改 `resume_status`，也不触发仅用于阶段进入的检查；方案维护和 `control_ready` 的图位置维护仍按上文各自条件校验。阶段门禁失败时，补齐可核实证据或按合法路径调整阶段。

跳转只记录状态，不自动启动、分派、验证、推送、部署或清理。阶段动作及其授权由协调者和所属阶段执行；查询也不会触发跳转。
