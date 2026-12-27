package vfs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/peggco/pegg/internal/core/logger"
)

type Options struct {
	Log          *logger.Logger
	SnapshotPath string
	ProjectRoot  string
}

type VFS struct {
	root             string
	canonRoot        string
	scope            string
	wscope           string
	writeOnly        string
	projectRoot      string
	canonProjectRoot string
	mu               sync.RWMutex
	snapshots        *snapshotStore
	ignorer          *Ignorer
	dirs             *dirCache
	hooks            vfsHooks
	log              *logger.Logger
}

type dirCacheEntry struct {
	resolved string
	info     os.FileInfo
}

type dirCache struct {
	mu      sync.RWMutex
	entries map[string]dirCacheEntry
}

const dirCacheLimit = 4096

func newDirCache() *dirCache {
	return &dirCache{entries: make(map[string]dirCacheEntry)}
}

func (c *dirCache) get(dir string) (string, bool) {
	c.mu.RLock()
	entry, ok := c.entries[dir]
	c.mu.RUnlock()
	if !ok {
		return "", false
	}
	fi, err := os.Stat(dir)
	if err != nil || !os.SameFile(fi, entry.info) {
		c.mu.Lock()
		if current, exists := c.entries[dir]; exists && os.SameFile(entry.info, current.info) {
			delete(c.entries, dir)
		}
		c.mu.Unlock()
		return "", false
	}
	return entry.resolved, true
}

func (c *dirCache) put(dir, resolved string, info os.FileInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= dirCacheLimit {
		c.entries = make(map[string]dirCacheEntry)
	}
	c.entries[dir] = dirCacheEntry{resolved: resolved, info: info}
}

func New(root string, opts Options) (*VFS, error) {
	if root == "" {
		return nil, errors.New("vfs: root path is empty")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("vfs: resolve root: %w", err)
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("vfs: root %q: %w", abs, err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("vfs: root %q is not a directory", abs)
	}
	root = filepath.Clean(abs)
	projectRoot := ""
	if opts.ProjectRoot != "" {
		if resolved, err := filepath.Abs(opts.ProjectRoot); err == nil {
			projectRoot = filepath.Clean(resolved)
		}
	}
	return &VFS{
		root:             root,
		canonRoot:        canonical(root),
		projectRoot:      projectRoot,
		canonProjectRoot: canonical(projectRoot),
		snapshots:        newSnapshotStore(opts.SnapshotPath, root, opts.Log),
		ignorer:          newIgnorer(root),
		dirs:             newDirCache(),
		hooks:            newHooks(),
		log:              opts.Log,
	}, nil
}

func canonical(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	abs = filepath.Clean(abs)
	var rest []string
	probe := abs
	for {
		if resolved, err := filepath.EvalSymlinks(probe); err == nil {
			return filepath.Clean(filepath.Join(resolved, filepath.Join(rest...)))
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return abs
		}
		rest = append([]string{filepath.Base(probe)}, rest...)
		probe = parent
	}
}

func rebase(path, from, to string) (string, bool) {
	if from == "" || to == "" || from == to {
		return path, false
	}
	if path == from {
		return to, true
	}
	if rest := strings.TrimPrefix(path, from+string(filepath.Separator)); rest != path {
		return filepath.Join(to, rest), true
	}
	return path, false
}

func (v *VFS) unresolve(phys string) string {
	if mapped, ok := rebase(phys, v.canonRoot, v.root); ok {
		return mapped
	}
	if mapped, ok := rebase(phys, v.canonProjectRoot, v.projectRoot); ok {
		return mapped
	}
	return phys
}

func (v *VFS) Root() string {
	return v.root
}

func (v *VFS) Scoped(relScope string) (*VFS, error) {
	clean, err := prepareScope(relScope)
	if err != nil {
		return nil, err
	}
	if clean == "" {
		return v, nil
	}
	if err := v.ensureScopeDir(relScope, clean); err != nil {
		return nil, err
	}
	return &VFS{
		root:             v.root,
		canonRoot:        v.canonRoot,
		scope:            clean,
		projectRoot:      v.projectRoot,
		canonProjectRoot: v.canonProjectRoot,
		snapshots:        v.snapshots,
		ignorer:          v.ignorer,
		dirs:             v.dirs,
		hooks:            v.hooks,
		log:              v.log,
	}, nil
}

func (v *VFS) WriteScope(relScope string) (*VFS, error) {
	clean, err := prepareScope(relScope)
	if err != nil {
		return nil, err
	}
	if clean == "" {
		return v, nil
	}
	if err := v.ensureScopeDir(relScope, clean); err != nil {
		return nil, err
	}
	return &VFS{
		root:             v.root,
		canonRoot:        v.canonRoot,
		wscope:           clean,
		projectRoot:      v.projectRoot,
		canonProjectRoot: v.canonProjectRoot,
		snapshots:        v.snapshots,
		ignorer:          v.ignorer,
		dirs:             v.dirs,
		hooks:            v.hooks,
		log:              v.log,
	}, nil
}

func prepareScope(relScope string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(relScope))
	if clean == "." || clean == "" {
		return "", nil
	}
	if filepath.IsAbs(clean) {
		return "", errors.New("vfs: scope must be relative to the root")
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("vfs: scope must be inside the root")
	}
	return filepath.ToSlash(clean), nil
}

func (v *VFS) ensureScopeDir(relScope, clean string) error {
	abs := filepath.Join(v.root, filepath.FromSlash(clean))
	if mapped, ok := v.mapProjectPath(clean); ok {
		abs = mapped
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return fmt.Errorf("vfs: create scope %q: %w", relScope, err)
	}
	return nil
}

func (v *VFS) mapProjectPath(rel string) (string, bool) {
	if v.projectRoot == "" {
		return "", false
	}
	clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if clean != peggDir && !strings.HasPrefix(clean, peggDir+"/") {
		return "", false
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(clean, peggDir), "/")
	if rest == "" {
		return v.projectRoot, true
	}
	return filepath.Join(v.projectRoot, filepath.FromSlash(rest)), true
}

func (v *VFS) projectMapped(phys string) bool {
	if v.projectRoot == "" {
		return false
	}
	base := filepath.Clean(v.projectRoot)
	clean := filepath.Clean(phys)
	return clean == base || strings.HasPrefix(clean, base+string(filepath.Separator))
}

func (v *VFS) Resolve(vpath string) (string, error) {
	return v.resolve(vpath, nil)
}

func (v *VFS) ResolveCtx(ctx context.Context, vpath string) (string, error) {
	return v.resolve(vpath, ctx)
}

func (v *VFS) resolve(vpath string, ctx context.Context) (string, error) {
	if vpath == "" || strings.ContainsRune(vpath, 0) {
		return "", v.outOfBounds("")
	}
	path := filepath.ToSlash(vpath)

	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", v.outOfBounds("")
		}
		if path == "~" {
			path = home
		} else {
			path = filepath.ToSlash(filepath.Join(home, path[2:]))
		}
	}
	if strings.HasPrefix(path, "/") {
		return v.evalWithinRootCtx(ctx, filepath.Clean(filepath.FromSlash(path)))
	}

	clean := filepath.Clean(filepath.FromSlash(path))
	if clean == "." || clean == "" {
		if v.scope != "" {
			return filepath.Join(v.root, filepath.FromSlash(v.scope)), nil
		}
		return v.root, nil
	}
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		abs := filepath.Clean(filepath.Join(v.root, filepath.FromSlash(clean)))
		req := AccessRequest{Op: OpResolve, Path: abs, Ctx: ctx}
		verdict := v.checkAccess(req)
		if verdict.Allow {
			if verdict.Path != "" {
				return verdict.Path, nil
			}
			return abs, nil
		}
		return "", v.denyAccess(req, verdict)
	}
	if mapped, ok := v.mapProjectPath(filepath.ToSlash(clean)); ok {
		return v.evalWithinRootCtx(ctx, mapped)
	}
	return v.evalWithinRootCtx(ctx, filepath.Join(v.root, clean))
}

func (v *VFS) Virtual(ppath string) string {
	clean := v.unresolve(filepath.Clean(ppath))
	if v.projectRoot != "" {
		base := filepath.Clean(v.projectRoot)
		if rel, err := filepath.Rel(base, clean); err == nil && rel != ".." &&
			!strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel == "." {
				return peggDir
			}
			return peggDir + "/" + filepath.ToSlash(rel)
		}
	}
	rel, err := filepath.Rel(v.root, clean)
	if err != nil {
		return filepath.ToSlash(clean)
	}
	if rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

func (v *VFS) evalWithinRoot(phys string) (string, error) {
	return v.evalWithinRootCtx(nil, phys)
}

func (v *VFS) evalWithinRootCtx(ctx context.Context, phys string) (string, error) {
	full, ok := v.fastResolve(phys)
	if !ok {
		var err error
		full, err = v.slowResolve(phys)
		if err != nil {
			return "", err
		}
	}
	if !v.within(full) {
		req := AccessRequest{Op: OpResolve, Path: full, Ctx: ctx}
		verdict := v.checkAccess(req)
		if verdict.Allow {
			if verdict.Path != "" {
				return verdict.Path, nil
			}
			return full, nil
		}
		return "", v.denyAccess(req, verdict)
	}
	return full, nil
}

func (v *VFS) fastResolve(phys string) (string, bool) {
	clean := filepath.Clean(phys)
	parent := filepath.Dir(clean)
	base := filepath.Base(clean)
	if base == "." || base == string(filepath.Separator) {
		resolved, ok := v.resolveDirPath(clean)
		if !ok {
			return "", false
		}
		return v.unresolve(resolved), true
	}
	resolvedParent, ok := v.resolveDirPath(parent)
	if !ok {
		return "", false
	}
	target := filepath.Join(resolvedParent, base)
	fi, err := os.Lstat(target)
	if err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	if err != nil && !os.IsNotExist(err) {
		return "", false
	}
	return v.unresolve(filepath.Clean(target)), true
}

func (v *VFS) resolveDirPath(dir string) (string, bool) {
	if resolved, ok := v.dirs.get(dir); ok {
		return resolved, true
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", false
	}
	if fi, err := os.Stat(dir); err == nil {
		v.dirs.put(dir, resolved, fi)
	}
	return resolved, true
}

func (v *VFS) slowResolve(phys string) (string, error) {
	var rest []string
	probe := phys
	for {
		resolved, err := filepath.EvalSymlinks(probe)
		if err == nil {
			full := v.unresolve(filepath.Clean(filepath.Join(resolved, filepath.Join(rest...))))
			return full, nil
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		rest = append([]string{filepath.Base(probe)}, rest...)
		probe = parent
	}
	return "", fmt.Errorf("vfs: cannot resolve path %q", phys)
}

func (v *VFS) within(phys string) bool {
	base := v.root
	if v.scope != "" {
		base = filepath.Join(v.root, filepath.FromSlash(v.scope))
	}
	return phys == base || strings.HasPrefix(phys, base+string(filepath.Separator))
}

func (v *VFS) withinWriteScope(rel string) bool {
	if v.wscope == "" {
		return false
	}
	return rel == v.wscope || strings.HasPrefix(rel, v.wscope+"/")
}

func (v *VFS) writeAllowed(phys string) bool {
	if v.scope != "" {
		return v.within(phys)
	}
	if v.wscope != "" {
		base := filepath.Join(v.root, filepath.FromSlash(v.wscope))
		return phys == base || strings.HasPrefix(phys, base+string(filepath.Separator))
	}
	return true
}

func (v *VFS) ignored(rel string, isDir bool) bool {
	if v.scope != "" || v.withinWriteScope(rel) {
		return false
	}
	return v.ignorer.Ignored(rel, isDir)
}

func (v *VFS) writeIgnored(rel string, isDir bool) bool {
	if v.scope != "" || v.withinWriteScope(rel) {
		return false
	}
	if wo := v.writeOnlyRel(); wo != "" && rel != wo && !strings.HasPrefix(rel, wo+"/") {
		return true
	}
	if isPeggPath(rel) && !isPlansPath(rel) && !isRulesPath(rel) && !isSkillsPath(rel) && !isArtifactsPath(rel) {
		return true
	}
	return v.ignorer.Ignored(rel, isDir)
}

func (v *VFS) SetWriteOnly(rel string) error {
	clean, err := prepareScope(rel)
	if err != nil {
		return err
	}
	v.mu.Lock()
	v.writeOnly = clean
	v.mu.Unlock()
	return nil
}

func (v *VFS) ClearWriteOnly() {
	v.mu.Lock()
	v.writeOnly = ""
	v.mu.Unlock()
}

func (v *VFS) writeOnlyRel() string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.writeOnly
}

func (v *VFS) resolveChecked(vpath string) (string, string, bool, error) {
	return v.resolveCheckedCtx(nil, vpath)
}

func (v *VFS) resolveCheckedCtx(ctx context.Context, vpath string) (string, string, bool, error) {
	phys, err := v.ResolveCtx(ctx, vpath)
	if err != nil {
		return "", "", false, err
	}
	rel := v.Virtual(phys)
	isDir := false
	if fi, err := os.Stat(phys); err == nil {
		isDir = fi.IsDir()
	}
	if !v.within(phys) && !v.projectMapped(phys) {
		return phys, rel, isDir, nil
	}
	if v.ignored(rel, isDir) {
		return "", "", false, ErrIgnored
	}
	return phys, rel, isDir, nil
}

func (v *VFS) resolveWriteChecked(vpath string) (string, string, bool, error) {
	return v.resolveWriteCheckedCtx(nil, OpWrite, vpath)
}

func (v *VFS) resolveWriteCheckedCtx(ctx context.Context, op AccessOp, vpath string) (string, string, bool, error) {
	phys, err := v.ResolveCtx(ctx, vpath)
	if err != nil {
		return "", "", false, err
	}
	if !v.writeAllowed(phys) {
		req := AccessRequest{Op: op, Path: phys, Ctx: ctx}
		verdict := v.checkAccess(req)
		if !verdict.Allow {
			return "", "", false, v.denyAccess(req, verdict)
		}
	}
	rel := v.Virtual(phys)
	isDir := false
	if fi, err := os.Stat(phys); err == nil {
		isDir = fi.IsDir()
	}
	if !v.within(phys) && !v.projectMapped(phys) {
		return phys, rel, isDir, nil
	}
	if v.writeIgnored(rel, isDir) {
		return "", "", false, ErrIgnored
	}
	return phys, rel, isDir, nil
}

func (v *VFS) Read(vpath string) (string, error) {
	return v.ReadCtx(context.Background(), vpath)
}

func (v *VFS) ReadCtx(ctx context.Context, vpath string) (string, error) {
	return v.readRange(ctx, vpath, 0, 0)
}

func (v *VFS) ReadRange(vpath string, offset, limit int) (string, error) {
	return v.ReadRangeCtx(context.Background(), vpath, offset, limit)
}

func (v *VFS) ReadRangeCtx(ctx context.Context, vpath string, offset, limit int) (string, error) {
	return v.readRange(ctx, vpath, offset, limit)
}

func (v *VFS) ReadBytesCtx(ctx context.Context, vpath string) ([]byte, string, error) {
	phys, rel, _, err := v.resolveCheckedCtx(ctx, vpath)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(phys)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, "", ErrNotFound
		}
		return nil, "", err
	}
	v.setSnapshot(rel, hashBytes(data))
	return data, rel, nil
}

func (v *VFS) readRange(ctx context.Context, vpath string, offset, limit int) (string, error) {
	phys, rel, _, err := v.resolveCheckedCtx(ctx, vpath)
	if err != nil {
		return "", err
	}
	v.debug("vfs: read %s", rel)

	data, err := os.ReadFile(phys)
	if err != nil {
		if os.IsNotExist(err) {
			return "", ErrNotFound
		}
		return "", err
	}

	hash := hashBytes(data)
	v.setSnapshot(rel, hash)

	total := countDataLines(data)
	start := offset - 1
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := total
	if limit > 0 && start+limit < end {
		end = start + limit
	}

	var b strings.Builder
	b.Grow(len(data) + total*8 + 160)
	b.WriteString("Path: ")
	b.WriteString(rel)
	b.WriteString(" | Hash: ")
	b.WriteString(hash)
	b.WriteString(" | Size: ")
	b.WriteString(strconv.Itoa(len(data)))
	b.WriteString(" bytes | Lines: ")
	b.WriteString(strconv.Itoa(total))
	b.WriteByte('\n')
	resOffset := start + 1
	resLimit := end - start
	if (resOffset > 1 || limit > 0) && resLimit > 0 {
		b.WriteString("Range: lines ")
		b.WriteString(strconv.Itoa(resOffset))
		b.WriteByte('-')
		b.WriteString(strconv.Itoa(resOffset + resLimit - 1))
		b.WriteByte('\n')
	}
	b.WriteString("---\n")
	writeNumberedLines(&b, data, start, end)

	out := b.String()
	tc := v.hooks.beforeRead.Apply(TransformContext{Path: rel, Content: out, Ctx: ctx})
	return tc.Content, nil
}

func countDataLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

func writeNumberedLines(b *strings.Builder, data []byte, start, end int) {
	if start >= end || len(data) == 0 {
		return
	}
	line := 0
	pos := 0
	for pos < len(data) && line < end {
		idx := bytes.IndexByte(data[pos:], '\n')
		var content []byte
		nextPos := len(data)
		if idx < 0 {
			content = data[pos:]
		} else {
			content = data[pos : pos+idx]
			nextPos = pos + idx + 1
		}
		if line >= start {
			writeLineNumber(b, line+1)
			b.WriteString(": ")
			b.Write(content)
			b.WriteByte('\n')
		}
		line++
		pos = nextPos
	}
}

func writeLineNumber(b *strings.Builder, n int) {
	var buf [24]byte
	s := strconv.AppendInt(buf[:0], int64(n), 10)
	for i := len(s); i < 6; i++ {
		b.WriteByte(' ')
	}
	b.Write(s)
}

func (v *VFS) Stat(vpath string) (FileInfo, error) {
	return v.StatCtx(nil, vpath)
}

func (v *VFS) StatCtx(ctx context.Context, vpath string) (FileInfo, error) {
	phys, err := v.ResolveCtx(ctx, vpath)
	if err != nil {
		return FileInfo{}, err
	}
	rel := v.Virtual(phys)
	fi, statErr := os.Stat(phys)
	if (v.within(phys) || v.projectMapped(phys)) && v.ignored(rel, statErr == nil && fi.IsDir()) {
		return FileInfo{}, ErrIgnored
	}
	if statErr != nil {
		return FileInfo{}, ErrNotFound
	}
	return FileInfo{
		Path:    rel,
		Name:    fi.Name(),
		Size:    fi.Size(),
		IsDir:   fi.IsDir(),
		ModTime: fi.ModTime(),
	}, nil
}

func (v *VFS) Exists(vpath string) bool {
	if _, _, _, err := v.resolveChecked(vpath); err != nil {
		return false
	}
	phys, err := v.Resolve(vpath)
	if err != nil {
		return false
	}
	_, err = os.Stat(phys)
	return err == nil
}

func (v *VFS) IsIgnored(vpath string) bool {
	phys, err := v.Resolve(vpath)
	if err != nil {
		return false
	}
	rel := v.Virtual(phys)
	fi, err := os.Stat(phys)
	isDir := err == nil && fi.IsDir()
	return v.ignorer.Ignored(rel, isDir)
}

func (v *VFS) Snapshot(vpath string) (string, bool) {
	phys, err := v.Resolve(vpath)
	if err != nil {
		return "", false
	}
	return v.snapshots.get(v.Virtual(phys))
}

func (v *VFS) Forget(vpath string) {
	phys, err := v.Resolve(vpath)
	if err != nil {
		return
	}
	v.snapshots.delete(v.Virtual(phys))
}

func (v *VFS) setSnapshot(rel, hash string) {
	v.snapshots.set(rel, hash)
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (v *VFS) debug(format string, args ...any) {
	if v.log != nil {
		v.log.Fdebug(format, args...)
	}
}

func (v *VFS) Warn(format string, args ...any) {
	if v.log != nil {
		v.log.Fwarn(format, args...)
	}
}
