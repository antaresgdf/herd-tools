package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"herdr-tools/ws/internal/install"
	"herdr-tools/ws/internal/unlock"
)

// offerWait is how long an offer waits for the dialog, which connects at once.
const offerWait = 30 * time.Second

// unlockRun bounds the unlocking itself: a round trip to the machine and ssh-add.
const unlockRun = time.Minute

// unlock adds an SSH key to the agent. On this machine the passphrase comes on
// stdin. With -on it comes from the mods' dialog: exec gives a mod no stdin, so
// this prints where a process left behind (-serve) takes it, once, and ends.
func (c *cli) unlock(args []string) error {
	fs := c.flags("unlock")
	on := fs.String("on", "", "the machine (hc machine ls) whose key to unlock")
	serve := fs.Bool("serve", false, "with -on: take the passphrase itself (unlock -on starts this)")
	if err := c.parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 1 || (*serve && *on == "") {
		return c.usageError("unlock takes -on MACHINE and one key file")
	}
	key := fs.Arg(0)
	if key != "" && !strings.HasPrefix(key, "/") {
		return c.usageError("name the key file by its absolute path")
	}
	if *on == "" {
		return unlock.Key(c.ctx, key, os.Stdin)
	}
	if !*serve {
		return c.offerUnlock(*on, key)
	}
	st, err := install.ReadState(c.paths)
	if err != nil {
		return err
	}
	ln, offer, err := unlock.Listen()
	if err != nil {
		return err
	}
	if err := json.NewEncoder(c.stdout).Encode(offer); err != nil {
		return err
	}
	return unlock.Take(c.ctx, ln, offer.Token, offerWait, func(ctx context.Context, passphrase []byte) error {
		ctx, cancel := context.WithTimeout(ctx, unlockRun)
		defer cancel()
		return install.UnlockOn(ctx, *on, st.Version, key, passphrase)
	})
}

// offerUnlock starts unlock -serve on its own and passes on the line it prints.
func (c *cli) offerUnlock(machine, key string) error {
	st, err := install.ReadState(c.paths)
	if err != nil {
		return err
	}
	if st.Version == "" {
		return errors.New("install herdr-tools here first")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"unlock", "-serve", "-on", machine}
	if key != "" {
		args = append(args, key)
	}
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it outlives this run
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		return fmt.Errorf("the passphrase cannot be taken: %w", errors.Join(err, cmd.Wait()))
	}
	if _, err := fmt.Fprint(c.stdout, line); err != nil {
		return err
	}
	return cmd.Process.Release()
}
