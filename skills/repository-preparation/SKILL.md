---
name: repository-preparation
description: Verifies baselines and prepares authorized worktrees. Use when the Delivery Kit routes repository preparation or recovery, or the user requests this Kit stage.
---

# 仓库准备

准备执行者核实逐仓来源，准备需求工作区，核查环境并交回证据。完整交付由协调者直接执行本 Skill；阶段状态、`delivery.json.repositories` 和控制初始化由协调者在 `delivery-flow` 中处理。

## 1. 接收并核对输入

按[仓库准备输入](assets/preparation_template.md#输入)接收本轮信息，并实际读取所引用的材料和适用指令。核对需求身份与逐仓信息，恢复时沿用已核实的位置及分支。缺项先从已有材料查找；仍无法核实或身份有疑点时，交协调者核实并说明影响，独立可做的只读核查继续。

需求或技术方案尚未确认时，仅做只读核查。区分获准修改、只读参考及外部团队负责的仓库，只为获准修改的仓库准备 worktree。不从分析授权或其他仓库的写入授权推定本仓有权限。

## 2. 核实逐仓来源

核实源仓身份、工作树状态、`git worktree list --porcelain`、配置远端及相关引用。首次准备默认选该仓的本地 `refs/heads/master`。缺失或不能满足确认方案时，记录原因与影响，暂停该仓并交协调者确认；不自行改用 `HEAD`、`main` 或其他分支。

替代来源须有覆盖该仓的授权。核对指定分支或修订与仓库身份；必要时按授权从已核实的远端获取。对选定来源使用 `git -C "$SOURCE_REPO" rev-parse --verify "${BASE_REF}^{commit}"` 得到并记录完整 commit，同时保留确切引用及授权依据。未提交代码不进入基线，分析修订也不自动成为基线；二者与选定基线的差异影响方案时，先交协调者核对。

归档后重建工作区时，核对输入中重建修订的仓库归属与可获取性，以其为重建起点，不使用首次准备的默认来源；沿用历史记录，另记本次重建起点及核验依据。

## 3. 创建或复用 worktree

默认目标见[产物分类](../_shared/references/artifact_management.md#1-创建前先分类)中的「正式业务工作区」，已有需求沿用已核实的工作区。创建前按同节的路径规则核对目标。用 `git check-ref-format --branch` 检查需求分支，核对它与源分支不同；使用绝对路径和已验证的完整 commit。

准备工作区或核查执行环境前，按[写入前准备产物](../_shared/references/artifact_management.md#2-写入前准备产物)的父节正文核对本轮的材料及资源需求。

| 实际情况 | 处理 |
|---|---|
| 需求分支不存在，目标未占用 | 从第 2 节固定的 `BASE_COMMIT` 创建分支及 worktree。 |
| 需求分支已存在但未被 worktree 占用，目标可用 | 先证明分支属于本需求、当前提交沿用记录基线；归档重建还须核对分支 tip 等于已核实的重建起点。核验后挂载现有分支，不重建或移动分支。 |
| 目标已有 worktree | 核对其注册关系和源仓身份、分支、固定基线、HEAD、未提交改动及实际占用（含 writer 和活跃验证）。确认属于本需求且不存在冲突才复用，保留已有工作。 |

新建分支：

```bash
git -C "$SOURCE_REPO" worktree add -b "$BRANCH" -- "$WORKTREE_PATH" "$BASE_COMMIT"
```

挂载已核验且未占用的分支：

```bash
git -C "$SOURCE_REPO" worktree add -- "$WORKTREE_PATH" "$BRANCH"
```

命令结束后核对分支引用、worktree 注册、目标 HEAD 和工作树状态。即使命令报错，也先查分支、目录和注册是否已产生。仅有分支时按已存在分支的条件处理；若已有匹配的 worktree，核实检出状态、实际占用和失败步骤，再补未完成部分。分支与 HEAD 正确不代表检出后的 hook 已成功。目录残留且身份或完整性不明时，记录冲突并暂停该仓，不盲目重放命令。

非 Git 源、身份不符的非空目标、分支被其他 worktree 占用、基线不可证实或独占条件不成立时，保留现场。不用 `--force`、删除目录、重置分支或初始化仓库绕过冲突。

用户明确纠正尚未开发的干净 worktree 基线时，先核对未提交改动、额外提交和占用，保留旧分支作为备份，再按实际授权处理；已有实现或额外提交必须保留。删除或重置须有明确授权。

环境确需本地镜像支撑时，核对隔离方式和现有授权，记录真实源、固定基线、Git 元数据引用及保留条件。承载正式 worktree 的镜像属于仓库资源，即使位于临时目录，也不作为本轮临时资源清理。

## 4. 核查执行环境

默认从仓库指令、模块或 lockfile、已有构建/测试入口和确认方案中，只读核对所需工具链、依赖获取方式、必要外部条件及其可用情况。记录环境缺口和对后续任务的影响，供控制准备确定执行条件。

为核实具体环境条件而需运行构建或检查命令时，先确定检查目的，再按[执行前核查](../_shared/references/validation.md#1-执行前核查)父节正文判断能否执行。创建或回收 runtime 时查[临时资源生命周期](../_shared/references/artifact_management.md#4-临时资源生命周期)中相应步骤；运行后按[关联运行证据](../_shared/references/evidence_freezing.md#3-关联运行证据)保存实际结果及被测输入。

## 5. 交回准备结果

按[仓库准备输出](assets/preparation_template.md#输出)将逐仓事实汇总到既有入口，默认 `validation/preparation.md`。所有获准修改的仓库均完成来源、基线、分支、worktree 和占用核验后，才返回仓库全部就绪。

一仓受阻时继续已具备条件的其他仓库，保留成功项；对未完成项注明影响的任务和解除条件。返回前按[交接材料核查](../_shared/references/artifact_management.md#5-交接材料核查)核对本轮证据和资源处理结果，在同一入口交回协调者。
