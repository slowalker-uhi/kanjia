package runtime

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"kanjia/internal/store"
)

type archiveVolume struct {
	path     string
	real     string
	root     *os.Root
	info     os.FileInfo
	id       storageID
	mount    uint64
	syncFile func(*os.File) error
}

var errArchiveVolumeChanged = errors.New("archive: configured destination volume changed")

func (r *Runtime) archiveVolume(ctx context.Context, path string, move bool) (archiveVolume, error) {
	var v archiveVolume
	saved, known, err := r.st.GetStorageIdentity(ctx, path)
	if err != nil {
		return v, err
	}
	// A move must never create a missing mount point. Copy-only first use
	// retains automatic directory creation for a new archive path.
	if !known && !move {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return v, fmt.Errorf("创建归档目录失败: %w", err)
		}
	}
	if move && runtime.GOOS != "linux" {
		return v, errors.New("archive: move requires Linux mount identity and atomic no-replace rename; copy mode is available")
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return v, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return v, err
	}
	defer func() {
		if err != nil {
			root.Close()
		}
	}()
	dir, err := root.Open(".")
	if err != nil {
		return v, err
	}
	defer dir.Close()
	info, err := dir.Stat()
	if err != nil {
		return v, err
	}
	id, mount, identity, err := archiveMount(dir, real)
	if err != nil {
		return v, fmt.Errorf("archive: cannot identify destination volume: %w", err)
	}
	prior := storageID{Source: saved.Source, FSType: saved.FSType, MountPoint: saved.MountPoint}
	if known && (!prior.sameVolume(id) || saved.Note != identity) {
		err = errArchiveVolumeChanged
		return v, err
	}
	v = archiveVolume{path: path, real: real, root: root, info: info, id: id, mount: mount, syncFile: (*os.File).Sync}
	err = v.check(path)
	if err == nil && !known && runtime.GOOS == "linux" {
		err = r.st.RecordArchiveIdentity(ctx, store.StorageIdentity{
			Root: path, Source: id.Source, FSType: id.FSType, MountPoint: id.MountPoint,
			Major: int(id.Major), Minor: int(id.Minor), UpdatedMS: time.Now().UnixMilli(),
			Note: identity,
		})
	}
	if err != nil {
		return archiveVolume{}, err
	}
	return v, nil
}

func (v archiveVolume) check(path string) error {
	info, err := os.Lstat(v.path)
	if err != nil || !info.IsDir() || !os.SameFile(v.info, info) {
		return errors.New("archive: destination root changed")
	}
	rel, err := filepath.Rel(v.path, path)
	if err != nil {
		return err
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	if real != filepath.Join(v.real, rel) {
		return errors.New("archive: unexpected symlink in destination")
	}
	mount, err := archivePathMount(path)
	if err != nil {
		return err
	}
	if mount != v.mount {
		return errArchiveVolumeChanged
	}
	return nil
}

func (v archiveVolume) checkHandle(f *os.File) error {
	mount, err := archiveFileMount(f)
	if err != nil {
		return err
	}
	if mount != v.mount {
		return errArchiveVolumeChanged
	}
	return nil
}

// On success the verified file (including reused copies), its name and all
// newly created ancestor entries through the pre-existing archive root have
// been synced. A failure at any step prevents the index CAS and retirement.
func (v archiveVolume) syncMove(ctx context.Context, target *os.File, rel string) error {
	if err := v.syncFile(target); err != nil {
		return fmt.Errorf("archive: sync target: %w", err)
	}
	for name := filepath.Dir(rel); ; name = filepath.Dir(name) {
		if err := ctx.Err(); err != nil {
			return err
		}
		dir, err := v.root.Open(name)
		if err != nil {
			return err
		}
		if err = v.checkHandle(dir); err == nil {
			err = v.syncFile(dir)
		}
		dir.Close()
		if err != nil {
			return fmt.Errorf("archive: sync destination directory: %w", err)
		}
		if name == "." {
			return nil
		}
	}
}

func openArchiveFile(path string) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errors.New("archive: segment path is not a regular file")
	}
	f, err := openArchiveRead(path)
	if err != nil {
		// Lstat found a file. A disappearing file is an identity conflict,
		// so the caller must not treat it as an empty destination.
		return nil, nil, fmt.Errorf("archive: cannot open observed file: %w: %w", store.ErrSegmentIdentityChanged, err)
	}
	info, err := f.Stat()
	if err != nil || !sameArchiveFile(before, info) {
		f.Close()
		return nil, nil, store.ErrSegmentIdentityChanged
	}
	return f, info, nil
}

func sameArchiveFile(want, got os.FileInfo) bool {
	return got.Mode().IsRegular() && os.SameFile(want, got) && want.Size() == got.Size() && want.ModTime().Equal(got.ModTime())
}

func checkArchiveFile(path string, want os.FileInfo) error {
	got, err := os.Lstat(path)
	if err != nil || !sameArchiveFile(want, got) {
		return store.ErrSegmentIdentityChanged
	}
	return nil
}

// Check the entire observed file using fixed buffers and a context check
// between chunks. The final read also rejects growth beyond the observed size.
func compareArchiveContent(ctx context.Context, src, dest io.Reader, size int64) error {
	a, b := make([]byte, 64*1024), make([]byte, 64*1024)
	for left := size; left > 0; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(int64(len(a)), left)
		if _, err := io.ReadFull(src, a[:n]); err != nil {
			return fmt.Errorf("archive: read source during verification: %w", err)
		}
		if _, err := io.ReadFull(dest, b[:n]); err != nil {
			return fmt.Errorf("archive: read destination during verification: %w", err)
		}
		if !bytes.Equal(a[:n], b[:n]) {
			return errors.New("archive: destination content differs from source")
		}
		left -= n
	}
	for _, file := range []io.Reader{src, dest} {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n, err := io.ReadFull(file, a[:1]); n != 0 || !errors.Is(err, io.EOF) {
			return errors.New("archive: file changed size or could not be read during verification")
		}
	}
	return ctx.Err()
}

func copyArchiveFile(ctx context.Context, src *os.File, srcInfo os.FileInfo, dest string, v archiveVolume) (os.FileInfo, error) {
	parent := filepath.Dir(dest)
	rel, err := filepath.Rel(v.path, parent)
	if err != nil {
		return nil, err
	}
	dir, err := v.root.OpenRoot(rel)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	work, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	err = v.checkHandle(work)
	work.Close()
	if err != nil {
		return nil, err
	}
	parentInfo, err := dir.Stat(".")
	if err != nil {
		return nil, err
	}
	// Exclusive creation and a name owned by this attempt make cleanup safe.
	tmp := ".archive-" + rand.Text() + ".tmp"
	out, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return nil, err
	}
	defer dir.Remove(tmp)
	_, err = io.CopyN(out, &archiveContextReader{ctx, io.NewSectionReader(src, 0, srcInfo.Size())}, srcInfo.Size())
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = out.Sync()
	}
	var info os.FileInfo
	if err == nil {
		info, err = out.Stat()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if err := v.check(parent); err != nil {
		return nil, err
	}
	current, err := os.Lstat(parent)
	if err != nil || !os.SameFile(parentInfo, current) {
		return nil, errors.New("archive: destination directory changed before publishing")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := publishArchiveTemp(dir, tmp, filepath.Base(dest)); err != nil {
		return nil, fmt.Errorf("archive: publish without replacing destination: %w", err)
	}
	return info, nil
}

type archiveContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *archiveContextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
