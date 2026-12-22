package delivery_control

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestDeliveryCreationSuppliesDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "delivery.json")
	initial := []byte(`{"name":"demo","documents":{"requirement":{"path":"custom.md"}},"history":` + stageHistoryFixture + `}`)
	if err := UpdateDelivery(path, initial, "absent"); err != nil {
		t.Fatal(err)
	}
	var saved struct {
		deliveryRecord
		CreatedAt string `json:"created_at"`
		UpdatedAt string `json:"updated_at"`
		History   []struct {
			At string `json:"at"`
		}
	}
	if err := readJSONFile(path, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Version != 1 || saved.Status != "init" || saved.Name != "demo" ||
		saved.Documents["requirement"].Path != "custom.md" || saved.Documents["design"].Path != "design.md" ||
		saved.Documents["requirement"].ReviewStatus != "not_started" || saved.Documents["design"].ReviewStatus != "not_started" ||
		len(saved.History) != 1 || saved.CreatedAt == "" || saved.CreatedAt != saved.UpdatedAt || saved.CreatedAt != saved.History[0].At {
		t.Fatalf("unexpected initialized delivery: %+v", saved)
	}
	for _, patch := range []string{
		`{"schema_version":2,"history":` + stageHistoryFixture + `}`,
		`{"status":"developing","history":` + stageHistoryFixture + `}`,
	} {
		invalid := filepath.Join(dir, "invalid.json")
		if err := UpdateDelivery(invalid, []byte(patch), "absent"); err == nil {
			t.Fatalf("accepted invalid creation: %s", patch)
		}
		if _, err := os.Stat(invalid); !os.IsNotExist(err) {
			t.Fatalf("invalid creation wrote a record: %v", err)
		}
	}
	legacy := filepath.Join(dir, "legacy.json")
	before := []byte(`{"name":"legacy","status":"init"}`)
	if err := os.WriteFile(legacy, before, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateDelivery(legacy, []byte(`{"name":"updated"}`), fixtureHash(before)); err != nil {
		t.Fatal(err)
	}
	var record map[string]json.RawMessage
	if err := readJSONFile(legacy, &record); err != nil || len(record) != 2 || string(record["name"]) != `"updated"` {
		t.Fatalf("legacy update applied creation defaults: %v (%v)", record, err)
	}
}

// TestDeliveryUpdateWaitsForCanonicalLock checks lock coverage through a file alias.
func TestDeliveryUpdateWaitsForCanonicalLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "delivery.json")
	initial := []byte(`{"status":"init"}`)
	if err := os.WriteFile(path, initial, 0o600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "alias.json")
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		close(started)
		done <- UpdateDelivery(alias, []byte(`{"status":"analyzing_requirement","history":`+stageHistoryFixture+`}`), fmt.Sprintf("%x", sha256.Sum256(initial)))
	}()
	<-started
	select {
	case err := <-done:
		t.Fatalf("writer bypassed the held delivery lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("writer did not resume after the lock was released")
	}
	if _, err := os.Lstat(alias); err != nil {
		t.Fatalf("file alias lost: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte(`"analyzing_requirement"`)) {
		t.Fatalf("target was not updated: %s (%v)", data, err)
	}
}

// TestDeliveryUpdateCreatesThroughDirectoryAlias checks the lock path before a record exists.
func TestDeliveryUpdateCreatesThroughDirectoryAlias(t *testing.T) {
	dir := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "delivery.json")
	if err := UpdateDelivery(filepath.Join(alias, "delivery.json"), []byte(`{"status":"init","history":`+stageHistoryFixture+`}`), "absent"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateDelivery(path, []byte(`{}`), "absent"); err == nil {
		t.Fatal("second initialization replaced the first record")
	}
}
