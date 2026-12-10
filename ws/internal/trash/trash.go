// Package trash moves files and folders to the Trash of the system, so the
// person can bring them back.
package trash

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// Move moves path to the Trash of the system.
func Move(ctx context.Context, path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/trash", path)
	case "linux":
		cmd = exec.CommandContext(ctx, "gio", "trash", "--", path)
	default:
		return fmt.Errorf("moving to the Trash is not supported on %s", runtime.GOOS)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("move %s to the Trash: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}
