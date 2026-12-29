package delivery_control

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const DashboardFileLimit = 4 << 20

type pendingSnapshot struct {
	digest string
	data   []byte
}

func contentDigest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

func validDigest(value string) bool {
	data, err := hex.DecodeString(value)
	return err == nil && len(data) == sha256.Size && value == hex.EncodeToString(data)
}

func snapshotPath(digest string) string { return "control/documents/" + digest + ".md" }

// OpenDashboardDirectory opens a canonical directory without following symlink components.
func OpenDashboardDirectory(path string) (*os.File, error) {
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

// ReadDashboardFile restricts registered paths to bounded regular files within the delivery.
func ReadDashboardFile(dir, path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, os.ErrNotExist
	}
	for _, part := range strings.Split(path, string(filepath.Separator)) {
		if part == ".." {
			return nil, errors.New("记录路径超出需求目录")
		}
	}
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(dir, path)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, errors.New("记录路径超出需求目录")
		}
		path = rel
	}
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return nil, errors.New("记录路径不指向需求目录内的文件")
	}
	root, err := OpenDashboardDirectory(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readDashboardFileAt(int(root.Fd()), filepath.Clean(path))
}

func readDashboardFileAt(root int, path string) ([]byte, error) {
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
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("记录路径不指向普通文件")
	}
	data, err := io.ReadAll(io.LimitReader(file, DashboardFileLimit+1))
	if len(data) > DashboardFileLimit {
		return nil, errors.New("文件超出看板读取上限")
	}
	return data, err
}

func readSnapshotMarkdown(dir, path string) ([]byte, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".markdown":
		return ReadDashboardFile(dir, path)
	default:
		return nil, fmt.Errorf("registered document is not Markdown")
	}
}

func (s pendingSnapshot) publish(dir string) error {
	root, err := OpenDashboardDirectory(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	parent := int(root.Fd())
	for _, part := range []string{"control", "documents"} {
		if err := unix.Mkdirat(parent, part, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
			return err
		}
		fd, err := unix.Openat(parent, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return err
		}
		defer unix.Close(fd)
		if err := unix.Fsync(parent); err != nil {
			return err
		}
		parent = fd
	}
	name := s.digest + ".md"
	existing, err := readDashboardFileAt(parent, name)
	if err == nil {
		if !bytes.Equal(existing, s.data) {
			return fmt.Errorf("snapshot %s exists with different bytes", name)
		}
		return unix.Fsync(parent)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	temp := fmt.Sprintf(".snapshot-%x", id)
	fd, err := unix.Openat(parent, temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o400)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(parent, temp, 0)
	file := os.NewFile(uintptr(fd), temp)
	_, err = file.Write(s.data)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	if err := unix.Linkat(parent, temp, parent, name, 0); err != nil {
		return err
	}
	if err := unix.Unlinkat(parent, temp, 0); err != nil {
		return err
	}
	return unix.Fsync(parent)
}
