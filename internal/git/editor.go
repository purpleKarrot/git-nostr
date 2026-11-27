// SPDX-License-Identifier: ISC

package git

import (
	"context"
	"fmt"
	"os"
	"os/exec"
)

// EditFile opens path using the configured Git editor and waits for it to exit.
func EditFile(ctx context.Context, path string) error {
	out, err := run(ctx, "", "var", "GIT_EDITOR")
	if err != nil {
		return fmt.Errorf("resolve Git editor: %w", err)
	}

	// Git treats the editor value as a shell command and passes the path separately.
	cmd := exec.CommandContext(ctx, "sh", "-c", trimLine(out)+` "$@"`, "git-editor", path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("run Git editor: %w", err)
	}

	return nil
}
