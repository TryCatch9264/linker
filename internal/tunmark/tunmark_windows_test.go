package tunmark

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/chenhg5/linker/internal/core"
)

// testName is a mark of this test's own, in the session namespace.
func testName(t *testing.T) string {
	return fmt.Sprintf(`Local\LinkerEnhancedModeTest-%d-%d`, os.Getpid(), time.Now().UnixNano())
}

// TestHelperProcessHoldsMark is not a test: run by the tests below, it
// holds the mark named by LINKER_TUNMARK_NAME until stdin closes.
func TestHelperProcessHoldsMark(t *testing.T) {
	name := os.Getenv("LINKER_TUNMARK_NAME")
	if name == "" {
		t.Skip("helper process only")
	}
	release, err := hold(name)
	if err != nil {
		fmt.Println("error:", err)
		os.Exit(2)
	}
	fmt.Println("held")
	_, _ = io.Copy(io.Discard, os.Stdin)
	release()
	os.Exit(0)
}

// otherProcess holds name in another process until the returned stop.
func otherProcess(t *testing.T, name string) (stop func()) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcessHoldsMark$")
	cmd.Env = append(os.Environ(), "LINKER_TUNMARK_NAME="+name)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(out, buf); err != nil || string(buf) != "held\n" {
		cmd.Process.Kill()
		t.Fatalf("other process: %q %v", buf, err)
	}
	return func() {
		in.Close()
		cmd.Wait()
	}
}

// TestHoldRefusedWhileAnotherProcessHolds: another process's mark refuses
// this one, and is gone once that process ends, even when it is killed.
func TestHoldRefusedWhileAnotherProcessHolds(t *testing.T) {
	name := testName(t)
	stop := otherProcess(t, name)
	if !inUse(name) {
		t.Error("inUse: the other process's mark is not seen")
	}
	if _, err := hold(name); !errors.Is(err, core.ErrTUNOtherAccount) {
		stop()
		t.Fatalf("hold while another process holds it: %v", err)
	}
	stop()
	release, err := hold(name)
	if err != nil {
		t.Fatalf("hold after the other process ended: %v", err)
	}
	release()

	// Killed rather than ended: Windows drops its handle all the same.
	name = testName(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcessHoldsMark$")
	cmd.Env = append(os.Environ(), "LINKER_TUNMARK_NAME="+name)
	cmd.StdinPipe() // kept open: the process holds until killed
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(out, buf); err != nil {
		t.Fatal(err)
	}
	cmd.Process.Kill()
	cmd.Wait()
	release, err = hold(name)
	if err != nil {
		t.Fatalf("hold after the holder was killed: %v", err)
	}
	release()
}

// TestHoldRefusedWithoutAccess: a mark this process may not open counts as
// another account's.
func TestHoldRefusedWithoutAccess(t *testing.T) {
	name := testName(t)
	sd, err := windows.SecurityDescriptorFromString("D:P") // no one has access
	if err != nil {
		t.Fatal(err)
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	p, _ := windows.UTF16PtrFromString(name)
	h, err := windows.CreateMutex(sa, false, p)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if _, err := hold(name); !errors.Is(err, core.ErrTUNOtherAccount) {
		t.Fatalf("hold of a mark without access: %v", err)
	}
	if !inUse(name) {
		t.Error("inUse: a mark without access is not seen")
	}
}

// TestHoldAcrossReload: this process's own cores share one mark, as when a
// reload starts the new box before the old one stops; it goes with the
// last.
func TestHoldAcrossReload(t *testing.T) {
	name := testName(t)
	first, err := hold(name)
	if err != nil {
		t.Fatal(err)
	}
	second, err := hold(name) // the reloaded core, before the old one stops
	if err != nil {
		t.Fatalf("a reload refused itself: %v", err)
	}
	first()
	first() // releasing twice changes nothing
	if !inUse(name) {
		t.Fatal("the mark went while a core still runs")
	}
	second()
	if inUse(name) {
		t.Error("the mark stayed after the last core stopped")
	}
	release, err := hold(name)
	if err != nil {
		t.Fatalf("hold again: %v", err)
	}
	release()
}

// TestMarkPermissions: the real mark gives only SYSTEM and Administrators
// access.
func TestMarkPermissions(t *testing.T) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		t.Fatalf("DACL: %v", err)
	}
	if got := sd.String(); got != "D:P(A;;GA;;;SY)(A;;GA;;;BA)" {
		t.Errorf("descriptor %s", got)
	}
}
