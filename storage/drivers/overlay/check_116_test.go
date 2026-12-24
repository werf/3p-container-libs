//go:build linux

package overlay

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"go.podman.io/storage/pkg/system"
)

func newMountProgramTestStorage(t *testing.T) (string, string, string) {
	t.Helper()

	graphRoot := filepath.Join(t.TempDir(), "storage")
	driverHome := filepath.Join(graphRoot, "overlay")
	diff := filepath.Join(driverHome, "layer-1", "diff")
	require.NoError(t, os.MkdirAll(diff, 0o700))

	return graphRoot, driverHome, diff
}

func setFuseOverlayfsTestXattr(t *testing.T, path string) {
	t.Helper()

	err := system.Lsetxattr(path, "user.fuseoverlayfs.origin", []byte("x"), 0)
	if errors.Is(err, system.ENOTSUP) || errors.Is(err, syscall.EPERM) {
		t.Skipf("filesystem does not support user xattrs: %v", err)
	}
	require.NoError(t, err)
}

func TestMountProgramIndicatorWalkerStaleDirectory(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "subdir")
	require.NoError(t, os.Mkdir(dir, 0o700))
	entries, err := os.ReadDir(home)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	entry := entries[0]
	require.True(t, entry.IsDir())
	require.NoError(t, os.Remove(dir))
	require.NoError(t, os.WriteFile(dir, nil, 0o600))
	_, readErr := os.ReadDir(dir)
	require.ErrorIs(t, readErr, syscall.ENOTDIR)

	detected := false
	walk := mountProgramIndicatorWalker(home, &detected)
	require.NoError(t, walk(dir, entry, readErr))
	require.False(t, detected)

	whiteout := filepath.Join(home, ".wh.deleted")
	require.NoError(t, os.WriteFile(whiteout, nil, 0o600))
	info, err := os.Lstat(whiteout)
	require.NoError(t, err)
	require.ErrorIs(t, walk(whiteout, fs.FileInfoToDirEntry(info), nil), fs.SkipDir)
	require.True(t, detected)
}

func TestMountProgramIndicatorWalkerErrors(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "subdir")
	require.NoError(t, os.Mkdir(dir, 0o700))
	info, err := os.Lstat(dir)
	require.NoError(t, err)
	directory := fs.FileInfoToDirEntry(info)
	file := filepath.Join(home, "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	info, err = os.Lstat(file)
	require.NoError(t, err)

	for _, test := range []struct {
		name    string
		path    string
		entry   fs.DirEntry
		err     error
		wantErr bool
	}{
		{"root", home, directory, syscall.ENOTDIR, true},
		{"missing entry", dir, nil, syscall.ENOTDIR, false},
		{"missing file", file, fs.FileInfoToDirEntry(info), syscall.ENOENT, false},
		{"file", file, fs.FileInfoToDirEntry(info), syscall.ENOTDIR, false},
		{"permission", dir, directory, syscall.EACCES, true},
		{"IO", dir, directory, syscall.EIO, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			detected := false
			walk := mountProgramIndicatorWalker(home, &detected)
			pathErr := &os.PathError{Op: "open", Path: test.path, Err: test.err}
			walkErr := walk(test.path, test.entry, pathErr)
			if test.wantErr {
				require.ErrorIs(t, walkErr, pathErr)
			} else {
				require.NoError(t, walkErr)
			}
			require.False(t, detected)
		})
	}
}

func TestScanForMountProgramIndicators(t *testing.T) {
	t.Run("finds a FUSE xattr on a regular file from graph root and driver home", func(t *testing.T) {
		graphRoot, driverHome, diff := newMountProgramTestStorage(t)
		file := filepath.Join(diff, "copied-up-file")
		require.NoError(t, os.WriteFile(file, nil, 0o600))
		setFuseOverlayfsTestXattr(t, file)

		for _, home := range []string{graphRoot, driverHome} {
			detected, err := scanForMountProgramIndicators(home)
			require.NoError(t, err)
			require.True(t, detected, home)
		}
	})

	t.Run("ignores whiteout names outside layer diffs", func(t *testing.T) {
		graphRoot, driverHome, diff := newMountProgramTestStorage(t)
		for _, dir := range []string{
			filepath.Join(driverHome, "staging"),
			filepath.Join(driverHome, "layer-1", "merged"),
			filepath.Join(driverHome, "layer-1", "work"),
			filepath.Join(driverHome, "tempdirs"),
		} {
			require.NoError(t, os.MkdirAll(dir, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".wh.deleted"), nil, 0o600))
		}
		require.DirExists(t, diff)

		for _, home := range []string{graphRoot, driverHome} {
			detected, err := scanForMountProgramIndicators(home)
			require.NoError(t, err)
			require.False(t, detected, home)
		}
	})

	t.Run("does not follow a symlink outside layer diffs to a FUSE xattr", func(t *testing.T) {
		graphRoot, _, diff := newMountProgramTestStorage(t)
		target := filepath.Join(graphRoot, "staging", "copied-up-file")
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o700))
		require.NoError(t, os.WriteFile(target, nil, 0o600))
		setFuseOverlayfsTestXattr(t, target)
		require.NoError(t, os.Symlink(target, filepath.Join(diff, "file-link")))

		detected, err := scanForMountProgramIndicators(filepath.Join(graphRoot, "overlay"))
		require.NoError(t, err)
		require.False(t, detected)
	})
}
