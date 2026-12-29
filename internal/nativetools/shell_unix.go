//go:build !windows

package nativetools

import (
	"context"
	"os/exec"
)

// shellCommand 在 Unix 上沿用既有口径：bash -c <script>。
func shellCommand(ctx context.Context, script string) *exec.Cmd {
	return exec.CommandContext(ctx, "bash", "-c", script)
}
