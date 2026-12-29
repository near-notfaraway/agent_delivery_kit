# 整体交付记录

## 状态与确认依据

整体阶段由协调者写入 `delivery.json`，选择和推进阶段时读[整体交付状态机](../../../docs/delivery-state-machine.md)。`requirement-analysis` 和 `technical-design` 交回文档状态、版本和确认依据，不创建或修改整体记录。确认或阶段变化时，协调者同步受影响摘要；恢复旧文档时沿用已有的真实确认依据。

## 文档状态与版本

协调者将需求和方案的交接事实分别映射到 `documents.requirement` 和 `documents.design`：

- `path`：当前文档入口；相对路径从需求目录解析。
- `online_url`：登记与正文维护信息一致的已核实关联 URL；未关联为 `null` 或省略。若旧记录只在一处登记，核实后交给 writer 沿用；两处不一致时先核对真实关联，不猜测写入目标。
- `online_sync`：可选。根据 writer 返回的事实记录本地版本、线上修订、时间、实际结果及必要证据入口；未完成时保留待同步内容和原因。同步结果不能替代整稿确认依据。
- `version`：当前文档的实际版本，尚未形成文档时为 `null`；不从参考资料或整体阶段推断。
- `review_status`：当前整稿状态，使用下表的机器值；不是某个评审事项、任务或验证结果的状态。
- `confirmed_version`：最近一次有真实整稿确认依据的文档版本；没有已核实的整稿确认时为 `null`。修订时保留该历史版本，当前是否获批须结合 `version`、`review_status`、实际确认范围和依据判断。

新记录中的 `review_status` 按下表与正文状态对应。状态进入条件及反馈处理以所属 Skill 为准：

| 适用文档 | 正文状态 | `review_status` |
|---|---|---|
| 需求、方案 | 尚未开始，无当前文档 | `not_started` |
| 需求 | 待澄清 | `clarifying` |
| 需求、方案 | 待确认 | `awaiting_confirmation` |
| 需求、方案 | 已确认 | `confirmed` |
| 方案 | 整理中 | `drafting` |
| 方案 | 待评审 | `awaiting_review` |
| 方案 | 修订中 | `revising` |

当前整稿确认成立时，`review_status` 为 `confirmed`，`version` 与 `confirmed_version` 相同，且有覆盖当前版本及范围的真实确认依据；字段相等本身不能证明批准。局部确认按实际范围保存在正文和 `approvals`，不将整稿标记为 `confirmed`。需求或方案发生实质修订时，更新当前版本及所属文档状态，保留历史批准和 `confirmed_version`，明确受影响范围；新版本获得覆盖整稿的真实确认后才更新 `confirmed_version`。等价的表达或布局调整按所属 Skill 沿用有效确认，不因编辑动作自动失效，也不把旧批准静默改成新版本批准。

文档等待澄清、评审或确认时，按实际事项填写 `review_status`；后续执行和局部阻塞不改变仍有效的文档确认。整体阶段的选择和文档确认门禁见[状态机进入条件](../../../docs/delivery-state-machine.md#进入条件)。

### 送审与确认交接

对 `dashboard_format: 2` 的交付，协调者在把整稿交用户评审或确认前，按 writer 返回的路径、版本及摘要[登记送审快照](../../../docs/cli.md#送审快照与整稿批准)，以核对成功的同一稿件作为送审入口。即使仍在同一阶段、版本号未变，送审字节改变也要重新登记并明确交用户评审的版本。已有真实确认但不能核实用户当时阅读的字节时，先查证送审依据，不拿当前稿补造候选或批准。

收到整稿确认后核对实际范围、版本和送审身份，将所见稿件的摘要与批准一并登记；正文确认栏随后可随已核实的结果更新。方案仍须核对可行性证据及确认的需求版本。阶段内的实质版本变化由 CLI 登记；另有评审反馈等事实时，仅通过[阶段活动输入](../../../docs/cli.md#登记阶段活动)登记实际摘要及依据。

需求修订同时核查方案所依据的需求版本和受影响契约，不能以方案仍标记“已确认”为由跨过新的需求确认；必要时按恢复约定暂停受影响工作并显式退回所属阶段，独立已授权工作继续。`delivery.json` 中的文档字段、整体阶段及批准更新由协调者在同次同步中核对一致，不因单个字段缺失就补造批准或阶段历史。

旧记录缺少字段或采用其他状态值时，保留未知字段和已有历史，不要求迁移或批量替换。恢复时读取正文及真实证据核验实际状态，正常维护时只补已核实的当前信息；不能仅凭缺失、未知或相互矛盾的值推定已确认。模板更新不重写活跃状态，也不改变 CLI 的 version 1 协议。

## 字段与写入

可选字段缺失或为 `null` 时表示尚未登记，不能当成已授权。时间采用带时区的 ISO 8601 格式，记录结构保持一致：

- `kit_dir`：工具包根目录的绝对路径，对应 `KIT_DIR`。新记录只写 `kit_dir`。恢复旧记录时，若 `kit_dir` 缺失或为空，则读取旧字段 `poc_dir`，并按入口规则核验目录。两个字段均有值时以 `kit_dir` 为准；核验失败按现有恢复规则处理。保留旧字段，无需仅因改名重写已有记录。
- `control.coordctl`：需求独立 CLI 的实际路径；相对路径从需求目录解析。旧记录未登记此字段时，沿用已核实的 CLI 入口。实际任务图路径单独登记在 `control.job`，旧字段的读取顺序见 [CLI 路径规则](../../../docs/cli.md#status检查整体交付和恢复位置)。
- `history[]`：CLI 维护的阶段历史，含 `from`、`to`、`at`、`reason`、`evidence`。
- `approvals[]`：稳定 `id`、`stage`、文档适用的 `version`、`reviewer`、`at`、`evidence`。整稿方案批准从技术设计交接登记 `requirement_version`，用于[方案版本门禁](../../../docs/delivery-state-machine.md#进入条件)。决策确认另含 `decision_id`。任务 Review/提交确认另注明 `task_ids`，修复确认含 `correction_id`，在证据中记录审阅的 commit 或工作树摘要；批准一项任务不扩展到其他任务。
- `authorization` 的非空项：`scope`、`at`、`evidence`；只记录明确授权的动作和范围。
- `blockers[]`：记录稳定 `id`、`reason`、受影响的 `task_ids` 和 `unblock_condition`。协调者核实解除条件已满足后更新原项：仅部分任务解除时，在 `resolved_task_ids` 登记已解除的任务，保留其余影响；整项解除时填写实际 `resolved_at`。保留原记录及解除依据的入口。方案前置项同时保留原 ID 与核查项的关联；获准延期时按延期依据登记，仍未解决的事项不填 `resolved_at`。
- `design_checks`、方案前置阻塞及延期批准见[方案可行性登记](#方案可行性登记)。
- `agents[]`：`session_id`、`owner`、`task_ids`、`repo`；没有真实会话时不填造假的 ID。
- `repositories[]`：根据仓库准备输出登记改动仓库及逐仓证据，供[状态机进入条件](../../../docs/delivery-state-machine.md#进入条件)核验；工作树路径使用绝对路径。同页说明用于区分只读参考和外部负责仓库的 `role` 及旧字段兼容。`delivery_commit`、证据指针及 `corrections[]` 的字段与恢复规则见[恢复约定](recovery_and_corrections.md)。
- `integration_validation`：验收方案、路径确认与实际执行轮次，见[集成验收记录](#集成验收记录)。
- `pushes[]`：逐仓普通推送及远端核验记录，包含稳定 `id`、`repo`、`remote`、`ref`、固定 `commit`、实际 `remote_commit`、`purpose`（`dependency_handoff`、`deployment_validation` 或 `delivery`）、`result`、`verified_at`、`evidence`；失败或未核验字段如实保留，远端地址与证据不包含凭证。推送事件身份和旧记录恢复见[推送记录](repository_push.md#推送记录)。
- `report` / `completed_at`：唯一最终交付报告入口及实际完成记录时间；未形成报告或未结束需求时不填写完成时间。
- `completion`：按实际需要记录完成依据 `basis`、确认/验收证据 `evidence` 及其范围；用户确认旧需求完成时使用 `user_confirmed_requirement_complete`，明确原失败和未验证范围，不伪装为 Agent 验收通过。
- `archive` / `control.state`：归档时按需记录时间、历史任务快照的用途和停止调度的依据；`control.state` 为 `archived` 表示原任务图仅供历史读取，不新增 CLI 状态或改写任务结果。
- `cleanup`：按需记录实际清理范围及授权、时间、已删除路径、仍保留资源及其条件、失败或未执行范围；结果与整体完成分开维护，不能由 `status: completed` 推断所有资源已删除。

上述收尾字段在事实形成时按[同步报告、状态与引用](delivery_closeout.md#5-同步报告状态与引用)补充，无需迁移旧记录。

### 整体记录写入与去重

协调者及其辅助脚本通过 [`coordctl delivery-update`](../../../docs/cli.md#delivery-update统一写入整体记录)创建、更新或归档整体记录，优先复用需求独立 CLI。交接写入前确认旧协调者及脚本已停止；锁文件存在或为空都不能证明持锁状态。

沿用现有状态入口，不另建实时状态清单。普通问答和不改变交付事实的文字修改不追加状态记录。

首次登记批准和修复时使用稳定 ID。写入前按 ID 和实际证据核对：同一事件补齐原项；相同 ID 指向不同事实时先解决冲突。旧记录缺少 ID 时，按阶段、任务、决策或修复范围及真实批准依据匹配，不能仅因回复文字相同而合并。

### 方案可行性登记

协调者按技术设计的[记录结构与一致性](../../technical-design/references/feasibility_review.md#2-记录结构与一致性)父节正文核对本轮返回的复核决定、理由及当前稿证据。收到作者自查结果时直接登记 `design_checks`，清除不适用的复核记录。收到待独立复核清单时，先在方案整理阶段登记清单，将 `status` 返回的清单摘要交独立复核者；收到与当前稿和清单匹配的复核记录及报告后再登记结果。已知方案前置阻塞记录 `stage: "design"`，稳定 ID 对应清单项。收到等价复核时按[等价复核记录](../../technical-design/references/feasibility_review.md#等价复核记录)登记 `document_review` 及报告；有延期批准时按[延期登记输出](../../technical-design/references/feasibility_review.md#延期登记输出)登记实际依据。

### 集成验收记录

方案和路径按实际确认时点登记；执行或复验后才登记对应轮次。逐项场景、缺陷和线上同步结果保存在验收文档：

- `mode`：用户选择的 `local` 或 `deployed`；尚未选择为 `null`，不能从是否已推送推断。
- `plan`：已确认的验收方案路径或 URL，尚无已确认方案时为 `null`。
- `confirmation`：实际用户选择和方案执行确认的证据引用；尚未确认为 `null`，不代替提交、推送或部署授权。
- `rounds[]`：每轮保存稳定 `id`、方案版本/范围、从当前交付指针取值的 `commits`（以仓库 `alias` 或兼容字段 `repo` 为键、完整 SHA 为值）、`result`、`evidence`、缺陷确认和复验依据；部署验证另记录用户定义的 `deployment` 方式、操作者、固定产物及实际运行修订的核验入口。修复后的新轮次不覆盖旧失败或旧部署记录。

正常交付的最终确认由协调者记录实际确认及覆盖范围，按[正常完成条件](../../../docs/delivery-state-machine.md#正常完成条件)登记 `approvals`、`completion` 的关联。用户确认旧需求结项按归档例外登记。

旧记录缺少此字段时，从已有方案、会话确认、部署与验证证据恢复；能够核实的选择直接沿用，只询问缺失的必要信息，不因模板更新要求重新选择或批量迁移。
