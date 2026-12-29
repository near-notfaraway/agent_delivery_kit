package delivery_dashboard

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const maxFileBytes = 4 << 20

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
	file, err := openDirectory(path)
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
	root, err := openDirectory(s.Path)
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

// openDirectory opens a canonical directory without following any symlink component.
func openDirectory(path string) (*os.File, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		_ = unix.Close(fd)
		if err != nil {
			return nil, err
		}
		fd = next
	}
	return os.NewFile(uintptr(fd), path), nil
}

// read limits every dashboard file read to an ordinary file below the requirement directory.
func (e entry) read(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fs.ErrNotExist
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".." {
			return nil, errors.New("记录路径超出需求目录")
		}
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(e.Dir, path)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, errors.New("记录路径超出需求目录")
		}
		path = rel
	}
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return nil, errors.New("记录路径不指向需求目录内的文件")
	}
	root, err := openDirectory(e.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err := openRelativeFile(int(root.Fd()), filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if len(data) > maxFileBytes {
		return nil, errors.New("文件超出看板读取上限")
	}
	return data, err
}

func openRelativeFile(root int, path string) (*os.File, error) {
	fd, parent := -1, root
	parts := strings.Split(path, "/")
	for i, part := range parts {
		flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		if i < len(parts)-1 {
			flags |= unix.O_DIRECTORY
		} else {
			flags |= unix.O_NONBLOCK
		}
		next, err := unix.Openat(parent, part, flags, 0)
		if fd >= 0 {
			_ = unix.Close(fd)
		}
		if err != nil {
			return nil, err
		}
		fd, parent = next, next
	}
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG {
		_ = unix.Close(fd)
		return nil, errors.New("记录路径不指向普通文件")
	}
	return os.NewFile(uintptr(fd), path), nil
}
