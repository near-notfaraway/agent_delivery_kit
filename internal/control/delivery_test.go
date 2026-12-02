package control

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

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
		done <- UpdateDelivery(alias, []byte(`{"status":"designing"}`), fmt.Sprintf("%x", sha256.Sum256(initial)))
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
	if err != nil || !bytes.Contains(data, []byte(`"designing"`)) {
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
	if err := UpdateDelivery(filepath.Join(alias, "delivery.json"), []byte(`{"status":"init"}`), "absent"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".lock"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateDelivery(path, []byte(`{}`), "absent"); err == nil {
		t.Fatal("second initialization replaced the first record")
	}
}
