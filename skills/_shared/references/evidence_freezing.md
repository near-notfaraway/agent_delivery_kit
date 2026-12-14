# 证据冻结与核验

用于固定被审阅或被验证的输入，并将差异、运行结果和实际批准关联到该输入。执行者只写分配的证据入口；Reviewer 核验已有证据，所需修正交对应 writer。

## 1. 冻结最小证据

对最终被审阅及验证的内容记录：

| 信息 | 要求 |
|---|---|
| 身份与源码 | 任务/修复 ID、仓库、分支、基线、HEAD；未提交时记录 staged/unstaged diff、相关未跟踪文件及源文件摘要 |
| 相关依赖 | 模块版本、lockfile 或产物摘要，实际获取/解析方式 |
| 运行条件 | 工具链、命令、工作目录、必要框架/架构/时区、隔离目标和配置摘要；不保存凭证 |
| 结果 | 执行时间、退出码、通过/失败/未运行/只编译及关键输出、用例覆盖和真实/Mock 边界 |
| 审阅关联 | Reviewer、最终结论、问题复核、实际批准范围及证据 |

摘要使用内容哈希或其他可复核的固定标识。只冻结相关内容；不复制整个私人工作区、不将环境变量中的凭证写入日志。不能用旧 HEAD 代替未提交实现。需要完整索引时，说明现有固定输入无法证明的具体缺口。

创建证据材料或运行副本前，使用已分配的位置和可写范围；缺少必要位置时交协调者按[分配位置与组织尝试](artifact_management.md#2-分配位置与组织尝试)补齐。需要复制材料或创建辅助脚本时，按[复制与冻结规则](artifact_management.md#3-控制复制冻结与脚本数量)选择存放形式和保留范围。

## 2. 固定评审差异

同一固定候选用于任务累计差异和本轮增量。累计差异从固定开发基线起算；首轮增量使用同一基线，后续从真实批准指向的固定修订或冻结内容起算。必要时用批准补丁和原基线在隔离位置重建；暂存区未变化不能证明它就是批准内容。任一端无法核实时注明实际起点和缺口，不能据此放行未证实的范围。

### 评审证据工具

[`review_evidence.py`](../scripts/review_evidence.py) 需要 Python 3.9+ 和 Git 2.33+。在 writer 停止写入后，从同一候选生成累计差异，以及相对上一获批输入的增量：

```bash
python3 "$KIT_DIR/skills/_shared/scripts/review_evidence.py" \
  --repo "$REPO" --base "$BASE_SHA" --out "$ATTEMPT/review-evidence" \
  --previous-patch "$APPROVED_PATCH" --previous-sha256 "$APPROVED_SHA256"
```

首轮省略 `--previous-*`，累计差异也作为首轮增量；后续必须从真实批准记录取得上一基准。已提交的上一获批内容可改用 `--previous-commit`。默认从工作树取最终文件内容，检查暂存和未暂存的变化；未跟踪文件只通过可重复的 `--include <仓库相对路径>` 纳入，逐项复核摘要中的 `omitted_untracked`。固定提交用 `--candidate-commit`；离线回放用 `--candidate-patch` 和 `--candidate-sha256`，补丁须相对同一开发基线。提交参数均须完整 SHA。补丁摘要从固定记录读取，不能用手头任意文件的现算摘要代替批准记录。

输出目录须位于业务 worktree 外且尚不存在。`manifest.json` 保存两端身份、候选树、累计文件清单、补丁摘要、验证结果和 `changes` 变更块清单；提供上一获批输入时，另有 `incremental_changes` 和 `incremental_changed_files`。文本按 hunk 列出，文件属性、二进制及无文本块的变化单列；每块的 `id` 绑定差异起点、候选树、文件及块内容。工具在临时 Git 仓库重建两份差异并核对同一候选树，不动真实暂存区。工作树模式按文件实际字节冻结；稀疏、冲突、假定未改的索引条目会报错，涉及子模块、清洁过滤器或需换行转换的输入时改用固定提交或现有已核验的冻结补丁，不把该模式当作提交内容的证明。

有现成 runner 结果时可用 `--checks` 传入 JSON 数组，从原记录取值。每项含 `name`、`kind`（`test`、`build`、`static`、`tool`、`integration`）、`mode`（`run`、`reused`、`not_run`）。实跑或复用提供与结果对应的 `tree`、原命令 `exit` 和 `evidence` 文件路径；`test` 提供 `counts` 对象及其中的 `pass`、`fail`、`skip`。复用另提供 `equivalence` 证据文件。文件路径可相对输入 JSON。失败可带 `comparison_tree` 和 `exception` 供复核；它们不改变失败结果。未运行的必需检查显式列为 `not_run`。没有可直接转换的记录时仍沿用现有验证入口，空数组不表示验证通过。

工具检查候选树是否匹配、证据文件是否存在，并按原退出码和统计分类；工具类命令成功只记为已记录。它不运行测试、不核实日志正文或批准真实性，也不修改交付阶段。使用后检查计划外改动是否在用户评审前暴露、首轮是否覆盖关键失败，以及实际结果能否从摘要追溯到原记录。

### 目的覆盖检查

[`review_scope.py`](../scripts/review_scope.py) 使用同一 Python 和 Git 环境。实现者根据 `manifest.json.changes` 准备目的及依据，分类、严重程度和确认结论采用 Reviewer 提供的评审结果，机器记录保存在已分配的评审或验证入口。脚本只核验块的覆盖和记录条件；一个块包含不同目的时，评审结果须分别说明。

输入 JSON 对象包含以下字段：

| 字段 | 内容 |
|---|---|
| `base_commit`、`candidate_tree` | 与冻结摘要完全一致。 |
| `reviewer` | 实际核对人；字段存在不证明独立性或身份。 |
| `excluded_untracked` | 对象，以每个 `omitted_untracked` 路径为键、排除理由为值；没有遗漏时为空对象。 |
| `purposes` | 目的数组，每项有唯一 `id`、非空 `changes` 标识列表、`purpose` 说明、`basis` 依据文件路径、`classification` 和 `verdict`。 |

`classification` 为 `requirement`、`extra` 或 `unresolved`，分别表示评审输出中的需求内、需求外和待核实。`verdict` 只有 Reviewer 实际确认后的 `confirmed` 能通过。`extra` 另有 `severity`（`low`、`medium`、`high`）、`trigger`、`impact`、`affected_scope`、`recovery`、`risk` 和 `problem_evidence` 文件路径，分别记录触发条件、后果、范围、现有恢复办法、新修正的兼容风险和问题证据。文件路径可相对目的 JSON；依据可引用现有需求、源码、验证或批准材料，不为填字段新造证明文件。待核实不能放行。

```bash
python3 "$KIT_DIR/skills/_shared/scripts/review_scope.py" \
  --evidence "$ATTEMPT/review-evidence" --review "$REVIEW_JSON"
```

默认从累计补丁重新枚举变更块；已有上一获批固定输入、修复评审已核对对通过范围的影响时，使用 `--diff incremental`，目的记录中的 `changes` 取自 `incremental_changes`，未变化的目的和结论引用原评审。该模式仍校验累计补丁摘要，另核对增量摘要、上一输入、增量文件与变更块清单；输出保留 `cumulative_sha256` 并增加 `incremental_sha256`，不能把增量覆盖通过称为累计范围已重新审阅。

脚本拒绝漏项、重复归属、未知块、旧候选、未确认目的、缺依据和未说明的排除。代码变动后先重新冻结，再针对新候选核对目的；读取旧证据只能检查旧候选，不能证明当前工作树未变。

尚未获授权的低、中严重度需求外改动返回 `remove_extra`，移除后重新冻结和核对。高严重度返回 `authorization_required` 及该目的的 `authorization_keys`。mainAgent 按真实范围组织用户决定；通过现有 `coordctl decide --needs-approval` 登记，在 `--choice` 中以独立空白分隔的 `review-scope:<对应键>` 关联具体改动。该键绑定基线、候选树、变更块、目的、严重程度、问题说明及依据文件内容，不能用它代替向用户说明问题。用户明确允许后，通过既有整体记录入口保存引用该决策的批准。

已有明确授权的需求外目的填写 `decision_id`，再执行：

```bash
python3 "$KIT_DIR/skills/_shared/scripts/review_scope.py" \
  --evidence "$ATTEMPT/review-evidence" --review "$REVIEW_JSON" \
  --coord "$COORD" --delivery "$DELIVERY" --task "$TASK_ID"
```

脚本只读调用 `coordctl status`，使用登记的任务图，核对候选仓库、决策所属任务、`needs_approval`、范围键和待批准结果；不另写一套批准有效性规则，也不写交付状态。目的、候选或依据变化使旧范围键失效。旧授权没有范围键时，协调者核对原批准是否覆盖该具体范围；覆盖时新增范围关联决策并引用原批准证据，保留旧决策和历史，不自动要求用户重新批准。用户已明确授权的低、中严重度改动也可按此方式沿用，不能因默认退回规则撤销实际授权。

stdout 返回 JSON，`scope_ready=true` 且退出 `0` 仅表示目的覆盖和登记条件满足；有待处理事项时退出 `1` 并列出 `issues`。结果记录候选、累计差异和目的 JSON 的摘要，可直接保存到同一验证入口。脚本不验证目的说明是否属实、不认证 Reviewer 或用户、不确认测试通过；它尚未接入 `complete` 门禁。

## 3. 关联运行证据

验证执行者在已有验证入口按检查目的关联固定输入、实际覆盖、结果、环境限制和关键原始证据。核对日志、截图、响应或产物记录的源码、依赖及配置与被测输入一致；无法对应时标明缺口，不将该结果作为当前输入的直接证据。

不同执行分别记录修订、命令、条件、时间及结果，不因输出内容相同合并执行事实。日志写入失败与被验证动作失败分别判断，补齐记录不算重新执行。

## 4. 提交后核验

提交后核验完整 commit、父提交和源 blob 是否对应获批冻结内容。变化影响评审或验证时更新范围并补审、补验；仅提交元信息或路径变化时仍核对验证结果能否复用。
