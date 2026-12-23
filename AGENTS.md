# Agent Delivery Kit 开发指南

本仓库包含交付 Skills、文档模板和 Go CLI `coordctl`。项目定位和使用方式见 [README](README.md)，本文件用于工具包自身的代码、Skills、模板和文档维护。

## 适用范围

接到业务需求的实现或续接请求时，先按[入口 Skill 的请求判定](skills/agent-delivery-kit/SKILL.md#判定本次请求)路由。需求交付遵守需求级指令和业务仓库规则；本文件的工具链、开发和测试要求只适用于工具包自身维护。

## 代码结构

```text
coordctl/                            Go 模块、命令入口和 CLI 测试
coordctl/internal/delivery_control/  交付记录、任务图、证据检查、文件锁和持久化
coordctl/internal/delivery_stage/    整体交付阶段、跳转规则和门禁编排
skills/                     安装入口、交付流程、阶段指令和模板
skills/_shared/             跨阶段共享参考及评审证据脚本
agents/                     可选专业角色的提示词
docs/                       CLI 参考和 README 配图
```

## 按改动定位入口

- 改命令、参数、输出或退出码：从 [`coordctl/main.go`](coordctl/main.go) 的 `run` 入手，同时检查 [`main_test.go`](coordctl/main_test.go) 和 [CLI 参考](docs/cli.md)。
- 改任务图初始化：看 [`job_init.go`](coordctl/internal/delivery_control/job_init.go) 和[控制准备](skills/delivery-flow/references/control_preparation.md)。改任务认领、依赖或状态存储：看 [`store.go`](coordctl/internal/delivery_control/store.go)、[`gates.go`](coordctl/internal/delivery_control/gates.go) 及对应测试。涉及任务图格式时，核对现有 version 1 文件和[控制文件字段](docs/cli.md#控制文件字段)。
- 改整体阶段或合法跳转：先看 [`rules.go`](coordctl/internal/delivery_stage/rules.go)。阶段的进入、离开检查登记在该阶段，只对指定路径生效的检查登记在那条边上；相关证据通过 [`delivery_stage_adapter.go`](coordctl/internal/delivery_control/delivery_stage_adapter.go) 提供。改状态查询或持久化看 [`status.go`](coordctl/internal/delivery_control/status.go)、[`status_revision.go`](coordctl/internal/delivery_control/status_revision.go) 和 [`delivery.go`](coordctl/internal/delivery_control/delivery.go)。同时核对 CLI 测试、[整体交付状态机](docs/delivery-state-machine.md)和[整体交付记录](skills/delivery-flow/references/delivery_records.md)。
- 改评审证据工具：看 [`review_evidence.py`](skills/_shared/scripts/review_evidence.py)、[`review_scope.py`](skills/_shared/scripts/review_scope.py)、同目录回归测试及[证据冻结与核验](skills/_shared/references/evidence_freezing.md)。
- 改安装或初始化：看[入口 Skill](skills/agent-delivery-kit/SKILL.md) 和 README 的「快速开始」。
- 改阶段执行：从 [delivery-flow](skills/delivery-flow/SKILL.md) 定位阶段 Skill、参考和模板。[控制准备](skills/delivery-flow/references/control_preparation.md)负责协调者的任务规划与初始化；[任务执行](skills/task-execution/SKILL.md)及其[调用模板](skills/task-execution/assets/task_input_template.md)负责编码 writer 的执行步骤与输入。
- 改评审或验收：[task-review](skills/task-review/SKILL.md)负责任务固定差异、方案及需求约束和代码逻辑；[integration-validation](skills/integration-validation/SKILL.md)负责需求功能场景、验收路径与运行版本。核对各自模板、角色 prompt 和协调入口。
- 改跨阶段规则：核对实际调用点，按下文的规则归属维护。正文同步由指定 writer 执行，整体记录由协调者维护，职责见[委派约定](skills/delivery-flow/references/agent_delegation.md)。
- 改需求级指令或专业角色：分别核对[通用 AGENTS 模板](skills/delivery-flow/assets/AGENTS_template.md) 或 [`agents/`](agents/) 和[角色配置](skills/agent-delivery-kit/references/optional-agent-setup.md)，并核对受影响的阶段与委派约定。

## 本地开发

使用 Go 1.23 或兼容工具链，在当前工作树开发即可。构建和试运行按 [README 的构建说明](README.md#构建并试运行-cli)执行。`workspaces/` 存放本地交付材料，已被 Git 忽略。

### 状态与写入入口

任务图（新交付为 `control/job.json`）由 CLI 创建和更新，`decisions.jsonl` 由 CLI 追加；`delivery.json` 中的整体进度和确认记录由协调 Agent 决定，并统一通过 `coordctl delivery-update` 写入。所有写入者使用目标文件名加 `.lock` 的锁，不自选锁名或直接覆盖记录。

## 测试

测试使用临时目录和虚构数据。迭代时先跑受影响的包；交接 Go 改动前，在仓库根目录对最终修订运行：

```bash
go -C coordctl test ./... -count=1
go -C coordctl vet ./...
```

评审证据脚本的回归入口见 [README](README.md#构建并试运行-cli)。

只改文档或 Skills 时，检查格式、相对链接及章节锚点，核对 README、CLI 参考、角色 prompt 和模板中受影响的说明。可运行示例变更时，验证受影响的示例。

面向人的文档可用合适的工具润色；对照原稿核实事实、约束和确认状态未变，重组后核对编号及图表。发现事实缺口或矛盾，交规则所属阶段处理。

沙箱中运行构建或测试后，按[临时资源生命周期](skills/_shared/references/artifact_management.md#4-临时资源生命周期)核对本轮产物的回收结果。

## 规则维护

### 修改前核对依据

新增或修改规则前，对照相关入口、参考和模板，按含义查找已有约定，不只匹配文字；已有规则就更新原处。同步调用方时，逐项判断其输入、动作或权限是否实际变化；已有引用能承接的直接沿用，只调整确有变化的调用、引用或模板填写提示，不以“保持一致”或“同步规则”为由逐文件追加同义说明。提出判断时说明事实依据和前提。用户追问时先复核原判断，改变结论须指出新事实、需求变化或原推理错误。

### 规则归属与语义去重

- 同一规则的完整条件和例外只在负责该决定的位置定义。交付前逐句核对本次改动所在正文的职责、权限、限制和步骤，按含义归并到对应决定；同义表述合并到最合适的一处，其他位置只保留新增条件、例外或恢复动作，不以措辞不同或强调为由重复。
- Skill 正文承载本阶段的执行步骤和判断依据，协调入口负责路由与整体状态。多个阶段执行同一动作并采用同一套判断时，将完整规则放在 `skills/_shared/references/`；多个阶段只需消费某一阶段提供的交接输出时，输出规则仍由该阶段维护。
- 修改 Skill 正文或模板时，交稿前对照两边受影响的小节，即使另一边未改动。逐条判断删去一处会丢什么：结构和填写提示留在模板，执行步骤和判断依据按上条归属。交付时用一句话说明本轮最关键的归属决定。
- 从执行者的输入、动作和产出描述职责，只在实际权限或交接方式不同时区分 mainAgent、subAgent 等角色。明确正文及必要资源的可写范围；其他阶段的正文修订交对应 Skill，不因同一 Agent 兼任而扩大当前 Skill 的权限。

### 引用边界与按需读取

- Skill 及其参考默认引用本包或 `_shared` 的参考。跨 Skill 引用仅限交接输入、输出相关的规则，说明所需材料、格式、版本与状态要求，以及可消费和交接条件；引用对方明确提供的输入输出小节或调用模板。阶段入口只用于定位交接对象，不能据此读取其他阶段的内部执行、判断、审批或恢复流程。仅说明其他阶段职责时直接写明交接对象和事项。共享参考指向归属阶段时也遵循这一边界。
- 引用写清触发条件、要读的小节及所支持的判断，不复述完整规则。同文档内的引用应帮助执行当前步骤或作出判断；仅提示回看相邻内容的引用省略。父节包含条件子节时，明确本次需读的父节正文与按条件读取的子节，不将父节引用作为整节预读要求。普通导航不构成读取要求，不沿链接递归预读。

### 术语与现行约定

- 同一概念在标题、正文、引用及调用方中使用同一术语；含义不同的概念明确区分。术语或适用范围变更时，从定义处反查直接引用及相关说明，核对阶段 Skill、模板、角色提示和读者文档的含义一致，不能只改标题或链接文案。例如，文档同步中的「文档」指同步对象，「正文」指其中的内容。
- 规则正文描述当前有效约定。移除字段、文件或流程后，当前执行已不再依赖的内容不逐项追加“不再生成”“不再维护”“恢复时忽略”等停用声明；只有仍需实际执行兼容、迁移或恢复处理时，才在对应判断步骤说明必要动作。单纯变更历史留在已有修订记录中。

### 拆分、移除与交付核查

- 阶段专有的扩展内容或条件触发步骤放在本包参考中；一两句能说清的内容直接写在执行处。整理或拆分规则时，依次核定职责与重复边界、实际消费者及独立读取需求、拆分后能否完整支持一个动作及引用是否连贯，再选择满足该结构的最小完整改动。精简以消除重复、理顺职责为目的，行数、文件数、链接数或改动量不能单独决定是否拆分。
- 移除失去现行用途的参考文件或段落。没有 Markdown 入链只是线索；删除前还要核对命令、模板、默认读取路径、独立安装入口和恢复流程，处理受影响的链接与锚点。历史记录中的旧称和实际执行事实保留。
- 不为重复说明或单纯跳转保留文件或小节。整理前后核对进入条件、权限、例外、确认和恢复步骤是否完整；交付前检查受影响的引用和旧口径，含可独立安装或复制的入口。

## 问题记录

使用本工具包实现业务需求时，按根目录 [PROBLEMS.md](PROBLEMS.md) 的记录口径登记已核实的问题及发生次数，供后续分析高频问题。
