package config

import (
	"errors"
	"os"
	"path/filepath"
)

var errTooManyLinks = errors.New("too many levels of symbolic links")

// WriteFileAtomic writes data to path through a temp file in the same
// directory and a rename, so a crash or a full disk never leaves a
// half-written config behind. A path that is a symlink is written
// through: the file it points to is replaced, and the link stays. An
// existing file keeps its mode; a new one gets perm, in a directory
// created 0700 when missing.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	path, err := ResolveLink(path)
	if err != nil {
		return err
	}
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
		perm = st.Mode().Perm()
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { tmp.Close(); os.Remove(name) }
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// ResolveLink is the file a symlink at path points to, through every
// link in the chain (a dangling link's target too, so a write creates
// it); any other path comes back as is.
func ResolveLink(path string) (string, error) {
	for range 40 {
		st, err := os.Lstat(path)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			return path, nil
		}
		dst, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(dst) {
			// relative to the link's directory as the kernel sees it: a
			// symlinked parent resolved first, or ".." climbs the wrong tree
			dir := filepath.Dir(path)
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				dir = real
			}
			dst = filepath.Join(dir, dst)
		}
		path = dst
	}
	return "", &os.PathError{Op: "resolve", Path: path, Err: errTooManyLinks}
}
