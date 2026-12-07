# Agent Delivery Kit 开发指南

这是一个 Go CLI 和一组交付 Skills。初次接手先看 [README](README.md)。

本文件只约束工具包自身的代码、Skills、模板和文档维护，不启动需求交付流程。需求交付按需求级指令和业务仓库规则执行，不套用本文件的工具链和测试要求。

## 代码结构

```text
cmd/coordctl/      命令入口和 CLI 测试
internal/control/  任务状态、依赖判断、文件锁和持久化
skills/            安装入口、交付流程、阶段指令和模板
skills/_shared/    跨阶段共享参考规则，按角色和动作读取
agents/            可选专业角色的提示词
templates/         CLI 任务图模板
docs/              CLI 参考和 README 配图
```

**主要入口**

- 改命令、参数、输出或退出码：从 [`cmd/coordctl/main.go`](cmd/coordctl/main.go) 的 `run` 入手，同时检查 [`main_test.go`](cmd/coordctl/main_test.go) 和 [CLI 参考](docs/cli.md)。
- 改任务认领、依赖或状态存储：看 [`internal/control/store.go`](internal/control/store.go) 和 [`store_test.go`](internal/control/store_test.go)。涉及 `project.json` 格式时，核对现有版本 1 文件和[任务图模板](templates/project.template.json)。
- 改整体状态查询或记录写入：看 [`internal/control/status.go`](internal/control/status.go)、[`status_revision.go`](internal/control/status_revision.go) 和 [`delivery.go`](internal/control/delivery.go)，同时核对 CLI 测试、[`delivery_test.go`](internal/control/delivery_test.go) 与 [整体交付记录](skills/delivery-flow/references/delivery-records.md)。
- 改安装或初始化：看 [入口 Skill](skills/agent-delivery-kit/SKILL.md) 和 README 的「快速开始」。改阶段行为时，从 [delivery-flow](skills/delivery-flow/SKILL.md) 定位阶段 Skill、参考文件和模板；控制初始化与单仓执行在其 `references/` 中。
- 改跨阶段规则：在 [`skills/_shared/references/`](skills/_shared/references/) 更新所属规则，核对相关阶段入口；正文同步由指定 writer 执行，整体记录由协调者维护，职责见 [委派约定](skills/delivery-flow/references/agent-delegation.md)。
- 改需求级指令或专业角色：分别检查 [通用 AGENTS 模板](skills/delivery-flow/assets/AGENTS.template.md) 或 [`agents/`](agents/) 及委派约定，保持与阶段 Skill 一致。

`project.json` 是 CLI 管理的任务状态，`decisions.jsonl` 由 CLI 追加；`delivery.json` 中的整体进度和确认记录由协调 Agent 决定，并统一通过 `coordctl delivery-update` 写入。所有写入者使用目标文件名加 `.lock` 的锁，不自选锁名或直接覆盖记录。

## 本地开发

使用 Go 1.23 或兼容工具链，在当前工作树开发即可。构建和试运行按 README 的「构建并试运行 CLI」执行。`workspaces/` 存放本地交付材料，已被 Git 忽略；测试使用临时目录和虚构数据。

## 测试

迭代时先跑受影响的包；交接 Go 改动前对最终修订运行 `go test ./... -count=1` 和 `go vet ./...`。如果 `workspaces/` 下的 Go 源码会被扫到，用包含当前改动、不含该目录的临时副本验证。沙箱中运行构建或测试后，按[临时资源生命周期](skills/_shared/references/artifact-management.md#4-临时资源生命周期)核对本轮产物的回收结果。

只改文档或 Skills 时，检查格式、相对链接及章节锚点，核对 README、CLI 参考、角色 prompt 和模板中受影响的说明。可运行示例变更时，验证受影响的示例。

## 规则维护

- 维护工具包时，按根目录 [PROBLEMS.md](PROBLEMS.md) 汇总共性问题及发生次数，作为迭代依据。
- 维护供人阅读的文档时，按[共用文档润色规则](skills/_shared/references/document-editing.md)核对正文表达。
- 新增或修改规则前，先查相关入口、参考文档和模板是否已有同义约定；已有规则就更新原处。
- 同一规则的完整条件和例外只在负责该决定的位置定义。其他入口只保留当前步骤所需的提示和引用，模板只保留填写提示。
- 阶段职责保留在对应 Skill，跨阶段共用规则放在共享参考中；协调入口负责路由与整体状态，按当前角色和动作引用必要小节，不要求预读全部资料。
- 精简前后核对进入条件、权限、例外和恢复步骤是否都能从原入口找到。交付前检查受影响的引用和旧口径，含可独立安装或复制的入口。
