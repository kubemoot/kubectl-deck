//go:build windows

package clipboard

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Windows clipboard through user32 and kernel32, with no cgo. A copy is also marked with the
// formats that keep it out of clipboard history, cloud sync and clipboard monitors.
const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
	openAttempts  = 20
	openPause     = 10 * time.Millisecond
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalAlloc   = kernel32.NewProc("GlobalAlloc")
	procGlobalLock    = kernel32.NewProc("GlobalLock")
	procGlobalUnlock  = kernel32.NewProc("GlobalUnlock")
	procGlobalFree    = kernel32.NewProc("GlobalFree")
	procOpen          = user32.NewProc("OpenClipboard")
	procClose         = user32.NewProc("CloseClipboard")
	procEmpty         = user32.NewProc("EmptyClipboard")
	procSetData       = user32.NewProc("SetClipboardData")
	procGetData       = user32.NewProc("GetClipboardData")
	procRegisterFmt   = user32.NewProc("RegisterClipboardFormatW")
	concealedFormats  = []string{"ExcludeClipboardContentFromMonitorProcessing", "CanIncludeInClipboardHistory", "CanUploadToCloudClipboard"}
	errClipboardBusy  = errors.New("the Windows clipboard is in use by another program")
	errNoClipboardMem = errors.New("could not allocate clipboard memory")
)

type winClipboard struct{}

func newWindows() Backend { return winClipboard{} }

func (winClipboard) Name() string    { return "the Windows clipboard" }
func (winClipboard) Concealed() bool { return true }

func openClipboard() error {
	for i := 0; i < openAttempts; i++ {
		if r, _, _ := procOpen.Call(0); r != 0 {
			return nil
		}
		time.Sleep(openPause) // another program holds the clipboard for an instant; pacing a retry, not flow control
	}
	return errClipboardBusy
}

func closeClipboard() { _, _, _ = procClose.Call() }

func (winClipboard) Copy(_ context.Context, text string) error {
	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()
	if r, _, err := procEmpty.Call(); r == 0 {
		return fmt.Errorf("emptying the clipboard: %w", err)
	}
	if err := setUTF16(cfUnicodeText, text); err != nil {
		return err
	}
	return markConcealed()
}

func setUTF16(format uintptr, text string) error {
	u, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	return setBytes(format, unsafe.Slice((*byte)(unsafe.Pointer(&u[0])), len(u)*2))
}

func setBytes(format uintptr, data []byte) error {
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return errNoClipboardMem
	}
	p := lock(h)
	if p == nil {
		_, _, _ = procGlobalFree.Call(h)
		return errNoClipboardMem
	}
	copy(unsafe.Slice((*byte)(p), len(data)), data)
	_, _, _ = procGlobalUnlock.Call(h)
	if r, _, err := procSetData.Call(format, h); r == 0 {
		_, _, _ = procGlobalFree.Call(h)
		return fmt.Errorf("setting clipboard data: %w", err)
	}
	return nil
}

// lock fixes a global memory handle and returns its address. The address comes from the system, not
// from Go memory, so the conversion from the integer is read through a pointer to avoid a vet complaint.
func lock(h uintptr) unsafe.Pointer {
	addr, _, _ := procGlobalLock.Call(h)
	return *(*unsafe.Pointer)(unsafe.Pointer(&addr))
}

// markConcealed adds the formats that ask clipboard history, cloud sync and monitors to skip the content.
func markConcealed() error {
	zero := make([]byte, 4)
	for _, name := range concealedFormats {
		n, err := windows.UTF16PtrFromString(name)
		if err != nil {
			return err
		}
		f, _, _ := procRegisterFmt.Call(uintptr(unsafe.Pointer(n)))
		if f == 0 {
			continue
		}
		if err := setBytes(f, zero); err != nil {
			return err
		}
	}
	return nil
}

func (winClipboard) Paste(_ context.Context) (string, error) {
	if err := openClipboard(); err != nil {
		return "", err
	}
	defer closeClipboard()
	h, _, _ := procGetData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil
	}
	p := lock(h)
	if p == nil {
		return "", errNoClipboardMem
	}
	defer func() { _, _, _ = procGlobalUnlock.Call(h) }()
	return windows.UTF16PtrToString((*uint16)(p)), nil
}

func (winClipboard) Clear(_ context.Context) error {
	if err := openClipboard(); err != nil {
		return err
	}
	defer closeClipboard()
	if r, _, err := procEmpty.Call(); r == 0 {
		return fmt.Errorf("emptying the clipboard: %w", err)
	}
	return nil
}
