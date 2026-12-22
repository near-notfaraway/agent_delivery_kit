package delivery_control

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

const stageHistoryFixture = `[{"reason":"stage test","evidence":"fixture"}]`

func writeJSONFixture(t *testing.T, path string, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return data
}

func fixtureHash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// A real document and two distinct evidence files keep the gate tests independent of mocks.
func designFixture(t *testing.T, dir string) map[string]any {
	t.Helper()
	for _, name := range []string{"design.md", "contract.md", "review.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	checks := map[string]any{
		"version": "v1", "author": "designer", "document_sha256": fixtureHash([]byte("design.md")),
		"items": []any{map[string]any{
			"id": "contract", "question": "Does the target endpoint accept this request?",
			"impact": "The planned call depends on it.", "status": "verified",
			"evidence": []any{map[string]any{"path": "contract.md", "sha256": fixtureHash([]byte("contract.md"))}},
		}},
	}
	sealDesignFixture(t, checks)
	return map[string]any{
		"schema_version": 1, "name": "demo", "status": "designing",
		"documents":     map[string]any{"design": map[string]any{"path": "design.md", "version": "v1", "review_status": "revising"}},
		"design_checks": checks,
	}
}

func sealDesignFixture(t *testing.T, checks map[string]any) {
	t.Helper()
	delete(checks, "review")
	data, err := json.Marshal(checks)
	if err != nil {
		t.Fatal(err)
	}
	checks["review"] = map[string]any{
		"reviewer": "independent-reviewer", "at": "2026-12-17T16:00:00+08:00", "result": "passed",
		"checks_sha256": fixtureHash(data),
		"evidence":      map[string]any{"path": "review.md", "sha256": fixtureHash([]byte("review.md"))},
	}
}
