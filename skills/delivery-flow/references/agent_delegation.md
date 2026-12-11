# Agent 委派与职责约定

本文件供协调者在选择执行者、准备调用、分配写入和接收结果时，读取对应小节。

## 1. 选择执行者

通用 mainAgent 按 `delivery-flow` 承担协调职责，不要求安装自定义协调 Agent。编码默认交给通用 subAgent，不要求安装自定义编码 Agent。

| 工作 | 默认执行者 | 执行依据与调用条件 |
|---|---|---|
| 整体协调、用户确认、状态同步、调度 | mainAgent | `delivery-flow`，覆盖本次用户授权的交付阶段 |
| 需求分析、技术设计或文档修订 | mainAgent 或需求设计 subAgent | 需求正文走 [requirement-analysis](../../requirement-analysis/SKILL.md)，方案正文走 [technical-design](../../technical-design/SKILL.md) |
| 仓库准备与准备恢复 | mainAgent 直接执行 | `repository-preparation`，核实逐仓来源、准备授权仓库并返回证据 |
| 单仓任务开发或需求内修复 | 通用编码 subAgent | [task-execution](../../task-execution/SKILL.md)，只处理分配的仓库与任务/修复 |
| 单仓任务、里程碑的技术评审及修复复核 | mainAgent 或评审 subAgent | `task-review`，已有固定差异、确认方案及需求约束和任务验证证据 |
| 需求局部联调、整体功能验收或缺陷复验 | mainAgent 或验收 subAgent | `integration-validation`，按本轮动作准备方案、执行已确认的验收或复验 |

需求设计、评审、验收可使用 `agents/` 中的三个自定义角色，也可把相同职责与 Skill 入口交给通用 subAgent 或独立会话。选择依据是任务边界、独立判断和实际可用能力，不以角色名称推断权限或证据质量。

同仓里程碑和修复优先续接原执行者，复用仍适用的输入和隔离资源。按本轮动作及实际影响选择委派范围；确需更换时先按第 3 节完成移交，再按第 2 节准备调用。

切换执行者只改变执行方式，确认版本、任务边界、有效授权、验证、产物管理与交接要求保持一致。mainAgent 兼任编码时，随后执行的自检仍是自检；需要独立审查时使用可用独立会话或人工 Reviewer 审阅同一固定差异并记录结果，缺少实际独立审查证据时保留对应待验。

mainAgent 通过宿主实际提供的工具委派；Skill 自身不启动进程或 Agent。记录真实执行方式，不宣称未发生的并行。

### 自定义 Agent 缺失时的默认路径

自定义 Agent 只是增强项，不是任何交付阶段的运行依赖。按当前宿主实际暴露的能力和角色选择执行者，不假设存在统一的角色注册/查询 API，也不要求扫描私人配置或先安装角色。

| 实际条件 | 执行路径 |
|---|---|
| 专业角色已配置、当前可调用且权限适用 | 可选用该角色执行对应 Skill，也可继续使用通用执行者 |
| 用户未配置、平台不支持自定义 Agent，或专业角色未被发现/无法调用；通用 subAgent 可用 | 直接委派通用 subAgent，提供本节职责、本次完整输入及对应 Skill 入口，不依赖专业 prompt 已安装 |
| 当前没有可用子 Agent，但 mainAgent 能读写授权文件并执行必要命令 | mainAgent 按依赖顺序兼任阶段执行者；已有可用独立会话时也可分配相同输入 |
| 所需执行能力、权限或验收资源确实缺失 | 只记录受影响范围及解除条件，继续其他可执行工作 |

### 可选专业角色的配置

本仓库以 `agents/` 保存可移植 prompt 源文件，以 `skills/` 保存项目 Skill 源文件，不维护 IDE 专属发现目录。不同宿主的自定义 Agent 配置位置和格式按其当前文档确认；这些 Markdown 文件没有统一的自动导入协议，coordctl 不负责安装或启动 Agent。

| 可选角色 | Prompt 源文件 | 使用的 Skill |
|---|---|---|
| 需求与技术方案 Agent | [requirement-design-agent.md](../../../agents/requirement-design-agent.md) | `requirement-analysis` / `technical-design` |
| 任务技术评审 Agent | [task-review-agent.md](../../../agents/task-review-agent.md) | `task-review` |
| 集成验收 Agent | [integration-validation-agent.md](../../../agents/integration-validation-agent.md) | `integration-validation` |

由公开入口在用户要求配置专业角色时调用本小节。宿主支持时按下列步骤配置：

1. 在宿主支持的 Agent 配置中映射源文件的名称、调用描述和“Agent 指令”；核实工具及写入权限，模型沿用宿主默认。配置方式未确认时沿用通用执行者，不把文件复制成功当作已注册。
2. 每次委派提供本项目绝对 `KIT_DIR` 和适用指令入口，保证执行者可以读取项目 Skills 与材料。安装后的 prompt 不依赖安装目录的相对路径，也不假设自动继承主会话历史或 AGENTS。
3. 更新源 prompt 后同步已安装配置；更新 Skills 后核对安装角色实际读取的项目来源。保留源版本或内容摘要，避免旧安装副本与当前流程矛盾。
4. 分别确认配置已保存、宿主已发现角色和代表任务的行为。只有实际启动并观察过才能报告行为已验证；未验证阶段如实保留。

## 2. 提供完整调用输入

准备调用时只读本次阶段的输入小节或模板，按已有事实组织宿主调用；收取结果时再按第 4 节核对对应输出。续接复用固定材料，更新本轮范围和可变事实，不另存执行计划或状态。

| 阶段 | 输入约定 | 返回约定 |
|---|---|---|
| 需求分析 | [调用输入](../../requirement-analysis/SKILL.md#调用输入) | [返回结果](../../requirement-analysis/SKILL.md#返回结果) |
| 技术设计 | [调用输入](../../technical-design/SKILL.md#调用输入) | [返回结果](../../technical-design/SKILL.md#返回结果) |
| 仓库准备（mainAgent 直接执行） | [模板输入](../../repository-preparation/assets/preparation_template.md#输入) | [模板输出](../../repository-preparation/assets/preparation_template.md#输出) |
| 单仓编码 | [任务调用模板](../../task-execution/assets/task_input_template.md) | [返回结果](../../task-execution/SKILL.md#返回结果) |
| 任务技术评审 | [调用输入](../../task-review/SKILL.md#调用输入) | [返回结果](../../task-review/SKILL.md#返回结果) |
| 集成验收 | [调用输入](../../integration-validation/SKILL.md#调用输入) | [返回结果](../../integration-validation/SKILL.md#返回结果) |

调用涉及已完成任务的修复或上游输入时，先按[当前交付修订](recovery_and_corrections.md#1-历史任务与当前交付)核实本轮固定修订、有效决定及对应批准、评审、验证和获取证据，再交接实际记录入口。

修复委派一次提供原失败、完整本轮差异、影响范围、必要调用方、已核验输入及证据入口，明确本次必须核查的内容和返回位置。接收者已有且未变化的输入可直接沿用；新会话提供可复核的路径与结论，不假定继承主会话。评审调用同时明确固定候选、独立性和 task-review 的返回约定，只有新问题或实际输入缺口才补充往返。

派发新增或改变关键行为的任务前，核对确认需求或有效决定及实际源码，引用必改行为、现有保障、可复用入口和具体缺口；复用仍成立的依据，将未核实假设与确认验收条件分开。涉及持久化恢复时，交接关键时序及失败窗口的依据。

本轮有非标准材料、额外限制或辅助验证安排时，补充具体用途、范围、运行条件及预计开销；写入和资源分配按第 3 节处理。

## 3. 保持写入与状态边界

委派前核对文档或 worktree 的现有 writer 及实际占用，为本轮写入指定唯一执行者，在宿主调用中明确与授权相符的工具和可写范围。

有运行或历史证据需求时，按[分配位置与组织尝试](../../_shared/references/artifact_management.md#2-分配位置与组织尝试)分配证据及运行资源，补入相应调用。位置缺失时先恢复既有记录，再补必要分配。

更换执行者或移交协调权前，证明旧执行者已停止，并核对未完成范围及真实结果，沿用持久 owner 和已完成步骤；会话名、超时或口头“完成”不足以证明停止。调用失败时先核实 Agent 是否已启动或产生文件、Git、CLI 副作用，结果未明时不并派另一个 writer。

核验冻结候选时保持该输入不变，修订交指定 writer 完成后再复核。

## 4. 返回结果与反馈

接收结果时，按第 2 节对应的返回约定和[交接材料核查](../../_shared/references/artifact_management.md#5-交接材料核查)核对实际材料与状态；将需用户决定的事项集中组织确认，将新缺陷、输入变化或证据缺口交所属阶段 writer 处理。材料齐备时直接推进当前协调步骤；反馈集中指出需修正的事实、受影响范围及缺失证据，不为同一结论的重复摘要或换一种报告格式增加往返。

接收任务技术评审稿时，逐份打开实际用户稿，对照[评审模板](../../task-review/assets/review_template.md)检查章节和顺序，并核对改动表与完整 diff 一致、当前结论没有混入历史、重要失败和限制没有遗漏、必要证据可打开。读者应仅凭正文知道改了什么、还有什么问题、证据支持什么及去哪里看代码。未通过的稿件交原 writer 整理后复核，再请求用户 Review；不能用会话摘要代替稿件核查。会话中的交审说明也按相同顺序。
