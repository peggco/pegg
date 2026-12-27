package vfs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type FileInfo struct {
	Path    string
	Name    string
	Size    int64
	IsDir   bool
	ModTime time.Time
}

func (v *VFS) Write(vpath string, data []byte) (string, error) {
	return v.WriteCtx(context.Background(), vpath, data)
}

type skipMutationHooksKey struct{}
type skipSyncKey struct{}

func WithoutMutationHooks(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, skipMutationHooksKey{}, true)
}

func mutationHooksSkipped(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(skipMutationHooksKey{}).(bool)
	return v
}

func WithoutSync(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, skipSyncKey{}, true)
}

func syncSkipped(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(skipSyncKey{}).(bool)
	return v
}

func IsRestore(ctx context.Context) bool {
	return mutationHooksSkipped(ctx) && syncSkipped(ctx)
}

func writeRestoreFile(phys string, data []byte) error {
	dir := filepath.Dir(phys)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pegg-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(phys); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpName, phys); err != nil {
		return err
	}
	tmpName = ""
	return nil
}

func (v *VFS) WriteCtx(ctx context.Context, vpath string, data []byte) (string, error) {
	phys, rel, _, err := v.resolveWriteCheckedCtx(ctx, OpWrite, vpath)
	if err != nil {
		return "", err
	}
	track := v.wantsMutations() && !mutationHooksSkipped(ctx)
	before := mutationState{}
	if track {
		before = v.captureMutation(phys)
	}
	ev := FileMutation{
		Ctx:        ctx,
		Op:         MutationAdd,
		Path:       rel,
		Before:     before.data,
		BeforeHash: before.hash,
		BeforeSize: before.size,
		Truncated:  before.truncated,
	}
	if before.exists {
		ev.Op = MutationModify
	}
	if track {
		v.hooks.beforeMutation.Apply(ev)
	}
	if IsRestore(ctx) {
		if err := writeRestoreFile(phys, data); err != nil {
			return "", err
		}
	} else if err := v.atomicWrite(phys, data, !syncSkipped(ctx)); err != nil {
		return "", err
	}
	hash := hashBytes(data)
	v.setSnapshot(rel, hash)
	v.debug("vfs: wrote %s (%d bytes)", rel, len(data))

	ev.After = data
	ev.AfterHash = hash
	ev.AfterSize = int64(len(data))
	if track {
		v.hooks.afterMutation.Apply(ev)
	}

	out := ""
	tc := v.hooks.afterWrite.Apply(TransformContext{Path: rel, Content: out, Ctx: ctx})
	return tc.Content, nil
}

func (v *VFS) Edit(vpath, oldString, newString string, replaceAll bool) (string, error) {
	return v.EditCtx(context.Background(), vpath, oldString, newString, replaceAll)
}

func (v *VFS) EditCtx(ctx context.Context, vpath, oldString, newString string, replaceAll bool) (string, error) {
	phys, rel, _, err := v.resolveWriteCheckedCtx(ctx, OpEdit, vpath)
	if err != nil {
		return "", err
	}

	snapshot, ok := v.snapshots.get(rel)
	if !ok {
		return "", ErrReadRequired
	}

	data, err := os.ReadFile(phys)
	if err != nil {
		return "", ErrNotFound
	}
	if hashBytes(data) != snapshot {
		return "", ErrFileChanged
	}

	strData := string(data)
	matchCount := strings.Count(strData, oldString)

	if matchCount == 0 {
		return "", ErrNoMatch
	}

	if !replaceAll && matchCount > 1 {
		return "", ErrMultipleMatch
	}

	occurrences := 1
	if replaceAll {
		occurrences = -1
	}
	content, changed := replaceOccurrences(string(data), oldString, newString, occurrences)
	if !changed {
		return "", ErrNoMatch
	}
	track := v.wantsMutations() && !mutationHooksSkipped(ctx)
	ev := FileMutation{
		Ctx:        ctx,
		Op:         MutationModify,
		Path:       rel,
		Before:     data,
		BeforeHash: snapshot,
		BeforeSize: int64(len(data)),
	}
	if track {
		v.hooks.beforeMutation.Apply(ev)
	}
	if IsRestore(ctx) {
		if err := writeRestoreFile(phys, []byte(content)); err != nil {
			return "", err
		}
	} else if err := v.atomicWrite(phys, []byte(content), !syncSkipped(ctx)); err != nil {
		return "", err
	}

	after := []byte(content)
	hash := hashBytes(after)
	v.setSnapshot(rel, hash)
	v.debug("vfs: edited %s", rel)

	ev.After = after
	ev.AfterHash = hash
	ev.AfterSize = int64(len(after))
	if track {
		v.hooks.afterMutation.Apply(ev)
	}

	out := ""
	tc := v.hooks.afterWrite.Apply(TransformContext{Path: rel, Content: out, Ctx: ctx})
	return tc.Content, nil
}

func (v *VFS) Delete(vpath string) error {
	return v.DeleteCtx(context.Background(), vpath)
}

func (v *VFS) DeleteCtx(ctx context.Context, vpath string) error {
	phys, rel, _, err := v.resolveWriteCheckedCtx(ctx, OpDelete, vpath)
	if err != nil {
		return err
	}

	ev := v.hooks.onDelete.Apply(FileDelete{Path: rel})
	if ev.Path != rel {
		phys, rel, _, err = v.resolveWriteCheckedCtx(ctx, OpDelete, ev.Path)
		if err != nil {
			return err
		}
	}

	track := v.wantsMutations() && !mutationHooksSkipped(ctx)
	before := mutationState{}
	if track {
		before = v.captureMutation(phys)
	}
	mutation := FileMutation{
		Ctx:        ctx,
		Op:         MutationDelete,
		Path:       rel,
		Before:     before.data,
		BeforeHash: before.hash,
		BeforeSize: before.size,
		Truncated:  before.truncated,
	}
	if track {
		v.hooks.beforeMutation.Apply(mutation)
	}

	if err := os.Remove(phys); err != nil {
		return err
	}
	v.snapshots.delete(rel)
	v.debug("vfs: deleted %s", rel)

	if track {
		v.hooks.afterMutation.Apply(mutation)
	}
	return nil
}

const mutationCaptureLimit = 8 << 20

type mutationState struct {
	exists    bool
	data      []byte
	hash      string
	size      int64
	truncated bool
}

func (v *VFS) captureMutation(phys string) mutationState {
	st := mutationState{}
	fi, err := os.Stat(phys)
	if err != nil || fi.IsDir() {
		return st
	}
	st.exists = true
	st.size = fi.Size()
	if fi.Size() > mutationCaptureLimit {
		st.truncated = true
		return st
	}
	data, err := os.ReadFile(phys)
	if err != nil {
		st.truncated = true
		return st
	}
	st.data = data
	st.hash = hashBytes(data)
	st.size = int64(len(data))
	return st
}

func (v *VFS) atomicWrite(phys string, data []byte, syncFile bool) error {
	dir := filepath.Dir(phys)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".pegg-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if syncFile {
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	mode := os.FileMode(0o644)
	if fi, err := os.Stat(phys); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpName, phys); err != nil {
		return err
	}
	tmpName = ""
	return nil
}

func replaceOccurrences(s, old, new string, n int) (string, bool) {
	if old == "" {
		return s, false
	}
	count := strings.Count(s, old)
	if count == 0 {
		return s, false
	}
	limit := count
	if n >= 0 && n < limit {
		limit = n
	}
	if limit == 0 {
		return s, false
	}
	return strings.Replace(s, old, new, limit), true
}
