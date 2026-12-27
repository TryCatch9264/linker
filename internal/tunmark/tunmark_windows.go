package tunmark

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/chenhg5/linker/internal/core"
)

// name is the computer-wide object whose existence is the mark. Creating
// an object in Global\ needs SeCreateGlobalPrivilege (administrators and
// services), and its permissions give only SYSTEM and Administrators
// access, so an account that is not an administrator can neither make
// nor hold it.
const name = `Global\LinkerEnhancedMode`

const sddl = "D:P(A;;GA;;;SY)(A;;GA;;;BA)"

// held counts this process's TUN cores: the mark is made for the first
// and dropped after the last, so a process restarting its own core
// (a reload, the Helper's restore) never refuses itself.
var held struct {
	mu sync.Mutex
	n  int
	h  windows.Handle
}

// Hold marks that this process runs enhanced mode, until release. It
// fails with core.ErrTUNOtherAccount when another process holds the mark.
func Hold() (release func(), err error) {
	return hold(name)
}

func hold(name string) (func(), error) {
	held.mu.Lock()
	defer held.mu.Unlock()
	if held.n == 0 {
		h, err := create(name)
		if err != nil {
			return nil, err
		}
		held.h = h
	}
	held.n++
	var once sync.Once
	return func() {
		once.Do(func() {
			held.mu.Lock()
			defer held.mu.Unlock()
			if held.n--; held.n == 0 {
				windows.CloseHandle(held.h)
				held.h = 0
			}
		})
	}, nil
}

// create makes the mark, in one step: an object that already exists, or
// one this process may not open, is another account's.
func create(name string) (windows.Handle, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return 0, err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateMutex(sa, false, p)
	switch {
	case errors.Is(err, windows.ERROR_ALREADY_EXISTS):
		if h != 0 {
			windows.CloseHandle(h)
		}
		return 0, core.ErrTUNOtherAccount
	case errors.Is(err, windows.ERROR_ACCESS_DENIED):
		return 0, core.ErrTUNOtherAccount
	case err != nil:
		return 0, fmt.Errorf("mark enhanced mode as on: %w", err)
	}
	return h, nil
}

// InUse reports whether another process holds the mark. It only looks:
// starting enhanced mode relies on Hold, which checks and marks in one
// step.
func InUse() bool {
	held.mu.Lock()
	mine := held.n > 0
	held.mu.Unlock()
	return !mine && inUse(name)
}

func inUse(name string) bool {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return false
	}
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, p)
	if err == nil {
		windows.CloseHandle(h)
		return true
	}
	return errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
