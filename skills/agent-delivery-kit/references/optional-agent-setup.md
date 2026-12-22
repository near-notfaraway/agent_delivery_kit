# 配置可选专业角色

仅在用户要求配置时，从已核验的 `KIT_DIR` 读取本页。本仓库在 `agents/` 保存可移植的角色 prompt，在 `skills/` 保存项目 Skill，不维护 IDE 专属发现目录。按宿主当前文档确认配置位置和格式；这些 Markdown 文件没有统一的自动导入协议，`coordctl` 不安装或启动 Agent。

| 可选角色 | Prompt 源文件 | 使用的 Skill |
|---|---|---|
| 需求与技术方案 Agent | [requirement-design-agent.md](../../../agents/requirement-design-agent.md) | `requirement-analysis` / `technical-design` |
| 任务技术评审 Agent | [task-review-agent.md](../../../agents/task-review-agent.md) | `task-review` |
| 集成验收 Agent | [integration-validation-agent.md](../../../agents/integration-validation-agent.md) | `integration-validation` |

1. 在宿主支持的 Agent 配置中映射源文件的名称、调用描述和「Agent 指令」。核实工具及写入权限，模型沿用宿主默认。宿主需要用户点击时，指出具体操作；配置方式未确认时沿用通用执行者。
2. 确认安装后的 prompt 能根据委派输入定位项目 Skill 与适用指令，不依赖安装目录的相对路径，也不假定继承主会话历史或 AGENTS。
3. 更新源 prompt 后同步已安装配置；更新 Skills 后核对角色实际读取的项目来源。保留源版本或内容摘要，避免旧安装副本与当前流程矛盾。
4. 分别核验配置已保存、宿主已发现角色以及代表任务的实际行为。文件复制成功不代表宿主已发现角色；只有实际启动并观察过才能报告行为已验证，其余如实记为未验证。
