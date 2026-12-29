package delivery_control

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type DashboardActivity struct {
	ID           string          `json:"id"`
	StageEntryID string          `json:"stage_entry_id,omitempty"`
	Kind         string          `json:"kind"`
	At           string          `json:"at,omitempty"`
	Summary      string          `json:"summary"`
	Evidence     json.RawMessage `json:"evidence"`
}

type reviewCandidate struct {
	Version string `json:"version"`
	Path    string `json:"path,omitempty"`
	Digest  string `json:"content_sha256"`
}

var documentKinds = [...]string{"requirement", "design"}

func setJSON(fields map[string]json.RawMessage, key string, value any) {
	// Callers provide values decoded from JSON, or JSON-compatible scalars.
	fields[key], _ = json.Marshal(value)
}

func sameDeliveryFacts(old, next map[string]json.RawMessage) bool {
	return sameHistory([]json.RawMessage{marshalFacts(old)}, []json.RawMessage{marshalFacts(next)})
}

func marshalFacts(fields map[string]json.RawMessage) json.RawMessage {
	raw, _ := json.Marshal(fields)
	return raw
}

func applyDashboardFacts(path string, previous, next deliveryRecord, old, fields, changes map[string]json.RawMessage, creating bool, now time.Time, input []byte) ([]pendingSnapshot, error) {
	if _, supplied := changes["activities"]; supplied {
		return nil, fmt.Errorf("activities are managed by delivery-update; use --activity-file")
	}
	if !creating {
		fields["created_at"] = old["created_at"]
		fields["updated_at"] = old["updated_at"]
	}
	stageID := fmt.Sprintf("s%d", max(0, len(array(old["history"]))-1))
	activities := array(old["activities"])
	add := func(a DashboardActivity) error {
		for _, raw := range activities {
			var existing DashboardActivity
			if json.Unmarshal(raw, &existing) != nil || existing.ID != a.ID {
				continue
			}
			if existing.Kind == a.Kind && existing.Summary == a.Summary &&
				sameHistory([]json.RawMessage{existing.Evidence}, []json.RawMessage{a.Evidence}) {
				return nil
			}
			return fmt.Errorf("activity %q already refers to a different fact", a.ID)
		}
		a.StageEntryID, a.At = stageID, now.Format(time.RFC3339Nano)
		raw, err := json.Marshal(a)
		if err == nil {
			activities = append(activities, raw)
		}
		return err
	}
	for _, kind := range documentKinds {
		doc := next.Documents[kind]
		if doc.Version != "" && doc.Version != previous.Documents[kind].Version {
			evidence, _ := json.Marshal(map[string]string{"document": kind, "version": doc.Version, "path": doc.Path})
			if err := add(DashboardActivity{ID: "document:" + stageID + ":" + kind + ":" + doc.Version,
				Kind: "document_revision", Summary: kind + " " + doc.Version, Evidence: evidence}); err != nil {
				return nil, err
			}
		}
	}
	if input != nil {
		raw := object(input)
		var a DashboardActivity
		if len(raw) != 4 || raw["id"] == nil || raw["kind"] == nil || raw["summary"] == nil || raw["evidence"] == nil ||
			json.Unmarshal(input, &a) != nil || strings.TrimSpace(a.ID) == "" ||
			strings.HasPrefix(a.ID, "document:") || strings.TrimSpace(a.Kind) == "" ||
			strings.TrimSpace(a.Summary) == "" || !hasEvidence(a.Evidence) {
			return nil, fmt.Errorf("activity must supply id, kind, summary and evidence only (document: IDs are reserved)")
		}
		if err := add(a); err != nil {
			return nil, err
		}
	}
	if creating && activities == nil {
		activities = []json.RawMessage{}
	}
	if creating || len(activities) != len(array(old["activities"])) {
		setJSON(fields, "activities", activities)
	}
	return bindDashboardDocuments(filepath.Dir(path), previous, next, old, fields, changes, now)
}

func bindDashboardDocuments(dir string, previous, next deliveryRecord, old, fields, changes map[string]json.RawMessage, now time.Time) ([]pendingSnapshot, error) {
	docs, oldDocs := object(fields["documents"]), object(old["documents"])
	var snapshots []pendingSnapshot
	for _, kind := range documentKinds {
		doc := object(docs[kind])
		patch := object(object(changes["documents"])[kind])
		input, supplied := patch["review_candidate"]
		after := next.Documents[kind]
		enteringReview := previous.Status != next.Status && next.Status == "awaiting_"+kind+"_review"
		resuming := enteringReview && previous.Status == "blocked" && previous.ResumeStatus == next.Status
		if enteringReview && !resuming && (!supplied || !reviewPending(after.ReviewStatus)) {
			return nil, fmt.Errorf("%s review requires a pending document and an explicit review_candidate", kind)
		}
		if supplied && string(input) == "null" {
			if reviewPending(after.ReviewStatus) {
				return nil, fmt.Errorf("%s pending review cannot clear its review_candidate", kind)
			}
			continue
		}
		if !supplied {
			before := previous.Documents[kind]
			if after.Version != before.Version && doc != nil {
				delete(doc, "review_candidate")
				setJSON(docs, kind, doc)
			}
			if reviewPending(after.ReviewStatus) && (before.Version != after.Version || !reviewPending(before.ReviewStatus) || before.Path != after.Path) {
				return nil, fmt.Errorf("%s review requires an explicit review_candidate", kind)
			}
			if resuming && reviewPending(after.ReviewStatus) {
				// Resumption records the current submission, which may differ from the prior node.
				raw := doc["review_candidate"]
				var c reviewCandidate
				if json.Unmarshal(raw, &c) == nil && c.Version != "" && c.Version == after.Version &&
					validDigest(c.Digest) && c.Path == snapshotPath(c.Digest) {
					bindReviewEntry(fields, raw)
				}
			}
			continue
		}
		var c reviewCandidate
		value := object(input)
		if len(value) != 2 || json.Unmarshal(input, &c) != nil || c.Version == "" ||
			c.Version != after.Version || !validDigest(c.Digest) || !reviewPending(after.ReviewStatus) {
			return nil, fmt.Errorf("%s review_candidate requires the pending document version and lowercase content_sha256", kind)
		}
		data, err := readSnapshotMarkdown(dir, after.Path)
		if err != nil {
			return nil, fmt.Errorf("%s review candidate: %w", kind, err)
		}
		if contentDigest(data) != c.Digest {
			return nil, fmt.Errorf("%s review candidate content_sha256 does not match the working file", kind)
		}
		c.Path = snapshotPath(c.Digest)
		setJSON(doc, "review_candidate", c)
		if enteringReview {
			bindReviewEntry(fields, doc["review_candidate"])
		}
		setJSON(docs, kind, doc)
		snapshots = append(snapshots, pendingSnapshot{c.Digest, data})
	}
	if docs != nil {
		setJSON(fields, "documents", docs)
	}
	if err := bindDashboardApprovals(dir, previous, next, old, fields, oldDocs, changes, now); err != nil {
		return nil, err
	}
	return snapshots, nil
}

func bindReviewEntry(fields map[string]json.RawMessage, candidate json.RawMessage) {
	if len(candidate) == 0 {
		return
	}
	history := array(fields["history"])
	entry := object(history[len(history)-1])
	entry["review_candidate"] = candidate
	history[len(history)-1] = marshalFacts(entry)
	setJSON(fields, "history", history)
}

func reviewPending(status string) bool {
	return status == "awaiting_review" || status == "awaiting_confirmation"
}

func bindDashboardApprovals(dir string, previous, next deliveryRecord, old, fields, oldDocs, changes map[string]json.RawMessage, now time.Time) error {
	rawApprovals := array(fields["approvals"])
	oldApprovals := make(map[string]json.RawMessage)
	priorApprovals := array(old["approvals"])
	for _, raw := range priorApprovals {
		oldApprovals[jsonString(object(raw)["id"])] = raw
	}
	ids := make(map[string]int)
	for _, a := range next.Approvals {
		ids[a.ID]++
	}
	approvalChanged := false
	for _, kind := range documentKinds {
		doc := next.Documents[kind]
		priorDoc := previous.Documents[kind]
		confirmed := doc.ReviewStatus == "confirmed" && doc.Version != "" && doc.Version == doc.ConfirmedVersion
		entering := previous.Status != next.Status && next.Status == kind+"_confirmed"
		newConfirmation := confirmed && (priorDoc.ReviewStatus != doc.ReviewStatus ||
			priorDoc.Version != doc.Version || priorDoc.ConfirmedVersion != doc.ConfirmedVersion)
		var bound []string
		for i, a := range next.Approvals {
			raw := object(rawApprovals[i])
			prior := object(oldApprovals[a.ID])
			// A historical binding is immutable even when approval validity later changes.
			if jsonString(prior["document_snapshot"]) != "" && (jsonString(prior["stage"]) == kind) {
				if raw["document_snapshot"] == nil {
					raw["document_snapshot"] = prior["document_snapshot"]
					rawApprovals[i] = marshalFacts(raw)
					approvalChanged = true
				}
				for _, key := range []string{"stage", "version", "requirement_version", "reviewer", "at", "evidence", "content_sha256", "document_snapshot", "decision_id", "correction_id", "task_ids", "design_check_ids"} {
					if !sameHistory([]json.RawMessage{prior[key]}, []json.RawMessage{raw[key]}) {
						return fmt.Errorf("cannot change historical approval %q field %s", a.ID, key)
					}
				}
				continue
			}
			if !a.wholeStageApproval(kind) {
				if a.Stage == kind && jsonString(raw["document_snapshot"]) != "" {
					return fmt.Errorf("document_snapshot is managed by delivery-update")
				}
				continue
			}
			// Retain an unchanged historical fact without treating it as a new snapshot-bound approval.
			index := slices.IndexFunc(priorApprovals, func(saved json.RawMessage) bool {
				return sameHistory([]json.RawMessage{saved}, []json.RawMessage{rawApprovals[i]})
			})
			if index >= 0 {
				priorApprovals = slices.Delete(priorApprovals, index, index+1)
				continue
			}
			if a.ID == "" || ids[a.ID] != 1 || !confirmed || a.Version != doc.Version ||
				(kind == "design" && a.RequirementVersion != next.Documents["requirement"].ConfirmedVersion) {
				return fmt.Errorf("%s approval must uniquely identify the confirmed document version and scope", kind)
			}
			var c reviewCandidate
			decodeField(object(oldDocs[kind])["review_candidate"], &c)
			_, candidateChanged := object(object(changes["documents"])[kind])["review_candidate"]
			if candidateChanged || !reviewPending(previous.Documents[kind].ReviewStatus) || c.Version != a.Version ||
				!validDigest(c.Digest) || c.Path != snapshotPath(c.Digest) || c.Digest != jsonString(raw["content_sha256"]) ||
				jsonString(raw["document_snapshot"]) != "" {
				return fmt.Errorf("%s approval %q must bind the previously published review_candidate digest", kind, a.ID)
			}
			at, _ := time.Parse(time.RFC3339Nano, a.At)
			if at.After(now) {
				return fmt.Errorf("%s approval %q is dated after confirmation", kind, a.ID)
			}
			data, err := readSnapshotMarkdown(dir, c.Path)
			if err != nil || contentDigest(data) != c.Digest {
				return fmt.Errorf("%s approval %q cannot verify the candidate snapshot", kind, a.ID)
			}
			setJSON(raw, "document_snapshot", c.Path)
			rawApprovals[i] = marshalFacts(raw)
			approvalChanged = true
			bound = append(bound, a.ID)
		}
		if entering || newConfirmation || len(bound) > 0 {
			if entering && !newConfirmation && len(bound) == 0 &&
				previous.Status == "blocked" && previous.ResumeStatus == next.Status {
				priorHistory := array(old["history"])
				if len(priorHistory) >= 2 {
					id := jsonString(object(priorHistory[len(priorHistory)-2])["approval_id"])
					for _, a := range next.Approvals {
						if id != "" && a.ID == id && a.Version == doc.Version && a.wholeStageApproval(kind) {
							bound = append(bound, id)
						}
					}
				}
			}
			if len(bound) != 1 {
				return fmt.Errorf("%s confirmation requires exactly one new whole-document approval", kind)
			}
			if entering {
				history := array(fields["history"])
				event := object(history[len(history)-1])
				setJSON(event, "approval_id", bound[0])
				history[len(history)-1] = marshalFacts(event)
				setJSON(fields, "history", history)
			}
		}
	}
	if approvalChanged {
		setJSON(fields, "approvals", rawApprovals)
	}
	for id, raw := range oldApprovals {
		if jsonString(object(raw)["document_snapshot"]) != "" && ids[id] != 1 {
			return fmt.Errorf("preserve historical approval %q", id)
		}
	}
	return nil
}
