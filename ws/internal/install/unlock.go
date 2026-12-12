package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
)

// UnlockOn adds an SSH key of machine ("" for the ones ssh-add takes by
// itself) to the agent there with release version's herdr-tools, which gets
// the passphrase on stdin.
func UnlockOn(ctx context.Context, machine, version, key string, passphrase []byte) error {
	args := []string{"unlock"}
	if key != "" {
		args = append(args, key)
	}
	argv := ThereArgv(machine, version, args...)
	cmd := exec.CommandContext(ctx, "hc", slices.Insert(argv, 1, "-i")...)
	cmd.Stdin = bytes.NewReader(append(slices.Clone(passphrase), '\n'))
	var errb bytes.Buffer
	cmd.Stderr = &errb
	err := cmd.Run()
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		return errors.New(failure(errb.String(), exited.ExitCode()))
	}
	if err != nil {
		return fmt.Errorf("hc: %w", err)
	}
	return nil
}
