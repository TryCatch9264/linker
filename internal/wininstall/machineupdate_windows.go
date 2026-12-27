//go:build windows

package wininstall

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"github.com/chenhg5/linker/internal/update"
)

// The update steps' failures that have exit codes of their own.
var (
	errNotNewer   = errors.New("the update is not newer than the installed Linker")
	errNoPrevious = errors.New("no previous version is kept")
)

// sumsFetcher fetches release version's SHA256SUMS (tests supply one).
type sumsFetcher func(version, proxy string) ([]byte, error)

// RunUpdateStep runs an elevated update step (ParseUpdateArgs) for all
// users. The caller exits with ExitCode of the result.
func RunUpdateStep(a UpdateArgs) error {
	l := Layout{Machine: DefaultMachineLayout()}
	switch a.Step {
	case StepApply:
		return applyUpdate(l, a, fetchSums)
	case StepRollback:
		return rollbackMachine(l)
	case StepForgetPrev:
		return forgetMachinePrevious(l)
	}
	return errors.New("not an update step")
}

// InstalledVersion is the version of the all-users program, or "".
func InstalledVersion() string {
	l := Layout{Machine: DefaultMachineLayout()}
	if !l.Machine.Valid() {
		return ""
	}
	_, have := l.versions(l.Machine.InstallExe())
	return have
}

// elevatedStep runs f as an elevated update step: with the all-users
// folders checked and held, and what it did written to install.log.
func elevatedStep(l Layout, what string, f func() error) error {
	m := l.Machine
	if !m.Valid() {
		return errors.New("the Program Files and ProgramData folders cannot be found")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New(what + " for all users needs administrator rights")
	}
	return winio.RunWithPrivilege("SeRestorePrivilege", func() (result error) {
		locks, err := machineFolders(m)
		if err != nil {
			return err
		}
		defer locks.close()
		defer func() { machineLog(m, "%s: %v", what, result) }()
		// Folders below the checked state folder: when there, they must be
		// as Linker made them too.
		for _, d := range []struct {
			path      string
			adminOnly bool
		}{{m.StagingDir(), true}, {m.PreviousDir(), false}} {
			if _, err := os.Lstat(d.path); err == nil {
				h, err := openChecked(d.path, d.adminOnly, false)
				if err != nil {
					return err
				}
				windows.CloseHandle(h)
			}
		}
		return f()
	})
}

// applyUpdate installs the update a.File, which should be release
// a.Version. It copies the file into its own staging folder first and
// checks that copy, the file it installs, against the release's
// SHA256SUMS, fetched here. Only a newer version is installed; the one
// it replaces is kept for going back.
func applyUpdate(l Layout, a UpdateArgs, sums sumsFetcher) error {
	m := l.Machine
	return elevatedStep(l, "update to "+a.Version, func() error {
		_, have := l.versions(m.InstallExe())
		if have == "" {
			return errors.New("Linker is not installed for all users")
		}
		if !update.Newer(have, a.Version) {
			return fmt.Errorf("%w (%s is installed)", errNotNewer, have)
		}
		fi, err := os.Stat(a.File)
		if err != nil {
			return fmt.Errorf("the update: %w", err)
		}
		if !fi.Mode().IsRegular() || fi.Size() > maxUpdateSize {
			return fmt.Errorf("the update is not a file Linker installs: %w", update.ErrChecksum)
		}
		staged, err := newStaging(m)
		if err != nil {
			return err
		}
		defer os.RemoveAll(m.StagingDir())
		if err := copyFile(a.File, staged); err != nil {
			return fmt.Errorf("copy the update: %w", err)
		}
		body, err := sums(a.Version, a.Proxy)
		if err != nil {
			return fmt.Errorf("fetch the release's SHA256SUMS: %w", err)
		}
		want, err := update.Checksum(body, update.AssetName(a.Version, "windows", runtime.GOARCH))
		if err != nil {
			return err
		}
		if got, err := update.FileSum(staged); err != nil || got != want {
			return fmt.Errorf("the update does not match %s's SHA256SUMS: %w", a.Version, update.ErrChecksum)
		}
		return replaceKeeping(l, staged, have, a.Version)
	})
}

// rollbackMachine puts the kept previous version back, once its SHA-256
// matches the note the update step wrote. It takes no file from the
// caller. The version it replaces is kept in turn, so going back can be
// undone too.
func rollbackMachine(l Layout) error {
	m := l.Machine
	return elevatedStep(l, "go back", func() error {
		p, err := m.ReadPrevious()
		if err != nil {
			return fmt.Errorf("%w: %v", errNoPrevious, err)
		}
		kept := filepath.Join(m.PreviousDir(), ExeName)
		if sum, err := update.FileSum(kept); err != nil || sum != p.SHA256 {
			_ = m.forgetPrevious()
			return fmt.Errorf("%w: the kept copy of %s does not match its checksum", errNoPrevious, p.Version)
		}
		_, have := l.versions(m.InstallExe())
		staged, err := newStaging(m)
		if err != nil {
			return err
		}
		defer os.RemoveAll(m.StagingDir())
		if err := copyFile(kept, staged); err != nil {
			return err
		}
		return replaceKeeping(l, staged, have, p.Version)
	})
}

// maxUpdateSize bounds the file an update step copies: a release's
// Linker.exe is far smaller.
const maxUpdateSize = 1 << 30

// newStaging makes an empty staging folder, administrators only (it holds
// the update before it is checked), and returns the staged program's path.
func newStaging(m MachineLayout) (string, error) {
	if err := os.RemoveAll(m.StagingDir()); err != nil {
		return "", err
	}
	h, err := protectedDir(m.StagingDir(), true)
	if err != nil {
		return "", err
	}
	windows.CloseHandle(h)
	return filepath.Join(m.StagingDir(), ExeName), nil
}

// forgetMachinePrevious removes the kept previous version.
func forgetMachinePrevious(l Layout) error {
	return elevatedStep(l, "remove the kept previous version", func() error {
		return l.Machine.forgetPrevious()
	})
}

// replaceKeeping installs staged (version to) over the all-users program
// (version have), keeping the replaced one and noting it in
// previous.json. Without a kept copy (no room) there is no note.
func replaceKeeping(l Layout, staged, have, to string) error {
	m := l.Machine
	if err := update.ReplaceExe(staged, m.InstallExe(), m.PreviousDir()); err != nil {
		return err
	}
	kept := filepath.Join(m.PreviousDir(), ExeName)
	sum, err := update.FileSum(kept)
	if err != nil || have == "" {
		_ = m.forgetPrevious()
		return nil
	}
	if err := m.writePrevious(MachinePrevious{Version: have, To: to, At: time.Now().UTC(), SHA256: sum}); err != nil {
		_ = m.forgetPrevious()
		machineLog(m, "the replaced %s was not kept: %v", have, err)
	}
	return nil
}

// fetchSums fetches release version's SHA256SUMS over HTTPS: through the
// person's Linker first when given, then directly.
func fetchSums(version, proxy string) ([]byte, error) {
	var clients []*http.Client
	if proxy != "" {
		clients = append(clients, sumsClient(&url.URL{Scheme: "http", Host: proxy}))
	}
	clients = append(clients, sumsClient(nil))
	var errs []error
	for _, c := range clients {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		body, err := update.Fetch(ctx, c, update.SumsURL(version))
		cancel()
		if err == nil {
			return body, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

// sumsClient is an HTTPS client, through proxy when set, that follows
// only HTTPS redirects.
func sumsClient(proxy *url.URL) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	if proxy != nil {
		tr.Proxy = http.ProxyURL(proxy)
	}
	return &http.Client{
		Timeout:   45 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" {
				return errors.New("redirected to an address that is not https")
			}
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}
