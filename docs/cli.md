# coordctl CLI

`coordctl` 管理 version 1 任务图的初始化、认领、依赖、完成证据、上下文和设计偏离记录。`status` 只读汇总整体交付，`delivery-update` 为协调者提供统一的整体记录写入入口。构建与试运行见 [README 的构建说明](../README.md#构建并试运行-cli)，实际交付准备见 [delivery-flow](../skills/delivery-flow/SKILL.md)。

## 使用需求 CLI

将路径替换为实际值；`JOB` 在任务图就绪后使用：

```bash
CONTROL_DIR=/absolute/path/to/requirement/control
COORD="$CONTROL_DIR/bin/coordctl"
JOB="$CONTROL_DIR/job.json"
DELIVERY=/absolute/path/to/requirement/delivery.json
```

`KIT_DIR` 在流程中表示工具包的绝对路径。需求与方案、整体记录和控制材料的位置由交付流程定义。任务命令读取指定的控制文件，写入任务状态时还读取整体记录；`status` 与 `delivery-update` 操作 `delivery.json`。恢复已有需求时先核实其入口和任务二进制。

`claim`、`complete`、`skip`、`decide` 和 `task-add` 须同时传入 `--delivery` 和 `--job`。写入时，`--job` 必须指向按[记录路径顺序](#status检查整体交付和恢复位置)找到的同一实际文件。启动调度后，按[状态机规则](delivery-state-machine.md#进入条件)沿用已登记的图。上述命令按“整体记录 → 决策日志 → 任务图”的顺序持有各文件的 `.lock`，再核验并写入。

更换任务二进制时，先停止旧写入者，再在安全交接点切换 CLI 和调用参数；不覆盖活跃二进制。

### 认领、首次完成和跳过的共同门禁

`claim`、首次 `complete` 和 `skip` 只允许在 `control_ready` 或 `developing` 写入，并检查[待批决策](#decide记录设计偏离)、当前方案证据和任务阻塞。`control.state: archived` 时任务图仅供读取；恢复写入前须核实原图和决策日志，并清除归档标记。只读参考及外部负责仓库不能建写任务或认领。认领、完成和跳过只更新该任务的对应字段，保留其他任务和扩展字段。

`status` 和上述写入按方案前置的 `task_ids` 限定影响，`resolved_task_ids` 标记已解除的任务。新前置未入清单或延期批准被撤销时，只阻止关联任务；前置未限定任务、核查项未关联已知前置，或方案版本、文件、清单结构、复核决定或必需的复核记录不满足条件时，按整体缺口处理。有效延期可保留未解除的事实，既不阻塞普通任务，也不解除其他阶段的阻塞。完整诊断见 `status.design_check_issues`；整体阶段推进按[方案可行性检查](delivery-state-machine.md#方案可行性检查)执行。

## 命令

### delivery-update：统一写入整体记录

```bash
"$COORD" delivery-update \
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
"$COORD" delivery-update \
  --delivery "$DELIVERY" --patch /path/to/patch.json \
  --expected-sha256 "$EXPECTED_SHA256"
rm "$SNAPSHOT"
```

CLI 解析实际目标路径，使目录和文件的符号链接别名共用目标文件名加 `.lock` 的锁，通常为 `delivery.json.lock`。锁覆盖版本核对、读取、合并与同目录临时文件刷新后的原子替换。版本不匹配时退出 `1`，原记录不变；重新读取、合并后再更新，不能用写前重算当前文件摘要的方式绕过冲突。

损坏的 JSON、非对象补丁或记录、无效摘要、读写失败及阶段门禁拒绝都返回 `1`，不覆盖原记录。

#### 创建交付记录

父目录须先存在。使用 `delivery-update --expected-sha256 absent --delivery <路径> --patch <路径>` 创建；目标已存在时拒绝覆盖。创建补丁只填写本次事实，例如：

```json
{
  "name": "item-contract",
  "delivery_dir": "/absolute/path/to/requirement",
  "kit_dir": "/absolute/path/to/agent_delivery_kit",
  "control": {"coordctl": "control/bin/coordctl"},
  "history": [{"reason": "建立交付记录", "evidence": "用户在当前会话提出 Item 契约需求"}]
}
```

按实际需要登记已确认的分支、工作区位置和授权依据。CLI 写入[整体记录版本](#整体记录格式)、`status: init`、需求及方案的默认正文路径和 `not_started` 状态，并用首条历史的时间填写 `created_at` 和 `updated_at`。没有事实可登记的可选字段可以省略。

创建或切换阶段时，按[整体交付状态机](delivery-state-machine.md)查合法路径和目标门禁，并按[阶段写入](delivery-state-machine.md#阶段写入)准备历史事件；同阶段修改方案字段或核查清单时，按[方案可行性检查](delivery-state-machine.md#方案可行性检查)核对适用范围。

续接或收尾旧交付时，若没有可用的需求二进制，可运行 `go -C "$KIT_DIR/coordctl" run . delivery-update` 并传相同参数。该命令从 `coordctl/` 运行，`--delivery` 和 `--patch` 使用绝对路径。无需重建控制目录或覆盖活跃二进制。快照和补丁放在临时目录，用后清理。接入旧写入方式前先停止旧协调者和脚本；确认无人打开或使用后才删除 `.delivery.lock` 等旧锁，CLI 不自动删除它们。所有写入者必须切换到该命令，直接写文件仍能绕过文件锁。

#### 整体记录格式

`delivery.json` 的唯一版本字段是 `schema_version: 2`，由 CLI 管理。任务图仍使用独立的 `version: 1`。若记录已有 `legacy_history`，原始历史作为证据保留；CLI 的阶段时间线使用 `history`。

#### 登记阶段活动

整体记录 v2 的 `delivery-update --patch` 可附 `--activity-file /path/to/activity.json`。文件是单个对象，例如：

```json
{"id":"requirement-review-feedback-2","kind":"review_feedback","summary":"收到评审反馈","evidence":"评审记录第 2 条"}
```

CLI 填写阶段节点和时间。文档版本变化自动登记；评审反馈等不体现在版本里的事实使用独立、稳定的 ID（`document:` 前缀保留）。同一 ID 的同一事实可重放，不同事实会被拒绝。切换阶段的补丁中，活动归离开的节点。`activities` 不接受整数组补丁。

登记开发里程碑时，writer 将评审 Markdown 放在本需求的 `reviews/<仓库别名>-M<n>-<轮次>.md`（只有一轮可省略 `-<轮次>`），计算正文的 SHA-256，将活动文件和报告路径交给协调者。协调者在对应的 `developing` 节点用 `delivery-update --activity-file` 登记：

```json
{"id":"api-M2-r1","kind":"milestone_review","summary":"保留旧客户端可读的响应格式，补充兼容测试","evidence":{"repo":"api","milestone":"M2","review":"reviews/api-M2-r1.md","content_sha256":"<64 位小写十六进制摘要>"}}
```

每轮使用新 ID 和不同文件，不覆盖已登记的正文。仓库别名须在该需求中登记，里程碑使用 `M1`、`M2` 等编号。看板读取时核对范围及摘要；材料登记不等于评审批准或提交授权。

新版记录的创建、流转节点由 CLI 编号为 `s0`、`s1` 等；`s0` 是创建，不计流转。`created_at` 固定，`updated_at` 由 CLI 在实质变更时填写。仅格式、键顺序、重复活动或补丁自带的 `updated_at` 不改变记录；过期摘要仍拒绝。

#### 送审快照与整稿批准

送审时，在 `documents.requirement` 或 `documents.design` 里随当前文档版本、路径和待评审或待确认状态写入 `review_candidate: {"version":"v1","content_sha256":"<送审正文的 SHA-256>"}`。同版本换稿也重新登记，退回草拟后可用 `review_candidate: null` 清除候选。CLI 在需求目录中以不跟随符号链接的方式读常规 Markdown 文件，限 4 MiB；核对同一份字节后写入 `control/documents/<sha256>.md`，填入候选的 `path`。进入等待评审时，CLI 将该次候选绑定为 `history` 节点的 `review_candidate`，与记录一同发布；同阶段换稿不会改写节点绑定。

用户实际整稿批准后，另一次写入把 `content_sha256` 放进对应 `approvals[]` 项，按原约定同时提供唯一 `id`、适用的 `stage`、`version`、`reviewer`、`at`、`evidence` 和方案适用的 `requirement_version`。CLI 核对上一份已发布候选、文件摘要及原有阶段门禁，并填写 `document_snapshot`；进入确认阶段时把 `approval_id` 写入节点。候选的 `path` 和批准的 `document_snapshot` 不由调用方指定。局部批准不生成确认稿。

快照先于记录发布；记录发布前失败可能多出未引用副本。重读记录核实后可重试，同名快照只有字节完全一致才复用，不覆盖或删除已批准引用的文件。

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
"$COORD" status --delivery "$DELIVERY"
"$COORD" status --delivery "$DELIVERY" --job "$JOB"
```

传 `--job` 时，`status` 诊断指定文件，无需与登记路径一致。不传时，读取 `control.job` 登记的路径；未登记则检查 `control/job.json`。记录里的相对路径以 `delivery.json` 所在目录为准。任务图尚未生成时仍可查看整体阶段、阻塞和待评审文档。

命令输出 JSON：

| 字段 | 用途 |
|---|---|
| `stage`、`resume_stage` | 整体阶段和已记录的恢复阶段 |
| `job` | 实际解析的任务图路径 |
| `blockers`、`pending_documents`、`pending_decisions` | 未解除的阻塞、待评审/确认的文档，以及缺少可用批准记录的决策 |
| `graph_issues` | 任务图缺失、v1 格式不符、身份不匹配、重复 ID、悬空或循环依赖、非绝对 worktree 路径等问题。有问题时不给出可认领任务 |
| `design_checks_sha256`、`design_check_issues` | 当前清单的规范化摘要及完整可行性诊断；无任务图也输出。任务按实际影响范围判断 `ready`，局部缺口不阻止独立任务 |
| `tasks`、`ready` | 当前任务、owner、前置依赖和阻塞原因；仅在允许调度的阶段列出无已知阻塞的 `pending` 任务 |
| `revisions` | 按已完成任务列出 `original_commit`（首次完成）、`delivery_commit`（当前记录）、`consume_commit`（本地核验后可选用的提交）、来源和 `next_action` |

新登记的交付提交及供下游消费的显式指针必须能从对应仓库登记的本地需求分支到达。旧记录已有指针但缺少分支时，核实并补登记再调度。如果只缺当前指针、历史结果唯一且本地 Git 可核验，`status` 给出历史结果及 `record_delivery_commit` 提示，无需重放 `complete`。如果已有相关修复而指针、修复包含关系或评审/验证/批准记录不齐，就不给出 `consume_commit`，只提示补齐，不从 HEAD 猜测，也不回退到历史结果。

已批准的 rebase 可按[恢复与返工](../skills/delivery-flow/references/recovery_and_corrections.md)登记两组基线和等价标记。CLI 实际比较完整补丁，并核对批准与证据；等价重写可消费，缺记录或差异不一致时继续阻止依赖消费。

`status` 不创建锁、不修改文件、不从远端获取对象。成功读取并返回诊断时退出码为 `0`，因此自动化应检查 `design_check_issues`、`graph_issues`、`blocked_by` 和 `next_action`；无法读取或解析记录时退出码为 `1`。这是查询时的视图，不能替代实际 `claim`、批准真实性核验或下游依赖解析验证。

### dashboard：本地交付看板

在工具包根目录运行已构建的 CLI，并在浏览器打开它打印的本地地址：

```bash
"$COORD" dashboard
"$COORD" dashboard --root /path/to/workspaces --delivery-dir /path/to/another/requirement
```

服务在 `0.0.0.0` 上选择可用端口，打印可直接打开的 `127.0.0.1` 地址。局域网访问使用运行机器的 IPv4 地址，并保留端口和会话路径。远程页面可查看已加入的需求；导入来源和原生目录选择只允许从本机回环地址访问。

`--root` 默认是启动目录下的 `workspaces/`。看板仅发现该工作区的直接子目录中的 `delivery.json`；可重复传 `--delivery-dir` 显式加入单个需求。本机总览右上角的「导入需求」也可加入工作区或单个需求目录。macOS 上可用「选择目录」回填本机绝对路径，也可直接输入；再点击「加入看板」确认。导入只登记来源，不复制或修改交付文件；刷新重读原文件，同一需求目录只显示一次。页面导入的来源随进程退出而清空。

看板展示[整体记录](#整体记录格式)；格式不支持或结构损坏的记录单独诊断，不计入总览。总览支持搜索、按阶段多选和按创建或更新时间排序，默认「最近更新：降序」。点击当前排序列切换升降序，切换到另一时间列时从降序开始。GET 查询参数为 `q`、可重复的 `stage`、`sort=priority|created|updated`、`dir=asc|desc`、从 1 开始的 `page`。显式指定 `sort=priority` 时，待处理需求优先，已结项需求居末，同组按最近更新降序。

列表每页 10 项，页脚显示筛选后总数和当前范围；只有多页时才显示上下页。搜索、状态或排序变化回到第一页；页码超过末页时返回最后一个有效页，无匹配时回第一页。搜索输入自动更新，也可按 Enter；关闭 JavaScript 时可用「筛选」按钮。详情和阅读链接保留列表页及查询条件；返回总览定位原需求，有 JavaScript 时也恢复触发链接的焦点。

「全部需求」统计所有有效阶段。「待确认或评审」只统计处于等待确认或评审阶段的需求，「阻塞中需求」只统计整体状态为 `blocked` 的需求，不包含仅有局部任务受阻的需求；「已结项需求」对应 `completed`。快捷筛选的计数覆盖全部搜索结果，不受阶段勾选或页码影响；点击会替换阶段条件，并保留搜索词及排序。

「当前状态」列头在未选择时显示「不限」，单选时显示完整阶段名称（空间不足时换行），多选时显示已选阶段数。面板内的「查找阶段」只缩小选项列表，不影响已勾选的阶段或总览搜索词。勾选后立即刷新，清除条件只清除阶段筛选。关闭 JavaScript 时，勾选后用「应用状态筛选」提交。

详情区分当前资料、待办和阶段历史。历史单列创建，默认显示最近 10 次实际流转；活动在对应节点下展开，以事件和资料依据展示。点击状态查看北京时间、来源阶段、原因及阶段材料，原始时间、状态 ID 和依据可展开查看。文档在独立阅读页打开：评审节点只读该节点绑定且摘要匹配的送审稿，确认节点只读与批准关联且摘要匹配的确认稿；缺件或摘要不符会说明原因，有可读当前稿时提供独立入口。

开发节点优先展示该节点的仓库、里程碑与评审入口，流转时间和原因可在「流转依据」展开。「开发资料」或「查看全部开发资料」汇总各节点，也展示仓库记录中明确登记的里程碑。历史材料只对已知仓库或任务按 `reviews/<仓库别名>-M<n>.md` 精确匹配：历史节点依据该节点的活动引用，未关联节点的当前登记只在开发资料汇总中展示。历史文件不代表冻结稿或批准。看板只读需求目录内的材料；修订核验和任务就绪性仍通过 `coordctl status` 查看。按 Ctrl+C 退出看板。

### summary：查看状态

```bash
"$COORD" summary --job "$JOB"
```

返回任务图概览：`counts` 按任务状态计数；`ready` 只按任务状态、依赖状态和 worktree 占用计算，无候选时为 `[]`。分派任务前读取 [`status.ready`](#status检查整体交付和恢复位置)。

### context：读取任务与上游交接

```bash
"$COORD" context --job "$JOB" --task T1
```

返回 JSON：`task` 包含任务目标、仓库、验收与交接要求，`dependencies` 包含直接上游任务及其已保存的完成结果。它不自动纳入后续修复；当前修订和有效批准按 [恢复约定](../skills/delivery-flow/references/recovery_and_corrections.md) 读取。

### job-init：创建初始任务图

```bash
"$COORD" job-init --delivery "$DELIVERY" --job-file /absolute/path/to/candidate.json
```

在 `preparing_control` 使用。`--job-file` 是候选任务图；CLI 在 `delivery.json` 同目录下已有的 `control/` 中创建 `job.json`，校验任务图版本、交付名称、非空任务列表、依赖关系以及每项任务的初始状态和登记的 Git worktree。创建使用与调度一致的整体记录和任务图锁。已有相同内容时成功返回，不重写；不同内容、已有旧任务图或登记了其他控制路径时拒绝。旧需求沿用原任务图。

`job-init` 不推进整体阶段。用 `delivery-update` 登记 `control.job: "control/job.json"` 并按[进入条件](delivery-state-machine.md#进入条件)进入 `control_ready`。若创建成功但尚未登记，核对同一任务图后只补登记和推进。任务图格式保持 version 1。

### task-add：新增任务

已确认的开发范围需要扩展时，协调者可向已登记的任务图追加一个 `pending` 任务：

```bash
"$COORD" task-add --job "$JOB" --delivery "$DELIVERY" --task-file /path/to/task.json
```

输入为单个任务 JSON 对象，`status` 必须为 `pending`，且不得指定 `owner`、`result` 或 `resolution`。只在 `control_ready` 或 `developing` 追加。CLI 校验任务图结构，并核对新任务指向唯一已登记的 Git worktree 根目录；既有任务、批准和决策日志保留。新增后按正常流程认领。

### claim：认领任务

```bash
"$COORD" claim --job "$JOB" --delivery "$DELIVERY" --task T1 --owner api-agent
```

任务必须为 `pending`，且全部依赖已 `completed` 或 `skipped`。成功后状态为 `claimed`，`owner` 保存认领者标识。同一任务的并发认领只有一个成功；同一控制文件内，指向同一实际 worktree 的不同任务也不能同时被认领，包括通过符号链接访问该目录。重复认领已 `claimed` 的任务会失败；CLI 不提供超时回收或强制接管。

认领和首次完成时，直接依赖均须已完成或跳过；已完成的上游还须有 `status.revisions` 可核验的消费修订，符合回退条件的历史结果也可用。若认领后上游进入返工且修订不可用，保留当前 owner，待上游重新就绪并核实实际消费版本后再交接。已跳过的上游无需提供修订。

### complete：保存完成证据

```bash
"$COORD" complete \
  --job "$JOB" --delivery "$DELIVERY" --task T1 --owner api-agent \
  --commit "<本任务已核验的完整 Git SHA>" \
  --validation "<实际运行的验证及结果>" \
  --handoff "<固定依赖版本、获取方式及下游说明>"
```

任务必须为 `claimed`，`owner` 必须与记录中的认领者一致。`commit`、`validation` 和 `handoff` 均为必填；成功后状态为 `completed`，证据保存到 `result`。同一 owner 使用完全相同的证据重试时，命令成功且不改写记录；提交、验证或交接内容不同则报冲突，原结果保留。`--validation` 接收一个字符串，保存为含该字符串的数组。

首次完成须通过[共同门禁](#认领首次完成和跳过的共同门禁)。任务的 worktree 必须唯一匹配已登记的改动仓库；提交须为本地完整 commit，包含该仓库的 `base_commit`，且能从本地登记分支 `refs/heads/<branch>` 到达。分支后来已有其他提交不影响交接。旧记录缺少分支或基线时，先核实并补登记，再重试。CLI 不从远端获取对象；检查失败时任务保持 `claimed`。

验证和交接字段只检查非空。按[单仓交接步骤](../skills/task-execution/SKILL.md#5-授权提交与完成交接)核验真实提交、授权、验证和下游获取证据；[集成验收](../skills/integration-validation/SKILL.md)另核对实际功能。提交本身不解锁依赖。`complete` 使任务满足依赖的状态条件；协调者核验结果并同步当前交付修订后再调度，下游仍须通过 `claim` 的实际检查。

### decide：记录设计偏离

```bash
"$COORD" decide \
  --job "$JOB" --delivery "$DELIVERY" --id D1 --task T2 \
  --original "原计划直接引用上游仓库" \
  --problem "会导致两个仓库的发布周期耦合" \
  --choice "改用本地 DTO，并通过契约测试保护" \
  --needs-approval
```

除 `--needs-approval` 外，上述参数均为必填。决策追加到任务图同目录的 `decisions.jsonl`，每行一个 JSON 对象，包含 `id`、`task_id`、`problem`、`choice` 和 `needs_approval`。

相同 ID 和内容重试时成功但不追加记录；相同 ID、不同内容报冲突并保留原日志。如果既有日志有无法解析的行，命令报错并指出行号。交付已结项或任务图已归档时拒绝新增决定。

`--needs-approval` 默认为 false。为 true 时，后续 `claim`、首次 `complete` 和 `skip` 会拒绝本任务及其直接下游，直到 `delivery.json.approvals` 中存在引用该决策 ID 的可用批准记录。已撤销、被替代、仍待确认或缺少 Reviewer、时间、证据的记录不放行。CLI 核验登记条件，不认证批准来源；真实确认及方案同步按[设计偏离](../skills/delivery-flow/SKILL.md#设计偏离)执行。

### skip：跳过无需实施的条件任务

仅对实际任务图中无需实施的条件任务使用，将任务 ID 替换为真实值：

```bash
"$COORD" skip \
  --job "$JOB" --delivery "$DELIVERY" --task "<条件任务 ID>" \
  --reason "现有公开类型已兼容新契约，无需修改"
```

任务必须为 `pending`，提供 `reason` 并通过[共同门禁](#认领首次完成和跳过的共同门禁)后，可在上游尚未完成时跳过。成功后状态为 `skipped`，理由保存到 `resolution`，下游依赖检查视该任务为已满足。跳过理由和下游所需产物由协调者核实。

## 控制文件字段

[两任务示例](../README.md#任务与交接示例)展示了 version 1 格式。初始化任务图按确认方案生成；运行后通过 CLI 修改任务状态。

| 任务图字段 | 含义 |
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

整体阶段、文档确认和当前交付修订保存在协调者通过 `delivery-update` 维护的 `delivery.json` 中，不属于 CLI 任务格式。`status` 只读这些记录；版本见[整体记录格式](#整体记录格式)。

## 输出与退出码

`status`、`summary` 和 `context` 成功时向标准输出写入 JSON；其余命令成功时输出操作结果文本。错误写入标准错误。

| 退出码 | 含义 |
|---|---|
| `0` | 命令成功 |
| `1` | 读写、任务、依赖、所有者或 JSON 输出等操作失败 |
| `2` | 命令不存在、参数解析失败或必填参数缺失 |

CLI 不自动重试。中断、部分成功、已认领任务和已完成任务的修复按 [恢复与返工](../skills/delivery-flow/references/recovery_and_corrections.md) 核对实际状态后续接。同一控制目录的所有写入者应使用同一版本的 `coordctl`；现有需求的旧二进制不会自动获得这些保护。
