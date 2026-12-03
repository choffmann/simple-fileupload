package storage

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Storage struct {
	BaseDir string
}

type Entry struct {
	Name    string
	IsDir   bool
	Size    int64
	ModTime time.Time
}

func New(baseDir string) *Storage {
	return &Storage{BaseDir: baseDir}
}

// A username is always a single path segment. It is the one input that can escape
// BaseDir, because filepath.Clean keeps a leading "..", and the prefix check in
// ResolvePath cannot catch that: userDir is built from the same value.
func (s *Storage) userDir(username string) (string, error) {
	if username == "" || username == "." || username == ".." ||
		strings.ContainsAny(username, `/\`) || strings.ContainsRune(username, 0) {
		return "", fmt.Errorf("invalid username %q", username)
	}
	return filepath.Join(s.BaseDir, username), nil
}

func (s *Storage) ResolvePath(username, subpath string) (string, error) {
	userDir, err := s.userDir(username)
	if err != nil {
		return "", err
	}

	full := filepath.Join(userDir, filepath.Clean("/"+subpath))

	if full != userDir && !strings.HasPrefix(full, userDir+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid path")
	}

	return full, nil
}

func (s *Storage) EnsureUserDir(username string) error {
	dir, err := s.userDir(username)
	if err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

func (s *Storage) SaveFile(username, subpath string, file io.Reader, filename string) (string, error) {
	dir, cleanName, err := s.prepareTarget(username, subpath, filename)
	if err != nil {
		return "", err
	}

	f, err := os.Create(filepath.Join(dir, cleanName))
	if err != nil {
		return "", err
	}
	if err := writeAndClose(f, file); err != nil {
		return "", err
	}
	return cleanName, nil
}

const maxNameCandidates = 1000

// SaveNewFile never replaces an existing file: on a name clash it appends -2,
// -3, ... before the extension and returns the name it actually stored.
func (s *Storage) SaveNewFile(username, subpath string, file io.Reader, filename string) (string, error) {
	dir, cleanName, err := s.prepareTarget(username, subpath, filename)
	if err != nil {
		return "", err
	}

	ext := filepath.Ext(cleanName)
	base := strings.TrimSuffix(cleanName, ext)

	for n := 1; n <= maxNameCandidates; n++ {
		name := cleanName
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", base, n, ext)
		}

		// O_EXCL instead of a prior stat, so two concurrent saves cannot both
		// claim the same name
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}

		if err := writeAndClose(f, file); err != nil {
			_ = os.Remove(f.Name())
			return "", err
		}
		return name, nil
	}

	return "", fmt.Errorf("no free name for %q", cleanName)
}

func (s *Storage) prepareTarget(username, subpath, filename string) (dir, cleanName string, err error) {
	dir, err = s.ResolvePath(username, subpath)
	if err != nil {
		return "", "", err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}

	cleanName = sanitizeFilename(filename)

	userDir, err := s.userDir(username)
	if err != nil {
		return "", "", err
	}
	if !strings.HasPrefix(filepath.Join(dir, cleanName), userDir+string(filepath.Separator)) {
		return "", "", fmt.Errorf("invalid filename")
	}

	return dir, cleanName, nil
}

func writeAndClose(f *os.File, src io.Reader) error {
	defer func() { _ = f.Close() }()

	if _, err := io.Copy(f, src); err != nil {
		return err
	}
	// close before returning success: a close error on a written file means the
	// upload may never have reached the disk. the defer above only covers the
	// error paths and swallows the second close.
	return f.Close()
}

func (s *Storage) ListDir(username, subpath string) ([]Entry, error) {
	dir, err := s.ResolvePath(username, subpath)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var result []Entry
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		result = append(result, Entry{
			Name:    e.Name(),
			IsDir:   e.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}

	return result, nil
}

func (s *Storage) ListUsers() ([]string, error) {
	entries, err := os.ReadDir(s.BaseDir)
	if err != nil {
		return nil, err
	}
	var users []string
	for _, e := range entries {
		if e.IsDir() {
			users = append(users, e.Name())
		}
	}
	return users, nil
}

func (s *Storage) UserExists(username string) bool {
	dir, err := s.userDir(username)
	if err != nil {
		return false
	}

	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func (s *Storage) CreateDir(username, subpath string) error {
	dir, err := s.ResolvePath(username, subpath)
	if err != nil {
		return err
	}
	return os.MkdirAll(dir, 0o755)
}

func (s *Storage) IsDir(username, subpath string) (bool, error) {
	full, err := s.ResolvePath(username, subpath)
	if err != nil {
		return false, err
	}

	info, err := os.Stat(full)
	if err != nil {
		return false, err
	}

	return info.IsDir(), nil
}

func sanitizeFilename(name string) string {
	name = filepath.Base(name)
	name = strings.ReplaceAll(name, "..", "")
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == '\x00' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." {
		name = "unnamed"
	}
	return name
}
