package control

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// UpdateDelivery applies an object merge patch only to the expected record version.
func UpdateDelivery(path string, patch []byte, expectedSHA256 string) error {
	if expectedSHA256 != "absent" {
		digest, err := hex.DecodeString(expectedSHA256)
		if err != nil || len(digest) != sha256.Size {
			return fmt.Errorf("expected version must be a lowercase SHA-256 digest or absent")
		}
		if expectedSHA256 != hex.EncodeToString(digest) {
			return fmt.Errorf("expected SHA-256 digest must be lowercase")
		}
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(patch, &changes); err != nil || changes == nil {
		return fmt.Errorf("delivery patch must be a JSON object")
	}
	path, err := canonicalDeliveryPath(path)
	if err != nil {
		return err
	}
	return withLock(path, func() error {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && expectedSHA256 == "absent" {
			return fmt.Errorf("delivery %s already exists; reread before updating", path)
		}
		if errors.Is(err, os.ErrNotExist) && expectedSHA256 != "absent" {
			return fmt.Errorf("delivery %s changed or is missing; reread before updating", path)
		}
		if err == nil && fmt.Sprintf("%x", sha256.Sum256(data)) != expectedSHA256 {
			return fmt.Errorf("delivery %s changed; reread and merge before updating", path)
		}
		record := make(map[string]json.RawMessage)
		if err == nil {
			if err := json.Unmarshal(data, &record); err != nil || record == nil {
				return fmt.Errorf("delivery %s must contain a JSON object", path)
			}
		}
		if err := mergeDeliveryFields(record, changes); err != nil {
			return err
		}
		data, err = json.MarshalIndent(record, "", "  ")
		if err != nil {
			return err
		}
		return writeAtomic(path, append(data, '\n'))
	})
}

// canonicalDeliveryPath makes directory and file aliases use the same target and lock.
func canonicalDeliveryPath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, statErr := os.Lstat(path); !errors.Is(statErr, os.ErrNotExist) {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

// mergeDeliveryFields follows JSON Merge Patch semantics without decoding numbers as floats.
func mergeDeliveryFields(record, changes map[string]json.RawMessage) error {
	for key, value := range changes {
		value = bytes.TrimSpace(value)
		if bytes.Equal(value, []byte("null")) {
			delete(record, key)
			continue
		}
		if value[0] != '{' {
			record[key] = value
			continue
		}
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(record[key], &nested); err != nil || nested == nil {
			nested = make(map[string]json.RawMessage)
		}
		var patch map[string]json.RawMessage
		if err := json.Unmarshal(value, &patch); err != nil {
			return err
		}
		if err := mergeDeliveryFields(nested, patch); err != nil {
			return err
		}
		data, err := json.Marshal(nested)
		if err != nil {
			return err
		}
		record[key] = data
	}
	return nil
}
