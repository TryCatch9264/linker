package main

import (
	"errors"
	"os"

	"github.com/chenhg5/linker/internal/update"
	"github.com/chenhg5/linker/internal/wininstall"
)

// errAllUsersUpdate: Linker installed for everyone is in Program Files,
// which this Linker may not change; updating it there asks for
// administrator rights, which comes with the next part of the all-users
// install (docs/design-windows-all-users.md).
var errAllUsersUpdate = errors.New("Linker is installed for everyone on this computer, and this version cannot update it there yet. An administrator can download the new Linker.exe and run it with --install-all-users")

// installUpdate replaces this app's .exe with the downloaded one and restarts.
func installUpdate(newExe string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if wininstall.RunsForAllUsers(exe) {
		return errAllUsersUpdate
	}
	if err := update.InstallWindows(newExe, exe, os.Getpid(), true); err != nil {
		return err
	}
	go quitForUpdate()
	return nil
}

// updateInstaller is how this app installs a downloaded update.
func updateInstaller() func(string) error { return installUpdate }
