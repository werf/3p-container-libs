//go:build linux

package overlay

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"go.podman.io/storage/pkg/archive"
	"go.podman.io/storage/pkg/system"
)

func scanForMountProgramIndicators(home string) (detected bool, err error) {
	driverHome := home
	if filepath.Base(home) != "overlay" {
		driverHome = filepath.Join(home, "overlay")
	}

	layers, err := os.ReadDir(driverHome)
	if err != nil {
		return false, err
	}

	for _, layer := range layers {
		if !layer.IsDir() {
			continue
		}
		switch layer.Name() {
		case "l", "staging", "tempdirs":
			continue
		}

		diff := filepath.Join(driverHome, layer.Name(), "diff")
		err := filepath.WalkDir(diff, mountProgramIndicatorWalker(diff, &detected))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				continue
			}
			return false, err
		}
		if detected {
			return true, nil
		}
	}

	return false, nil
}

func mountProgramIndicatorWalker(home string, detected *bool) fs.WalkDirFunc {
	return func(path string, _ fs.DirEntry, err error) error {
		if *detected {
			return fs.SkipDir
		}
		if err != nil {
			if path != home && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)) {
				return nil
			}
			return err
		}
		basename := filepath.Base(path)
		if strings.HasPrefix(basename, archive.WhiteoutPrefix) {
			*detected = true
			return fs.SkipDir
		}
		xattrs, err := system.Llistxattr(path)
		if err != nil && !errors.Is(err, system.ENOTSUP) {
			if path != home && (errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)) {
				return nil
			}
			return err
		}
		for _, xattr := range xattrs {
			if strings.HasPrefix(xattr, "user.fuseoverlayfs.") || strings.HasPrefix(xattr, "user.containers.") {
				*detected = true
				return fs.SkipDir
			}
		}
		return nil
	}
}
