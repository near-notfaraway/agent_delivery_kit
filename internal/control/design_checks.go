package control

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type designEvidence struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type designCheck struct {
	ID         string           `json:"id"`
	Question   string           `json:"question"`
	Impact     string           `json:"impact"`
	Status     string           `json:"status"`
	Evidence   []designEvidence `json:"evidence"`
	ApprovalID string           `json:"approval_id"`
}

type designChecks struct {
	Version        string        `json:"version"`
	Author         string        `json:"author"`
	DocumentSHA256 string        `json:"document_sha256"`
	Items          []designCheck `json:"items"`
	Review         designReview  `json:"review"`
	DocumentReview *designReview `json:"document_review"`
}

type designReview struct {
	Reviewer       string         `json:"reviewer"`
	At             string         `json:"at"`
	Result         string         `json:"result"`
	ChecksSHA256   string         `json:"checks_sha256"`
	DocumentSHA256 string         `json:"document_sha256,omitempty"`
	Evidence       designEvidence `json:"evidence"`
}

// Reviews bind the technical checklist without changing its digest.
func designChecksDigest(raw json.RawMessage) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var fields map[string]any
	if err := decoder.Decode(&fields); err != nil || fields == nil {
		return "", fmt.Errorf("design_checks must be an object")
	}
	delete(fields, "review")
	delete(fields, "document_review")
	data, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

// checkDesignEvidence constrains evidence to regular files in the actual delivery directory.
func checkDesignEvidence(dir string, evidence designEvidence) error {
	if strings.TrimSpace(evidence.Path) == "" {
		return fmt.Errorf("missing evidence path")
	}
	path, err := filepath.EvalSymlinks(relativeTo(dir, evidence.Path))
	if err != nil {
		return fmt.Errorf("read evidence %q: %w", evidence.Path, err)
	}
	relative, err := filepath.Rel(dir, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("evidence %q must be inside the delivery directory", evidence.Path)
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("evidence %q must be a regular file", evidence.Path)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return err
	}
	if evidence.SHA256 != fmt.Sprintf("%x", hash.Sum(nil)) {
		return fmt.Errorf("evidence %q SHA-256 is missing or changed", evidence.Path)
	}
	return nil
}

func (r deliveryRecord) designCheckDeferred(item designCheck, version string) bool {
	if item.Status != "deferred" || item.ApprovalID == "" {
		return false
	}
	var matches []approvalRecord
	for _, approval := range r.Approvals {
		if approval.ID == item.ApprovalID {
			matches = append(matches, approval)
		}
	}
	if len(matches) != 1 {
		return false
	}
	a := matches[0]
	_, err := time.Parse(time.RFC3339, a.At)
	return a.usable() && err == nil && a.Stage == "design" && a.Version == version &&
		slices.Contains(a.DesignCheckIDs, item.ID)
}

func (review designReview) issues(dir, author, digest, result string) []string {
	var issues []string
	if strings.TrimSpace(review.Reviewer) == "" || strings.TrimSpace(review.Reviewer) == strings.TrimSpace(author) {
		issues = append(issues, "requires a reviewer distinct from the author")
	}
	if _, err := time.Parse(time.RFC3339, review.At); err != nil {
		issues = append(issues, "at must be RFC 3339")
	}
	if review.Result != result || review.ChecksSHA256 != digest {
		issues = append(issues, "must be "+result+" and bind the current checks_sha256: "+digest)
	}
	if err := checkDesignEvidence(dir, review.Evidence); err != nil {
		issues = append(issues, err.Error())
	}
	return issues
}

// Only explicitly scoped prerequisites can leave unrelated tasks executable.
func (r deliveryRecord) designCheckApplies(id, taskID string) bool {
	if taskID == "" {
		return true
	}
	scoped := false
	for _, blocker := range r.Blockers {
		if blocker.Stage != "design" || blocker.ID != id {
			continue
		}
		scoped = true
		if len(blocker.TaskIDs) == 0 || (slices.Contains(blocker.TaskIDs, taskID) &&
			!slices.Contains(blocker.ResolvedTaskIDs, taskID)) {
			return true
		}
	}
	return !scoped
}

// designReadiness verifies consistency; the independent reviewer must verify truth and coverage.
func (r deliveryRecord) designReadiness(path string) (string, []statusIssue) {
	return r.designReadinessForTask(path, "")
}

func (r deliveryRecord) designReadinessForTask(path, taskID string) (string, []statusIssue) {
	issues := []statusIssue{}
	add := func(message string) { issues = append(issues, statusIssue{"design_checks", message}) }
	digest, err := designChecksDigest(r.DesignChecks)
	if err != nil {
		add(err.Error())
		return "", issues
	}
	var checks designChecks
	if err := json.Unmarshal(r.DesignChecks, &checks); err != nil {
		add("invalid design_checks: " + err.Error())
		return digest, issues
	}
	doc := r.Documents["design"]
	if doc.Version == "" || checks.Version != doc.Version {
		add("design_checks.version must match documents.design.version")
	}
	if strings.TrimSpace(checks.Author) == "" {
		add("design_checks.author is required")
	}
	dir := filepath.Dir(path)
	documentSHA256 := checks.DocumentSHA256
	if checks.DocumentReview != nil {
		baseline, err := hex.DecodeString(checks.DocumentSHA256)
		if err != nil || len(baseline) != sha256.Size || checks.DocumentSHA256 != hex.EncodeToString(baseline) {
			add("design_checks.document_sha256 must identify the original feasibility baseline")
		}
		for _, issue := range checks.DocumentReview.issues(dir, checks.Author, digest, "equivalent") {
			add("design_checks.document_review: " + issue)
		}
		documentSHA256 = checks.DocumentReview.DocumentSHA256
	}
	if err := checkDesignEvidence(dir, designEvidence{doc.Path, documentSHA256}); err != nil {
		add("design document: " + err.Error())
	}
	if checks.Items == nil {
		add("design_checks.items must be an explicit array; [] requires an independent coverage review")
	}
	items := make(map[string]designCheck)
	for _, item := range checks.Items {
		if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.Question) == "" || strings.TrimSpace(item.Impact) == "" {
			add("each design check needs id, question and impact")
		}
		if _, exists := items[item.ID]; exists {
			add("duplicate design check ID: " + item.ID)
		}
		items[item.ID] = item
		if !slices.Contains([]string{"pending", "verified", "deferred"}, item.Status) {
			add(item.ID + ": feasibility check has an invalid status")
			continue
		}
		if !r.designCheckApplies(item.ID, taskID) {
			continue
		}
		switch item.Status {
		case "verified":
			if len(item.Evidence) == 0 {
				add(item.ID + ": verified check needs evidence")
			}
			for _, evidence := range item.Evidence {
				if err := checkDesignEvidence(dir, evidence); err != nil {
					add(item.ID + ": " + err.Error())
				}
			}
		case "deferred":
			if !r.designCheckDeferred(item, checks.Version) {
				add(item.ID + ": needs an active version-scoped approval naming this design check")
			}
		default:
			add(item.ID + ": feasibility check is pending or has an invalid status")
		}
	}
	for _, blocker := range r.Blockers {
		if blocker.Stage != "design" || !r.designCheckApplies(blocker.ID, taskID) {
			continue
		}
		item, exists := items[blocker.ID]
		if !exists {
			add(blocker.ID + ": design prerequisite blocker is missing from design_checks.items")
		} else if blocker.ResolvedAt == "" && !r.designCheckDeferred(item, checks.Version) {
			add(blocker.ID + ": design prerequisite blocker is unresolved")
		}
	}
	for _, issue := range checks.Review.issues(dir, checks.Author, digest, "passed") {
		add("design_checks.review: " + issue)
	}
	return digest, issues
}

// taskBlockerIssues is shared by status and actual task writes, including design deferrals.
func (r deliveryRecord) taskBlockerIssues(taskID string) []statusIssue {
	var checks designChecks
	_ = json.Unmarshal(r.DesignChecks, &checks)
	var issues []statusIssue
	for _, blocker := range r.Blockers {
		if blocker.ResolvedAt != "" || !slices.Contains(blocker.TaskIDs, taskID) ||
			slices.Contains(blocker.ResolvedTaskIDs, taskID) {
			continue
		}
		if blocker.Stage == "design" && checks.Version == r.Documents["design"].Version &&
			slices.ContainsFunc(checks.Items, func(item designCheck) bool {
				return item.ID == blocker.ID && r.designCheckDeferred(item, checks.Version)
			}) {
			continue
		}
		issues = append(issues, statusIssue{"recorded_blocker", blocker.ID + ": " + blocker.Reason})
	}
	return issues
}

func protectedDesignStage(stage string) bool {
	return slices.Contains([]string{"awaiting_design_review", "design_confirmed", "preparing_repos", "repos_ready",
		"preparing_control", "control_ready", "developing", "awaiting_code_review", "releasing", "verifying", "completed"}, stage)
}

func (r deliveryRecord) protectedDesign() bool {
	return protectedDesignStage(r.Status) || (r.Status == "blocked" && protectedDesignStage(r.ResumeStatus)) ||
		slices.Contains([]string{"awaiting_review", "awaiting_confirmation", "confirmed"}, r.Documents["design"].ReviewStatus)
}

// Safety facts may invalidate readiness; advancement and protected design edits still require it.
func validateDesignUpdate(path string, before []byte, fields, changes map[string]json.RawMessage) error {
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	var next, previous deliveryRecord
	if err := json.Unmarshal(data, &next); err != nil {
		return fmt.Errorf("invalid delivery record: %w", err)
	}
	if len(before) != 0 {
		if err := json.Unmarshal(before, &previous); err != nil {
			return err
		}
	}
	doc, oldDoc := next.Documents["design"], previous.Documents["design"]
	_, checksChanged := changes["design_checks"]
	designChanged := checksChanged || doc != oldDoc
	advancing := next.Status != previous.Status && protectedDesignStage(next.Status)
	creatingProtected := len(before) == 0 && next.protectedDesign()
	newConfirmation := doc.Version != "" && doc.ConfirmedVersion == doc.Version &&
		(doc.ConfirmedVersion != oldDoc.ConfirmedVersion || doc.Version != oldDoc.Version)
	if !creatingProtected && !advancing && !newConfirmation && !(designChanged && next.protectedDesign()) {
		return nil
	}
	if advancing && previous.Status != "" && next.Status == "completed" && next.ResumeStatus == "" &&
		!designChanged && !newConfirmation && userConfirmedCloseout(path, data) {
		return nil
	}
	_, issues := next.designReadiness(path)
	return designReadinessError(issues)
}

// User confirmation can close an existing delivery without certifying its design checks.
func userConfirmedCloseout(path string, data []byte) bool {
	var record struct {
		Report      string `json:"report"`
		CompletedAt string `json:"completed_at"`
		Control     struct {
			State string `json:"state"`
		} `json:"control"`
		Completion struct {
			Basis    string `json:"basis"`
			Evidence string `json:"evidence"`
			Scope    string `json:"scope"`
		} `json:"completion"`
	}
	if json.Unmarshal(data, &record) != nil || record.Control.State != "archived" ||
		record.Completion.Basis != "user_confirmed_requirement_complete" ||
		strings.TrimSpace(record.Completion.Evidence) == "" || strings.TrimSpace(record.Completion.Scope) == "" ||
		strings.TrimSpace(record.Report) == "" {
		return false
	}
	if _, err := time.Parse(time.RFC3339, record.CompletedAt); err != nil {
		return false
	}
	dir := filepath.Dir(path)
	report, err := filepath.EvalSymlinks(relativeTo(dir, record.Report))
	if err != nil {
		return false
	}
	relative, err := filepath.Rel(dir, report)
	if err != nil || !filepath.IsLocal(relative) {
		return false
	}
	info, err := os.Stat(report)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func designReadinessError(issues []statusIssue) error {
	if len(issues) == 0 {
		return nil
	}
	messages := make([]string, 0, len(issues))
	for _, issue := range issues {
		messages = append(messages, issue.Message)
	}
	return fmt.Errorf("design_checks: %s", strings.Join(messages, "; "))
}
