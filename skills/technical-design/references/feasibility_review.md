# 方案可行性核查与独立复核

## 1. 形成核查清单

方案 writer 从确认需求、目标入口的实际实现和外部依赖中列出影响可行性或契约的必要事实。逐项写明问题、对方案的影响、核查结论和可复核证据，区分交审前必须核清的事实与实施后的常规验证。接口合法性、真实请求及回读、默认行为、身份和权限、配置与部署前提等按实际涉及范围核查，不用固定通用清单代替需求分析。

证据采用正式契约、固定代码修订、当前配置的授权快照或必要的隔离验证；记录来源、适用版本和环境、操作及结果、局限、结论对应的方案位置。核查结果留在来源或验证材料，方案保留影响技术选择的结论和引用。

为已知方案前置阻塞保留稳定 ID，并以同一 ID 纳入核查清单。实施后联调及无关阻塞不纳入方案前置清单。

### 采集本地设计输入

使用本阶段的 [`collect_design_inputs.py`](../scripts/collect_design_inputs.py)（Python 3.9+、Git 2.33+）采集已明确的本地材料。分析开始时可只传 `--repo`；最终稿及证据停止写入后，传 `--design` 和本轮实际使用的 `--evidence` 取得交接摘要。有多个仓库或证据时分别重复对应选项；相对输入按调用时的工作目录解析。

```bash
python3 -B "$KIT_DIR/skills/technical-design/scripts/collect_design_inputs.py" \
  --repo "$BUSINESS_WORKTREE" --design "$DELIVERY_DIR/design.md" \
  --evidence "$CONTRACT_EVIDENCE"
```

脚本只向标准输出返回 JSON：`repositories` 给出实际 worktree 根目录、分支（分离 HEAD 为 `null`）、完整 commit、是否有未提交改动（含未跟踪文件）；`design` 和 `evidence` 给出实际绝对路径和文件字节的 SHA-256。读取失败时返回非零且不输出部分 JSON；核实失败输入后可单独采集其余材料，无法取得的项明确说明。未提交状态只提示本次读取可能包含本地改动，commit 不能标识这些改动的内容。

采集结果用于填写既有分析基线和核查交接，不另建固定的采集报告。完整交付时，方案和证据仍须满足下节的路径及绑定要求。

## 2. 记录结构与一致性

完整交付的核查、复核决定和相应结果按下列结构交接，由协调者登记为 `delivery.json.design_checks`，绑定当前方案。文件摘要按[采集本地设计输入](#采集本地设计输入)取得，身份按实际记录：

```json
{
  "version": "v1",
  "author": "实际方案作者或 writer 身份",
  "document_sha256": "<design.md 文件字节的 SHA-256>",
  "review_required": true,
  "review_reason": "若目标入口不接受空值，所选接口无法兑现已确认的跨团队契约。",
  "items": [
    {
      "id": "target_contract",
      "question": "目标入口是否接受拟使用的请求及空值？",
      "impact": "影响所选调用方式和错误处理。",
      "status": "verified",
      "evidence": [
        {"path": "sources/target_contract.md", "sha256": "<文件 SHA-256>"}
      ]
    }
  ],
  "review": {
    "reviewer": "独立复核者的实际身份",
    "at": "2026-12-17T16:00:00+08:00",
    "result": "passed",
    "checks_sha256": "<coordctl status 输出的 design_checks_sha256>",
    "evidence": {"path": "validation/design_feasibility.md", "sha256": "<复核报告文件 SHA-256>"}
  }
}
```

- `version` 等于 `documents.design.version`；方案文件路径使用 `documents.design.path`。`document_sha256` 绑定作者自查的当前稿，或独立可行性复核所审原稿的完整文件字节。当前稿与独立复核基线摘要不同，须有绑定当前稿的有效 `document_review`。`author`、每项 `id / question / impact` 均非空，ID 唯一。
- 新登记的复核决定以 `review_required` 布尔值和非空 `review_reason` 表达；理由写明前提判断错误的具体后果。未登记决定的既有记录按需要独立复核处理，沿用原摘要和有效报告。
- 所有列出的核查项均为交审前置。`status` 为 `pending / verified / deferred`：未核清用 `pending`；`verified` 必须有非空的证据列表，每份证据的实际内容与摘要一致。
- `items` 必须显式为数组。确无必要核查项时可填 `[]`；缺失或 `null` 不能代表已完成。
- 证据及方案路径相对整体记录目录解析，也可使用目录内的绝对路径。CLI 核对实际目标是需求目录内的普通文件，拒绝目录、缺失文件、路径或符号链接逃逸，以及缺失或不匹配的摘要。
- 作者自查（`review_required: false`）交接上述字段及当前证据，`review` 和 `document_review` 均省略或置为 `null`，不得登记延期项。需要独立复核时，`review` 未完成可暂缺，但不得用作就绪交接；通过记录必须有与作者不同的非空 reviewer、RFC 3339 时间、`result: "passed"`、匹配的清单摘要及可读取的复核报告。

清单摘要由 CLI 将 `design_checks` 解码为 JSON 对象，保留数字精度，移除顶层 `review` 和 `document_review`，再以 Go `encoding/json.Marshal` 递归排序对象键、保留数组顺序、复核决定及扩展字段后计算 SHA-256。复核输入使用 `coordctl status --delivery ...` 输出的 `design_checks_sha256`，不从格式化后的文件片段计算摘要。

### 等价复核记录

等价文档复核通过后，交接的 `design_checks.document_review` 结构如下：

```json
{
  "reviewer": "独立等价复核者的实际身份",
  "at": "2026-12-17T17:00:00+08:00",
  "result": "equivalent",
  "checks_sha256": "<原清单的 design_checks_sha256>",
  "document_sha256": "<当前 design.md 文件字节的 SHA-256>",
  "evidence": {
    "path": "validation/design_document_review.md",
    "sha256": "<等价复核报告文件 SHA-256>"
  }
}
```

复核者身份、时间、清单绑定和证据文件遵循本节的复核记录要求，结果必须为 `equivalent`。`document_review.document_sha256` 绑定当前稿的完整文件字节；原 `design_checks.document_sha256`、`review` 及其报告保持不变。

## 3. 单独进行独立证据复核

由与方案 writer 分开的复核者核验可行性证据。方案执行者提供当前方案、确认需求、核查清单、原始证据和已知前置阻塞，并明确只读核查范围及复核报告的写入位置，报告默认 `validation/design_feasibility.md`。这是方案可行性证据复核，不能用后续实现的代码 Review 代替。

- **完整交付：** 以当前稿摘要更新核查输出的 `document_sha256`，清除输出中已失效的 `review` 和 `document_review`。向协调者交回待复核清单及原始证据；独立复核者使用协调者返回的 `design_checks_sha256` 标识所审清单。
- **独立提供方案：** 固定当前方案和核查清单，记录版本、入口和[实际文件摘要](#采集本地设计输入)，交独立复核者核对。不依赖 `delivery.json`，也不创建整体交付记录来取得摘要。后续接入完整交付时，由协调者登记实际清单并取得 CLI 摘要，交独立复核者核对绑定的输入；仍适用的核查证据可沿用。

复核者独立读取材料，核对：

1. 清单是否覆盖影响方案成立的必要事实，是否把前置事实误放进实施后验证，已知阻塞是否遗漏。
2. 每项证据是否来自适用的目标入口、版本和环境，是否能支持所述结论；核查操作、结果及局限是否足以复核。
3. 方案选择、契约、协作条件和验证计划是否与证据一致；有延期时，按[显式延期与放行](#5-显式延期与放行)的父节正文核实批准依据。

报告注明实际身份、时间、方案版本、所审清单摘要、逐项结论、遗漏或局限和整体结果。无法安排独立复核、发现缺项或证据不足时，如实记录待复核或补查的范围，不给出通过结论。完整交付通过后按第 2 节交接 `review`、报告及其字节摘要。

## 4. 等价文档复核

原可行性复核仍有效时，只有页首状态、整稿确认记录、表达或布局变化，且方案版本、技术选择、契约、范围、核查清单及其证据均未变，才可通过独立等价复核沿用原结论。

编辑前确认原审稿或已有差异能可靠取得；不能取得时不登记等价，不为续接默认另存整份方案。将原核查及复核记录、当前稿和原审稿到当前稿的可复核差异交独立复核者；完整交付由协调者安排。复核者对照上述条件检查原可行性基线到当前稿的累计差异。

通过后更新单独的等价复核报告，默认 `validation/design_document_review.md`，记录两端摘要、可复核的差异或固定差异入口、实际复核及局限。完整交付时按[等价复核记录](#等价复核记录)交接当前 `document_review` 及报告。

## 5. 显式延期与放行

仅用户明确同意当前方案版本的指定核查项延期时，才可记为 `deferred`。保存实际确认、延期问题、影响及适用范围，交独立复核者审查；“方案通过”“继续”、旧版本确认或局部答复不能豁免核查。缺少确认或复核依据的事项继续待查。

### 延期登记输出

完整交付时将用户原话及上述依据随复核结果交协调者，核实批准来源后登记。批准使用 `approvals` 的稳定 ID、`stage: "design"`、当前 `version`、实际 `reviewer / at / evidence`，并增加 `design_check_ids` 指定延期项；核查项的 `approval_id` 指向该唯一有效批准。CLI 检查批准有效性及版本、核查 ID 的匹配关系。
