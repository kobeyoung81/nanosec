package tool

import (
	"os"
	"path/filepath"
)

// This file holds the only place the edit tool touches the filesystem for a
// write: resolve the real target, prove it can be written, and replace it
// atomically. Everything above it decides *what* to write; nothing above it
// calls os.WriteFile on a user file.

// resolveTarget resolves the symlinks of an already containment-checked path and
// returns the file the bytes must land in. A dangling link fails here, which is
// the same answer the caller would get from stat: the target does not exist.
func resolveTarget(safe string) (string, error) {
	return filepath.EvalSymlinks(safe)
}

// probeWritableFile opens the target for writing and closes it again, without
// truncating or writing. Permission bits alone cannot answer the question: an
// ACL or a read-only mount is invisible in the mode, and a directory that is
// not writable does not show up in the file's own bits either.
func probeWritableFile(resolved string) error {
	f, err := os.OpenFile(resolved, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	return f.Close()
}

// probeWritableDir proves the directory accepts a new entry by creating one and
// removing it. The atomic replace needs that: a temporary file is created next
// to the target, because a rename across directories is not atomic and may fail
// with EXDEV.
func probeWritableDir(dir string) error {
	f, err := os.CreateTemp(dir, ".edit-probe-*")
	if err != nil {
		return err
	}
	name := f.Name()
	if cerr := f.Close(); cerr != nil {
		_ = os.Remove(name)
		return cerr
	}
	return os.Remove(name)
}

// atomicReplace writes data to a temporary file in the target's directory, gives
// it the original mode, and renames it over the target. A reader sees either the
// old file or the new one, never a half-written one; a failed write leaves the
// original untouched and no temporary behind.
//
// The rename replaces one directory entry. A symlink resolved earlier keeps
// pointing at the same target, and a hard link's other names keep the old inode.
func atomicReplace(resolved string, data []byte, mode os.FileMode) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(resolved), ".edit-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()

	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(mode.Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, resolved)
}
