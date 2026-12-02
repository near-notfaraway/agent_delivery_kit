package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDeliveryUpdatePreservesFieldsAndRejectsStaleWrites exercises the complete writer workflow.
func TestDeliveryUpdatePreservesFieldsAndRejectsStaleWrites(t *testing.T) {
	dir := t.TempDir()
	delivery := filepath.Join(dir, "delivery.json")
	patch := filepath.Join(dir, "patch.json")
	initial := `{"name":"demo","status":"init","documents":{"design":{"version":"v1","extension":9007199254740993}},"history":[{"reason":"created"}],"extension":{"enabled":true}}`
	writeStatusInput(t, patch, initial)
	call := func(expected string, wantCode int) string {
		t.Helper()
		var out, stderr bytes.Buffer
		code := run([]string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", expected}, &out, &stderr)
		if code != wantCode {
			t.Fatalf("delivery-update exit = %d, want %d: %s", code, wantCode, &stderr)
		}
		return stderr.String()
	}
	call("absent", 0)
	before := readCoordinationFile(t, delivery)
	if info, err := os.Stat(delivery + ".lock"); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("canonical lock missing: %v (%v)", info, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".delivery.lock")); !os.IsNotExist(err) {
		t.Fatalf("legacy lock created: %v", err)
	}
	writeStatusInput(t, patch, `{"status":"designing","documents":{"design":{"version":"v2"}}}`)
	call(fmt.Sprintf("%x", sha256.Sum256([]byte(before))), 0)
	after := readCoordinationFile(t, delivery)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(after), &fields); err != nil {
		t.Fatal(err)
	}
	if string(bytes.TrimSpace(fields["status"])) != `"designing"` ||
		!strings.Contains(string(fields["documents"]), "9007199254740993") ||
		!strings.Contains(string(fields["documents"]), `"v2"`) ||
		!strings.Contains(string(fields["history"]), "created") ||
		!strings.Contains(string(fields["extension"]), "true") {
		t.Fatalf("patch lost existing fields: %s", after)
	}
	if message := call(fmt.Sprintf("%x", sha256.Sum256([]byte(before))), 1); !strings.Contains(message, "changed") {
		t.Fatalf("missing conflict diagnostic: %s", message)
	}
	if message := call("absent", 1); !strings.Contains(message, "already exists") {
		t.Fatalf("missing creation conflict diagnostic: %s", message)
	}
	if readCoordinationFile(t, delivery) != after {
		t.Fatal("rejected write changed the delivery")
	}
}

// TestDeliveryUpdateValidatesInput ensures rejected patches leave the record intact.
func TestDeliveryUpdateValidatesInput(t *testing.T) {
	cases := []struct {
		name, initial, patch, expected, message string
	}{
		{"invalid JSON", `{"status":"init"}`, `{`, "", "patch"},
		{"non-object patch", `{"status":"init"}`, `[]`, "", "object"},
		{"null patch", `{"status":"init"}`, `null`, "", "object"},
		{"corrupt record", `{"status":`, `{}`, "", "delivery"},
		{"non-object record", `[]`, `{}`, "", "object"},
		{"null record", `null`, `{}`, "", "object"},
		{"invalid digest", `{"status":"init"}`, `{}`, "bad", "SHA-256"},
		{"wrong digest", `{"status":"init"}`, `{}`, strings.Repeat("0", 64), "changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			delivery, patch := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "patch.json")
			writeStatusInput(t, delivery, tc.initial)
			writeStatusInput(t, patch, tc.patch)
			expected := tc.expected
			if expected == "" {
				expected = fmt.Sprintf("%x", sha256.Sum256([]byte(tc.initial)))
			}
			var out, stderr bytes.Buffer
			code := run([]string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", expected}, &out, &stderr)
			if code != 1 || !strings.Contains(stderr.String(), tc.message) {
				t.Fatalf("exit = %d, stderr = %q", code, &stderr)
			}
			if readCoordinationFile(t, delivery) != tc.initial {
				t.Fatal("rejected patch changed the delivery")
			}
		})
	}
	t.Run("required flags", func(t *testing.T) {
		var out, stderr bytes.Buffer
		if code := run([]string{"delivery-update", "--delivery", "delivery.json"}, &out, &stderr); code != 2 {
			t.Fatalf("missing flags exit = %d: %s", code, &stderr)
		}
	})
}

// TestDeliveryUpdateMergePatch checks object recursion, null deletion and array replacement.
func TestDeliveryUpdateMergePatch(t *testing.T) {
	dir := t.TempDir()
	delivery, patch := filepath.Join(dir, "delivery.json"), filepath.Join(dir, "patch.json")
	initial := `{"status":"init","remove":1,"nested":{"keep":true,"remove":1},"history":[{"id":"old"}],"scalar":1}`
	writeStatusInput(t, delivery, initial)
	writeStatusInput(t, patch, `{"remove":null,"nested":{"remove":null,"new":2},"history":[{"id":"old"},{"id":"new"}],"scalar":{"added":true}}`)
	var out, stderr bytes.Buffer
	args := []string{"delivery-update", "--delivery", delivery, "--patch", patch, "--expected-sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(initial)))}
	if code := run(args, &out, &stderr); code != 0 {
		t.Fatalf("exit = %d: %s", code, &stderr)
	}
	var record map[string]any
	if err := json.Unmarshal([]byte(readCoordinationFile(t, delivery)), &record); err != nil {
		t.Fatal(err)
	}
	if _, exists := record["remove"]; exists {
		t.Fatal("null did not remove the field")
	}
	nested, ok := record["nested"].(map[string]any)
	if !ok || len(nested) != 2 || nested["keep"] != true || nested["new"] != float64(2) {
		t.Fatalf("nested object = %#v", record["nested"])
	}
	history, ok := record["history"].([]any)
	if !ok || len(history) != 2 {
		t.Fatalf("history = %#v", record["history"])
	}
	scalar, ok := record["scalar"].(map[string]any)
	if !ok || scalar["added"] != true {
		t.Fatalf("scalar = %#v", record["scalar"])
	}
}
