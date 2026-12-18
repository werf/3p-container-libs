//go:build linux

package overlay

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	graphdriver "go.podman.io/storage/drivers"
)

func TestInitRefusesFlaggedStorageWithoutFuseOverlayfs(t *testing.T) {
	home := t.TempDir()
	runhome := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(home, mountProgramFlagFile), []byte("true"), 0o600))
	t.Setenv("PATH", t.TempDir())

	driver, err := Init(home, graphdriver.Options{RunRoot: runhome})
	require.ErrorContains(t, err, "fuse-overlayfs")
	require.Nil(t, driver)
}
