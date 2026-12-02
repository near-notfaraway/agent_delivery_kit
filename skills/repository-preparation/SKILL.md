---
name: repository-preparation
description: Internal Agent Delivery Kit repository preparation stage. Read when the Kit routes preparation or recovery for a confirmed design, or the user explicitly requests this Kit stage. Verifies baselines and prepares or reuses authorized worktrees.
---

# 仓库准备

将已确认方案中的授权仓库准备为可开发、可恢复的工作区。输出真实基线和准备证据，不生成执行任务图、不启动编码 Agent。

在完整交付中由 mainAgent 直接执行，按 [delivery-flow 的仓库准备入口](../delivery-flow/SKILL.md#5-调用仓库准备)核对输入及写入边界；准备证据形成后，由 mainAgent 以协调者身份同步整体记录。

## 1. 恢复输入与阶段

读取适用 `AGENTS.md`、已确认 `requirement.md` / `design.md`、已有准备记录和用户授权；按[交付入口判定](../delivery-flow/SKILL.md#2-定位交付入口并判定新建或恢复)核实交付身份。独立使用本 Skill 不授权创建任务图、调度或修改整体状态。

必要输入为需求目录、需求分支、各仓库职责与源路径、确认版本及授权范围。技术设计未确认时仅做只读核查，不创建 worktree。恢复已有需求沿用其位置、分支与确认，不能因缺少新版模板而重建。

按仓库区分授权修改、只读参考、外部团队负责。只准备授权修改仓库。需求名与分支按协调流程校验，路径使用绝对路径，创建目录前核对父目录和已有目标身份。

读[产物分类](../_shared/references/artifact-management.md#1-创建前先分类)的准备证据、工作区及运行资源条目。使用既有准备入口；需要创建 runtime 时读其第 2、4 节。逐仓事实写入一个准备入口，协调者据此同步 delivery.json，不另建准备 JSON 或逐仓报告。

## 2. 核实每个仓库的来源

读取源仓库的指令、`git status --short`、`git worktree list --porcelain`、配置远端及相关引用。未提交代码不属于基线；只读分析修订不自动成为开发基线。

默认使用该仓库 `refs/heads/master`。master 缺失或无法满足确认方案的基线要求时，保存证据，暂停该仓库并由协调者向用户确认有效来源。不能自行替换为 `HEAD`、当前功能分支、`main` 或发布分支。

用户指定替代分支时，在该仓库本地及配置远端核实，必要时 fetch。仍无法解析时保留该仓库阻塞和所需来源信息，继续其他仓库；已有可解析来源的授权不重复请求，也不扩展到其他仓库。

创建前记录确切 ref、完整不可变 commit、来源授权及与分析修订的差异；差异影响确认设计时交回协调者处理。不能把浮动分支名当作固定基线。

## 3. 创建或复用需求 worktree

默认位置为 `<需求目录>/repos/<仓库别名>`。来源已核实、分支未存在且目标未占用时，在该源仓库执行：

```bash
BASE_COMMIT="$(git -C "$SOURCE_REPO" rev-parse --verify "$BASE_REF^{commit}")" &&
git -C "$SOURCE_REPO" worktree add -b "$BRANCH" "$WORKTREE_PATH" "$BASE_COMMIT"
```

变量替换为已核实值。需求分支不能与源分支同名。命令失败先检查实际 worktree 和分支是否已创建，不盲目重放。

分支已存在且未占用时，验证需求身份、历史与记录基线后执行 `git worktree add "$WORKTREE_PATH" "$BRANCH"`。目标 worktree 已存在时，核对真实源仓库、分支、基线、HEAD、未提交代码和占用者后复用，不再次创建。

需求内修复默认复用原工作区；修复已完成任务时，按[已完成任务的修复](../delivery-flow/references/recovery-and-corrections.md#2-已完成任务的修复)核对能否复用原工作区，或是否需要在归档后重建。

非 Git 源目录、身份不符的非空目标、分支被其他 worktree 占用或基线不能证明时保存冲突，不使用 `--force`、删除目录、重置分支或初始化 Git 来绕过。

已核实的环境限制确需本地镜像等支撑资源时，记录真实源、基线、Git 元数据引用和保留条件。承载正式 worktree 的支撑镜像属于仓库资源，不因名字含 mirror 或位于临时位置而可直接清理；新增或变更隔离方式仍需满足现有授权和基线规则。

用户明确纠正干净且未开发 worktree 的基线时，核对其没有额外提交，保留旧分支作为备份，再按实际授权处理；已有实现或额外提交必须保留。删除、重置等动作仍需明确授权，不能由基线纠正推导任意丢弃工作权限。

## 4. 核查可执行环境

按[执行前核查](../_shared/references/validation-and-evidence.md#1-执行前核查)读取工具链、模块或 lockfile、初始化和脚本，确认外部目标与隔离条件。记录实际依赖获取条件和必需命令；执行检查时按其第 5 节保存实际结果，有基线失败或必需检查未运行时再读第 4 节。构建输出使用需求独立目录，不覆盖活跃源码、服务或协调器二进制。

环境未就绪不需要销毁成功 worktree；记录其准备事实与验证阻塞，交给协调者判断当前阶段是否可推进。业务验收和检查例外不能由本 Skill 自动批准。

## 5. 交付准备结果

按[仓库准备模板](assets/preparation_template.md)将各仓结果汇总到现有入口，默认 `validation/preparation.md`。

部分成功逐仓保存，重试只处理未完成部分。所有授权修改仓库的来源、基线、分支、worktree 与写入占用均核验成功后，返回“仓库就绪”；该结论不表示测试或验收通过。执行环境缺口单独列明受影响任务及解除条件，协调者按 delivery-flow 第 3 节决定状态。

协调者据结果更新 `delivery.json.repositories` 及阶段，然后生成控制材料。目录存在、命令已发出或部分仓库成功都不能作为全部准备完成依据。

返回前完成产物管理的交接核查，结果写入同一准备入口。

> 为这个已确认方案准备仓库。逐仓核对 master 或用户授权的替代基线，复用符合记录的需求 worktree，保存固定修订和阻塞证据，不启动编码。
