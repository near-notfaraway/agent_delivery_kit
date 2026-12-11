# 控制文件初始化

由 mainAgent 在 `preparing_control` 使用。开发中细化里程碑只用第 1 节。

## 1. 核定任务与里程碑

从确认方案提取逐仓任务、依赖和验收边界，核对准备记录中的唯一授权 worktree 与固定开发基线。一个任务可以分多个里程碑，简单任务或小修复可以只有一个，不机械按文件或函数拆分。

mainAgent 按任务复杂度、行为边界和验证条件确定初始划分：

- 所有里程碑合计覆盖完整任务；每轮写明名称、目标、范围、前置、可观察的验收条件和必需检查。
- 将持久化副作用、任务重放或终态涉及的关键失败窗口安排在相关里程碑首轮验证，保留整项任务的最终检查和下游交接时点。
- 里程碑只安排开发与评审顺序，不构成业务或环境差异。共性实现被划分割裂时调整边界，不为排期制造临时分支或类型特例。
- 方案内划分无需单独审批；范围、契约或验收变化按设计偏离流程确认。

计划及当前续接位置统一保存在 `control/execution.md`；审查、用户确认和验证事实留在各自所属入口并引用，不另建里程碑状态文件或任务图字段。后续执行者只读核查后可提出细化建议，mainAgent 核定并更新此入口。

## 2. 生成并核验控制材料

创建 `CONTROL_DIR`：

1. 核对根目录最新需求、方案及其有效确认，直接引用正文绝对路径和确认版本；确认时间、依据与关键变更保存在整体记录及原文维护信息中，不在控制目录复制正文或按版本保存全文快照。
2. 根据确认方案和第 1 节生成 `execution.md`，写清绝对路径、确认版本、需求验收/模块/验证用例与任务的对应关系、依赖原因、仓库边界、逐仓里程碑、验证命令和交接要求。使用实际名称或已有编号，不要求人工评审稿先提供编号映射表。
3. 从 [`templates/project_template.json`](../../../templates/project_template.json) 生成 `project.json`，保留 `version: 1`。根据实际方案生成任务，不复制 README 的示例任务图。
4. 每项任务填写唯一 `id`、唯一授权 worktree 的绝对路径 `repo`、`title`、`objective`、`acceptance`、`handoff_requirements`、`depends_on` 和初始 `status: pending`。一个仓库只有一个任务时，`id` 直接使用仓库别名，`title` 以仓库名开头；同一仓库确有多个任务时，使用 `<仓库别名>-<范围>`，并在标题中保留仓库名。不要只用 `contract`、`core`、`forwarding` 等抽象能力名隐藏任务对应的仓库。不添加整体阶段、审批或 Agent 调度字段。
5. 检查任务 ID 唯一、引用存在、无自依赖或环、仓库授权正确，且方案范围被完整覆盖。同一 worktree 的多个写任务用依赖或协调调度串行化。
6. 验收须包括符合设计、必要代码 Review、仓库要求的检查与相关测试；从确认方案、仓库指令和准备记录确定检查命令、运行条件及执行时点。交接须包括接口/数据契约、不可变修订、可消费的固定依赖/产物及解析验证、兼容及下游使用方式；涉及固定依赖或产物时，读[可消费交接](../../_shared/references/validation.md#3-可消费交接)第 3 节的合同与证据要求，写入任务交接条件。
7. 在 `KIT_DIR` 为本需求构建独立 CLI 前，按[执行前核查](../../_shared/references/validation.md#1-执行前核查)第 1 节正文中适用本次构建的要求核对运行条件。构建不覆盖活跃二进制；使用 Go 默认缓存或本会话明确配置的 `GOCACHE`，沿用已有资源记录，并将实际缓存位置和配置提供给后续执行者：

```bash
go build -o "$CONTROL_DIR/bin/coordctl" ./cmd/coordctl
```

设置 `COORD="$CONTROL_DIR/bin/coordctl"`、`PROJECT="$CONTROL_DIR/project.json"`、`DELIVERY="$DELIVERY_DIR/delivery.json"`，将实际路径提供给执行者。整体记录的 `control` 登记该任务图；`claim`、`complete`、`skip` 同时传入 `--delivery "$DELIVERY"`。用 `status --delivery "$DELIVERY" --project "$PROJECT"` 检查 `graph_issues` 并核对任务范围；旧 CLI 没有 `status` 时，用 `summary` 和逐任务 `context` 核对。文档确认真实性、授权范围和证据质量仍由协调者判断。

命令、字段和退出码查询 [CLI 文档](../../../docs/cli.md)。

控制文件初始化后，任务状态通过 CLI 修改。不要将真实活跃 `project.json` 或 `decisions.jsonl` 当成开发/测试夹具。

准备脚本只实现本次初始化时放本次 runtime；结果写入既有准备/控制验证入口，不要求每个需求另建初始化报告、准备 JSON 或记录脚本。状态写入辅助必须遵循[写入与去重](recovery_and_corrections.md#4-写入与去重)，不把一次性脚本作为可盲目重跑的标准工具。
