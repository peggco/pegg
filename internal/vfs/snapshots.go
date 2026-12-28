package vfs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	json "github.com/goccy/go-json"

	"github.com/peggco/pegg/internal/core/config"
	"github.com/peggco/pegg/internal/core/logger"
)

type snapshotFile struct {
	Root  string            `json:"root,omitempty"`
	Files map[string]string `json:"files"`
}

type snapshotStore struct {
	mu       sync.RWMutex
	m        map[string]string
	root     string
	path     string
	log      *logger.Logger
	dirReady bool
	dirty    bool
}

func newSnapshotStore(path, root string, log *logger.Logger) *snapshotStore {
	s := &snapshotStore{
		m:    make(map[string]string),
		root: root,
		path: path,
		log:  log,
	}
	if path != "" {
		s.load()
	}
	return s
}

func (s *snapshotStore) get(rel string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	hash, ok := s.m[rel]
	return hash, ok
}

func (s *snapshotStore) set(rel, hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.m[rel]; ok && existing == hash && !s.dirty {
		return
	}
	s.m[rel] = hash
	s.dirty = s.saveLocked() != nil
}

func (s *snapshotStore) delete(rel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.m[rel]; !ok && !s.dirty {
		return
	}
	delete(s.m, rel)
	s.dirty = s.saveLocked() != nil
}

func (s *snapshotStore) load() {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.warn("vfs: read snapshot store %s: %v", s.path, err)
		}
		return
	}
	if len(data) == 0 {
		return
	}
	var f snapshotFile
	if err := json.Unmarshal(data, &f); err != nil {
		s.warn("vfs: parse snapshot store %s: %v", s.path, err)
		return
	}
	if f.Files != nil {
		s.m = f.Files
	}
}

func (s *snapshotStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.Marshal(snapshotFile{Root: s.root, Files: s.m})
	if err != nil {
		s.warn("vfs: marshal snapshot store: %v", err)
		return err
	}
	if !s.dirReady {
		if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
			s.warn("vfs: create snapshot dir: %v", err)
			return err
		}
		s.dirReady = true
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		s.warn("vfs: write snapshot store: %v", err)
		s.dirReady = false
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		s.warn("vfs: replace snapshot store: %v", err)
		s.dirReady = false
		return err
	}
	return nil
}

func (s *snapshotStore) warn(format string, args ...any) {
	if s.log != nil {
		s.log.Fwarn(format, args...)
	}
}

func DefaultSnapshotPath(root string) (string, error) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return SnapshotPathIn(dir, root)
}

func SnapshotPathIn(dir, root string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("vfs: snapshot dir is empty")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	sum := sha256.Sum256([]byte(filepath.Clean(abs)))
	name := hex.EncodeToString(sum[:])[:16] + ".json"
	return filepath.Join(dir, "vfs", name), nil
}
