# 整体交付记录

## 状态与确认依据

从初始化开始，整体阶段写入 `delivery.json`。文档状态及确认记录遵循需求分析/技术设计 Skill 和各自模板，协调者同步真实确认版本、范围与依据。恢复旧文档时沿用已有真实记录，不因模板更新重建状态。

整体状态只由协调者维护，`requirement-analysis` 和 `technical-design` 不创建或修改 `delivery.json`。不能将整体状态混入 `project.json`；后者保持 version 1，任务状态仍为 `pending / claimed / completed / skipped`。

| 整体状态 | 进入条件及下一步 |
|---|---|
| `init` | 名称、目录及已明确的执行配置已记录，初始化状态已保存 |
| `analyzing_requirement` | 开始执行需求分析 Skill |
| `awaiting_requirement_review` | 可审阅需求稿已完成，等待用户澄清或确认具体版本 |
| `requirement_confirmed` | 需求关键问题已解决，存在对应版本的真实确认 |
| `designing` | 基于确认需求执行技术设计 Skill |
| `awaiting_design_review` | 技术方案已完全就绪，等待用户 Review |
| `design_confirmed` | 技术评审问题已解决，当前方案版本得到真实确认 |
| `preparing_repos` | 开始核对开发基线并准备各仓库 worktree |
| `repos_ready` | 所有改动仓库的来源、路径、分支、基线及写入占用核验通过；执行环境缺口已单独记录 |
| `preparing_control` | 核对最新确认文档，开始生成执行说明及 version 1 任务图 |
| `control_ready` | 文档和任务图一致、CLI 检查通过、可分发任务 |
| `developing` | 仓库 Agent 按依赖认领、开发、评审和验证 |
| `verifying` | 所有任务已结束，准备或执行所选路径的集成验收、部署核验、缺陷复验与最终结果确认 |
| `completed` | 正常交付完成条件满足，或用户明确确认指定旧需求完成并要求收尾；最终报告已落盘，完成依据及实际验证范围明确 |
| `blocked` | 环境、权限、提交授权或执行故障阻止继续推进 |

正常按表顺序推进，需求/方案评审等待使用对应 awaiting 状态，不冒充已确认或执行失败。开发阶段的单任务 Review 或提交等待保留 `claimed`，在该任务的评审入口和 `delivery.json` 中记录，不新增 CLI 任务状态或退回文档评审阶段。

局部阻塞写入 `blockers`，其他工作继续：准备阶段有仓库可推进时保持 `preparing_repos`，开发阶段有执行者或 ready 任务可推进时保持 `developing`，验收/推送阶段仍有可执行项时保持 `verifying`。所有当前阶段可推进工作均受阻时才进入 `blocked`，保存 `resume_status`、影响范围和解除条件；需求/方案的正常整稿评审等待仍使用 awaiting 状态。恢复只记录真实接入和后续转移，不补造早期历史。

每次转移同时保存 `updated_at` 和 `history` 条目，包含前后状态、时间、原因与证据路径。确认或状态发生变化时，同步更新受影响摘要，核验并移除已解除的 `blockers`。确认记录必须包含文档版本、Reviewer、时间和实际确认依据；草稿生成、局部问题回答、任务完成均不能替代整份文档确认。

## 整体完成条件

正常交付完成前，核对非空任务图覆盖确认范围，`summary` 无 `pending` / `claimed`，跳过项不影响所需产物；原完成与当前修订证据有效、最终差异无遗漏、待审批决定已有实际确认。任务技术评审与单任务完成均须有核验依据；最终修订还须通过全部必需功能验收、无未解决缺陷、所需推送与部署核验完成，并有用户最终确认。

只有真实确认才可延期，并保留原始失败及例外范围；阶段检查例外不能代替必需功能验收。

## 文档状态与版本

`documents.requirement` 和 `documents.design` 分别对应当前人工评审入口。文档 writer 按所属 Skill 维护正文状态、版本和确认依据；协调者核验后同步以下字段，不由子 Agent 修改整体记录：

- `path`：当前文档入口；模板中的相对路径从需求目录解析。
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

`not_started` 只用于尚未开始的文档；当前稿已存在时不能继续以模板初始值代表真实状态，各文档只使用上表适用的状态。

当前整稿确认成立时，`review_status` 为 `confirmed`，`version` 与 `confirmed_version` 相同，且有覆盖当前版本及范围的真实确认依据；字段相等本身不能证明批准。局部确认按实际范围保存在正文和 `approvals`，不将整稿标记为 `confirmed`。需求或方案发生实质修订时，更新当前版本及所属文档状态，保留历史批准和 `confirmed_version`，明确受影响范围；新版本获得覆盖整稿的真实确认后才更新 `confirmed_version`。等价的表达或布局调整按所属 Skill 沿用有效确认，不因编辑动作自动失效，也不把旧批准静默改成新版本批准。

整体 `status` 按当前实际工作维护，不由 `review_status` 一对一推导：

- 正在整理或澄清需求使用 `analyzing_requirement`；可审阅稿已交给用户澄清或确认、正在等待反馈时使用 `awaiting_requirement_review`，正文仍可能是“待澄清”或“待确认”。
- 正在形成方案或处理实质修订使用 `designing`；交审或交确认后等待用户反馈时使用 `awaiting_design_review`，方案状态为“待评审”或“待确认”。影响交审的必要事实未核查完成时不能进入该等待阶段。
- 当前需求整稿确认成立后才能进入 `requirement_confirmed` 并开始设计；当前需求及方案的有效确认都成立后才能进入 `design_confirmed` 并准备仓库。后续准备、开发、验收或局部阻塞不改变仍有效的文档确认状态。

需求修订同时核查方案所依据的需求版本和受影响契约，不能以方案仍标记“已确认”为由跨过新的需求确认；必要时按恢复约定暂停受影响工作并显式退回所属阶段，独立已授权工作继续。`delivery.json` 中的文档字段、整体阶段及批准更新由协调者在同次同步中核对一致，不因单个字段缺失就补造批准或阶段历史。

旧记录缺少字段或采用其他状态值时，保留未知字段和已有历史，不要求迁移或批量替换。恢复时读取正文及真实证据核验实际状态，正常维护时只补已核实的当前信息；不能仅凭缺失、未知或相互矛盾的值推定已确认。模板更新不重写活跃状态，也不改变 CLI 的 version 1 协议。

## 字段与写入

模板中的 `null` 表示尚未确认或尚未生成，不能当成已授权。时间采用带时区的 ISO 8601 格式，记录结构保持一致：

- `kit_dir`：工具包根目录的绝对路径，对应 `KIT_DIR`。新记录只写 `kit_dir`。恢复旧记录时，若 `kit_dir` 缺失或为空，则读取旧字段 `poc_dir`，并按入口规则核验目录。两个字段均有值时以 `kit_dir` 为准；核验失败按现有恢复规则处理。保留旧字段，无需仅因改名重写已有记录。
- `history[]`：`from`、`to`、`at`、`reason`、`evidence`；初始记录的 `from` 为 null。
- `approvals[]`：稳定 `id`、`stage`、`version`、`reviewer`、`at`、`evidence`，决策确认另含 `decision_id`。任务 Review/提交确认另注明 `task_ids`，修复确认含 `correction_id`，在证据中记录审阅的 commit 或工作树摘要；批准一项任务不扩展到其他任务。旧记录无 ID 时兼容恢复，不重复追加同一批准。
- `authorization` 的非空项：`scope`、`at`、`evidence`；只记录明确授权的动作和范围。
- `blockers[]`：`id`、`reason`、`task_ids`、`unblock_condition`、`resolved_at`。
- `design_checks` 及方案前置阻塞的 `stage`、延期批准的 `design_check_ids`：消费技术设计阶段的[核查输出结构](../../technical-design/references/feasibility_review.md#2-记录结构与一致性)正文及[显式延期依据](../../technical-design/references/feasibility_review.md#4-显式延期与放行)，协调者登记当前版本清单和独立复核，供 CLI 门禁核验；等价编辑时按[等价文档维护](../../technical-design/references/feasibility_review.md#等价文档维护)消费 `document_review` 及报告。
- `agents[]`：`session_id`、`owner`、`task_ids`、`repo`；没有真实会话时不填造假的 ID。
- `repositories[]`：保存逐仓来源、准备结果和当前交付修订；`delivery_commit`、证据指针及 `corrections[]` 的字段与恢复规则统一见 [恢复约定](recovery_and_corrections.md)。
- `integration_validation`：提交后集成验收的选择与记录索引，字段见下文；不新增 CLI 状态，也不重建已有验收记录。
- `pushes[]`：逐仓普通推送及远端核验记录，包含稳定 `id`、`repo`、`remote`、`ref`、固定 `commit`、实际 `remote_commit`、`purpose`（`dependency_handoff`、`deployment_validation` 或 `delivery`，见[推送规则](repository_push.md)）、`result`、`verified_at`、`evidence`；失败或未核验字段如实保留，远端地址与证据不包含凭证。缺少该可选字段的旧实例仍可恢复。
- `report` / `completed_at`：唯一最终交付报告入口及实际完成记录时间；未形成报告或未结束需求时不填写完成时间。
- `completion`：按实际需要记录完成依据 `basis`、确认/验收证据 `evidence` 及其范围；用户确认旧需求完成时使用 `user_confirmed_requirement_complete`，明确原失败和未验证范围，不伪装为 Agent 验收通过。
- `archive` / `control.state`：归档时按需记录时间、历史任务快照的用途和停止调度的依据；`control.state` 为 `archived` 表示原任务图仅供历史读取，不新增 CLI 状态或改写任务结果。
- `cleanup`：按需记录实际清理范围及授权、时间、已删除路径、仍保留资源及其条件、失败或未执行范围；结果与整体完成分开维护，不能由 `status: completed` 推断所有资源已删除。

上述收尾字段按[交付收尾](delivery_closeout.md)在事实形成时补充，不要求旧记录迁移或增加新的状态清单。完成确认及批准沿用实际来源；历史 `claimed`、失败和未运行结果保留其原含义。删除执行二进制、工作区或固定产物后，移除其当前使用指针，将必要历史位置保存在归档或清理说明中，保留有效报告、提交和证据入口。

协调者核验批准和阶段条件，通过 [`coordctl delivery-update`](../../../docs/cli.md#delivery-update统一写入整体记录)创建、更新或归档整体记录；辅助脚本也使用同一写入入口。优先复用需求独立 CLI；读取快照、编写补丁、处理冲突、旧 CLI 和旧锁均按该命令的通用说明执行。涉及方案核查的记录或阶段写入时，再查[方案可行性门禁](../../../docs/cli.md#方案可行性门禁)判断写入条件及失效恢复。交接前确认旧协调者及脚本已停止写入；锁文件存在或为空都不能证明持锁状态。脚本记录或恢复批准、修复等事件时，按[写入与去重](recovery_and_corrections.md#4-写入与去重)核对稳定身份。

### 提交后的集成验收记录

`integration_validation` 保存单仓或多仓需求的集成验收路径选择及现有方案/证据入口，字段和旧记录语义保持一致；详细功能场景和缺陷写入验收文档，不维护第二份清单：

- `mode`：用户选择的 `local` 或 `deployed`；尚未选择为 `null`，不能从是否已推送推断。
- `plan`：确认测试方案的路径或 URL，包含启动/部署及测试方式、环境/入口、资源边界、有序步骤、预期和清理方法；关联线上文档及实际同步、回读结果留在验收文档的维护信息中；没有方案时为 `null`。
- `confirmation`：实际用户选择和方案执行确认的证据引用；尚未确认为 `null`，不代替提交、推送或部署授权。
- `rounds[]`：每轮保存稳定 `id`、方案版本/范围、从当前交付指针取值的 `commits`、`result`、`evidence`、缺陷确认和复验依据；部署验证另记录用户定义的 `deployment` 方式、操作者、固定产物及实际运行修订的核验入口。修复后的新轮次不覆盖旧失败或旧部署记录。

最终确认写入现有 `approvals` 或 `completion`，引用最终轮次、固定修订及覆盖范围。正常完成按[整体完成条件](#整体完成条件)核对。

旧记录缺少此字段时，从已有方案、会话确认、部署与验证证据恢复；能够核实的选择直接沿用，只询问缺失的必要信息，不因模板更新要求重新选择或批量迁移。
