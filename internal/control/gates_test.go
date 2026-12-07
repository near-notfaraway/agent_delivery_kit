package control

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestClaimWaitsForRecordLocks checks that approval and decision changes are read after locking.
func TestClaimWaitsForRecordLocks(t *testing.T) {
	for _, held := range []string{"delivery.json", "decisions.jsonl"} {
		t.Run(held, func(t *testing.T) {
			dir := t.TempDir()
			project := filepath.Join(dir, "project.json")
			initial := `{"version":1,"name":"demo","tasks":[{"id":"task","repo":"repo","status":"pending"}]}`
			if err := os.WriteFile(project, []byte(initial), 0o600); err != nil {
				t.Fatal(err)
			}
			delivery := taskDelivery(t, project)
			log := filepath.Join(dir, "decisions.jsonl")
			if err := os.WriteFile(log, []byte("{\"id\":\"D1\",\"task_id\":\"task\",\"needs_approval\":true}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(delivery, []byte(`{"name":"demo","status":"developing","control":{"project":"project.json"},
				"approvals":[{"decision_id":"D1","reviewer":"user","at":"today","evidence":"review.md"}]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			lock, err := os.OpenFile(filepath.Join(dir, held)+".lock", os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
				t.Fatal(err)
			}
			defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
			alias := filepath.Join(t.TempDir(), "delivery.json")
			if err := os.Symlink(delivery, alias); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- NewStore(project).Claim("task", "writer", alias) }()
			select {
			case err := <-done:
				t.Fatalf("claim bypassed %s lock: %v", held, err)
			case <-time.After(100 * time.Millisecond):
			}
			if held == "delivery.json" {
				if err := os.WriteFile(delivery, []byte(`{"name":"demo","status":"developing","control":{"project":"project.json"}}`), 0o600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(log, []byte("{\"id\":\"D2\",\"task_id\":\"task\",\"needs_approval\":true}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "decision_pending") {
					t.Fatalf("claim did not read changed conditions: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("claim did not resume after unlocking")
			}
			data, err := os.ReadFile(project)
			if err != nil || string(data) != initial {
				t.Fatalf("rejected claim changed project: %s (%v)", data, err)
			}
		})
	}
}
