//go:build !unix && !windows

package plugin

import "os/exec"

func configureSubprocess(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}
