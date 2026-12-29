package delivery_dashboard

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"example.com/agent_delivery_kit/coordctl/internal/delivery_control"
	"golang.org/x/sys/unix"
)

// Source selects a single requirement or the immediate children of a workspace.
type Source struct {
	Kind string // Either workspace or requirement.
	Path string // Local path, canonicalized at registration.
}

// entry identifies one delivery directory without putting its path in the URL.
type entry struct {
	ID  string // Opaque route identifier.
	Dir string // Canonical requirement directory on the server.
}

func normalizeSource(source Source) (Source, error) {
	if source.Kind != "workspace" && source.Kind != "requirement" {
		return Source{}, errors.New("请选择工作区目录或单个需求目录")
	}
	path, err := filepath.Abs(source.Path)
	if err != nil {
		return Source{}, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return Source{}, err
	}
	file, err := delivery_control.OpenDashboardDirectory(path)
	if err != nil {
		return Source{}, err
	}
	_ = file.Close()
	return Source{Kind: source.Kind, Path: path}, nil
}

func entryFor(dir string) entry {
	hash := sha256.Sum256([]byte(dir))
	return entry{ID: fmt.Sprintf("%x", hash[:16]), Dir: dir}
}

// discover scans a source shallowly and preserves candidates with broken records.
func (s Source) discover() ([]entry, error) {
	root, err := delivery_control.OpenDashboardDirectory(s.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if s.Kind == "requirement" {
		if err := hasRecord(int(root.Fd())); err != nil {
			return nil, fmt.Errorf("所选需求目录的 delivery.json 不可用：%w", err)
		}
		return []entry{entryFor(s.Path)}, nil
	}
	children, err := root.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var entries []entry
	for _, child := range children {
		if !child.IsDir() {
			continue
		}
		fd, err := unix.Openat(int(root.Fd()), child.Name(), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			continue
		}
		err = hasRecord(fd)
		_ = unix.Close(fd)
		if !errors.Is(err, fs.ErrNotExist) {
			entries = append(entries, entryFor(filepath.Join(s.Path, child.Name())))
		}
	}
	return entries, nil
}

func hasRecord(fd int) error {
	var info unix.Stat_t
	if err := unix.Fstatat(fd, "delivery.json", &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG {
		return errors.New("delivery.json 不是普通文件")
	}
	return nil
}

// read limits every dashboard file read to an ordinary file below the requirement directory.
func (e entry) read(path string) ([]byte, error) {
	return delivery_control.ReadDashboardFile(e.Dir, path)
}
