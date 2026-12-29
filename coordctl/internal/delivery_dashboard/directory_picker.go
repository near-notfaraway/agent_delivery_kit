package delivery_dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// macDirectoryPanel uses AppKit so the local process can return the selected absolute path.
const macDirectoryPanel = `
ObjC.import("AppKit");
const app = $.NSApplication.sharedApplication;
app.setActivationPolicy($.NSApplicationActivationPolicyAccessory);
const panel = $.NSOpenPanel.openPanel;
panel.title = "选择目录";
panel.prompt = "选择";
panel.canChooseDirectories = true;
panel.canChooseFiles = false;
panel.canCreateDirectories = false;
panel.allowsMultipleSelection = false;
app.activateIgnoringOtherApps(true);
panel.runModal === $.NSModalResponseOK ? ObjC.unwrap(panel.URL.path) : "";
`

// nativeDirectoryPicker returns nil on platforms where manual path entry is the fallback.
func nativeDirectoryPicker() func(context.Context) (string, error) {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return func(ctx context.Context) (string, error) {
		output, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", macDirectoryPanel).Output()
		return strings.TrimSuffix(string(output), "\n"), err
	}
}

// pickSourceDirectory returns a selection without changing the source registry.
func (h *handler) pickSourceDirectory(w http.ResponseWriter, r *http.Request) {
	if h.directoryPicker == nil {
		http.Error(w, "Directory picker unavailable", http.StatusServiceUnavailable)
		return
	}
	if !h.pickerMu.TryLock() {
		http.Error(w, "Directory picker already open", http.StatusConflict)
		return
	}
	defer h.pickerMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	path, err := h.directoryPicker(ctx)
	switch {
	case err == nil && path == "":
		w.WriteHeader(http.StatusNoContent)
	case err != nil || !filepath.IsAbs(path):
		http.Error(w, "Directory picker unavailable", http.StatusServiceUnavailable)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"path": path})
	}
}
