package portholder

import (
	"encoding/binary"
	"testing"
)

// networkPort is a port as the Windows tables store it: network byte order in the low 16 bits.
func networkPort(port int) uint32 { return uint32(port&0xff)<<8 | uint32(port>>8&0xff) }

func table4(rows ...[2]int) []byte {
	b := make([]byte, tableHeader+len(rows)*row4Size)
	binary.LittleEndian.PutUint32(b, uint32(len(rows)))
	for i, r := range rows {
		at := tableHeader + i*row4Size
		binary.LittleEndian.PutUint32(b[at+row4PortAt:], networkPort(r[0]))
		binary.LittleEndian.PutUint32(b[at+row4PIDAt:], uint32(r[1]))
	}
	return b
}

func table6(rows ...[2]int) []byte {
	b := make([]byte, tableHeader+len(rows)*row6Size)
	binary.LittleEndian.PutUint32(b, uint32(len(rows)))
	for i, r := range rows {
		at := tableHeader + i*row6Size
		binary.LittleEndian.PutUint32(b[at+row6PortAt:], networkPort(r[0]))
		binary.LittleEndian.PutUint32(b[at+row6PIDAt:], uint32(r[1]))
	}
	return b
}

func TestWindowsTablesGiveTheOwningPID(t *testing.T) {
	if pid, ok := pid4(table4([2]int{80, 4}, [2]int{24001, 7788}), 24001); !ok || pid != 7788 {
		t.Errorf("IPv4: %d, %v", pid, ok)
	}
	if pid, ok := pid6(table6([2]int{24004, 99}), 24004); !ok || pid != 99 {
		t.Errorf("IPv6: %d, %v", pid, ok)
	}
	if _, ok := pid4(table4([2]int{80, 4}), 8080); ok {
		t.Error("a port that is not in the table has no owner")
	}
}

func TestWindowsTableRefusesATruncatedOrEmptyBuffer(t *testing.T) {
	whole := table4([2]int{24001, 5})
	if _, ok := pid4(whole[:len(whole)-3], 24001); ok {
		t.Error("a truncated row must not be read")
	}
	if _, ok := pid4(nil, 24001); ok {
		t.Error("an empty buffer has no owner")
	}
	if _, ok := pid4(table4(), 24001); ok {
		t.Error("a table of no rows has no owner")
	}
}

func TestWindowsTablesAreReadForEveryRowOfAPort(t *testing.T) {
	v4 := table4([2]int{24001, 5}, [2]int{24001, 6})
	v6 := table6([2]int{24001, 7})
	for _, pid := range []int{5, 6, 7} {
		if !listens(v4, v6, pid, 24001) {
			t.Errorf("pid %d listens", pid)
		}
	}
	if listens(v4, v6, 8, 24001) || listens(v4, v6, 5, 24002) || listens(nil, nil, 5, 24001) {
		t.Error("another pid or port does not match")
	}
}
