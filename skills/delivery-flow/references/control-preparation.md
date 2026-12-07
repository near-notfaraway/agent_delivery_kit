# 控制文件初始化

仅由 mainAgent 在全部授权修改仓库已就绪、进入 `preparing_control` 后执行。初始化部分成功时，先按[部分成功后的恢复](recovery-and-corrections.md#3-部分成功后的恢复)核对已有记录和实际副作用，仅补未完成步骤。

创建 `CONTROL_DIR`：

1. 核对根目录最新需求、方案及其有效确认，直接引用正文绝对路径和确认版本；确认时间、依据与关键变更保存在整体记录及原文维护信息中，不在控制目录复制正文或按版本保存全文快照。
2. 根据确认方案生成 `execution.md`，写清绝对路径、确认版本、需求验收/模块/验证用例与任务的对应关系、依赖原因、仓库边界、验证命令和交接要求。按[核定里程碑](task-execution.md#编码前核定里程碑)为各任务划分初始里程碑，确定目标、验收边界及检查时点。使用实际名称或已有编号，不要求人工评审稿先提供编号映射表。
3. 从 [`templates/project.template.json`](../../../templates/project.template.json) 生成 `project.json`，保留 `version: 1`。根据实际方案生成任务，不复制 README 的示例任务图。
4. 每项任务填写唯一 `id`、唯一授权 worktree 的绝对路径 `repo`、`title`、`objective`、`acceptance`、`handoff_requirements`、`depends_on` 和初始 `status: pending`。一个仓库只有一个任务时，`id` 直接使用仓库别名，`title` 以仓库名开头；同一仓库确有多个任务时，使用 `<仓库别名>-<范围>`，并在标题中保留仓库名。不要只用 `contract`、`core`、`forwarding` 等抽象能力名隐藏任务对应的仓库。不添加整体阶段、审批或 Agent 调度字段。
5. 检查任务 ID 唯一、引用存在、无自依赖或环、仓库授权正确，且方案范围被完整覆盖。同一 worktree 的多个写任务用依赖或协调调度串行化。
6. 验收须包括符合设计、必要代码 Review、仓库要求的检查与相关测试；交接须包括接口/数据契约、不可变修订、可消费的固定依赖/产物及解析验证、兼容及下游使用方式。准备时读[执行前核查](../../_shared/references/validation-and-evidence.md#1-执行前核查)中涉及的验证条件及[可消费交接](../../_shared/references/validation-and-evidence.md#3-可消费交接)。
7. 在 `KIT_DIR` 为本需求构建独立 CLI，不覆盖活跃二进制。使用 Go 默认缓存或本会话明确配置的 `GOCACHE`，沿用已有资源记录，并将实际缓存位置和配置提供给后续执行者：

```bash
go build -o "$CONTROL_DIR/bin/coordctl" ./cmd/coordctl
```

设置 `COORD="$CONTROL_DIR/bin/coordctl"`、`PROJECT="$CONTROL_DIR/project.json"`、`DELIVERY="$DELIVERY_DIR/delivery.json"`，将实际路径提供给执行者。整体记录的 `control` 登记该任务图；`claim`、`complete`、`skip` 同时传入 `--delivery "$DELIVERY"`。用 `status --delivery "$DELIVERY" --project "$PROJECT"` 检查 `graph_issues` 并核对任务范围；旧 CLI 没有 `status` 时，用 `summary` 和逐任务 `context` 核对。文档确认真实性、授权范围和证据质量仍由协调者判断。

命令、字段和退出码查询 [CLI 文档](../../../docs/cli.md)，阶段执行与门禁以 [delivery-flow](../SKILL.md) 及相关执行约定为准。

控制文件初始化后，任务状态通过 CLI 修改。不要将真实活跃 `project.json` 或 `decisions.jsonl` 当成开发/测试夹具。检查通过后进入 `control_ready`。

准备脚本只实现本次初始化时放本次 runtime；结果写入既有准备/控制验证入口，不要求每个需求另建初始化报告、准备 JSON 或记录脚本。状态写入辅助必须遵循[写入与去重](recovery-and-corrections.md#4-写入与去重)，不把一次性脚本作为可盲目重跑的标准工具。
