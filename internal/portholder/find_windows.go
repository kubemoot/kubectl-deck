//go:build windows

package portholder

import (
	"context"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

const (
	afInet6                = 23
	tcpTableOwnerPIDListen = 3
	maxTableTries          = 4
)

var getExtendedTCPTable = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")

// OS looks the port up with GetExtendedTcpTable, which any user may call. The table names the owning process for every
// listener; the program's name is read only when this user may open the process, so a process that cannot be opened
// is named only as another user's process, with its pid.
func OS(_ execx.Runner) Finder { return FinderFunc(findWindows) }

func findWindows(_ context.Context, port int) (Process, bool) {
	for _, t := range []struct {
		family uint32
		pick   func([]byte, int) (int, bool)
	}{{windows.AF_INET, pid4}, {afInet6, pid6}} {
		table := listenerTable(t.family)
		if pid, ok := t.pick(table, port); ok {
			name, opened := imageName(uint32(pid))
			return Process{PID: pid, Name: name, Foreign: !opened}, true
		}
	}
	return Process{}, false
}

// listenerTable reads the table of listening sockets of an address family, growing the buffer to the size the call asks for.
func listenerTable(family uint32) []byte {
	size := uint32(0)
	for range maxTableTries {
		var p *byte
		if size > 0 {
			buf := make([]byte, size)
			p = &buf[0]
			r, _, _ := getExtendedTCPTable.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&size)), 0, uintptr(family), tcpTableOwnerPIDListen, 0)
			if r == 0 {
				return buf[:size]
			}
			continue
		}
		_, _, _ = getExtendedTCPTable.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(family), tcpTableOwnerPIDListen, 0)
		if size == 0 {
			return nil
		}
	}
	return nil
}

// imageName is the program file of a process this user may open. opened is false when the process cannot be opened, which
// is what makes it another user's.
func imageName(pid uint32) (name string, opened bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	buf := make([]uint16, windows.MAX_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return "", true
	}
	full := windows.UTF16ToString(buf[:n])
	for i := len(full) - 1; i >= 0; i-- {
		if full[i] == '\\' {
			return full[i+1:], true
		}
	}
	return full, true
}
