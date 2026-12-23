package portholder

import "encoding/binary"

// The layouts of the Windows listener tables (MIB_TCPTABLE_OWNER_PID and MIB_TCP6TABLE_OWNER_PID): a count, then rows.
// A row of the IPv4 table is six 32-bit values: state, local address, local port, remote address, remote port, pid. A
// row of the IPv6 table is local address (16 bytes), scope, port, remote address (16), scope, remote port, state, pid.
const (
	tableHeader  = 4
	row4Size     = 24
	row4PortAt   = 8
	row4PIDAt    = 20
	row6Size     = 56
	row6PortAt   = 20
	row6PIDAt    = 52
	networkShift = 8
)

// tableRows calls visit with the pid of each row of a Windows listener table whose local port is the port, until visit
// says to stop. The port is stored in network byte order in the low 16 bits of its 32-bit field.
func tableRows(table []byte, port, rowSize, portAt, pidAt int, visit func(pid int) (stop bool)) {
	if len(table) < tableHeader {
		return
	}
	n := int(binary.LittleEndian.Uint32(table))
	for i := 0; i < n; i++ {
		row := tableHeader + i*rowSize
		if row+rowSize > len(table) {
			return
		}
		raw := binary.LittleEndian.Uint32(table[row+portAt:])
		got := int(raw&0xff)<<networkShift | int(raw>>networkShift&0xff)
		if got == port && visit(int(binary.LittleEndian.Uint32(table[row+pidAt:]))) {
			return
		}
	}
}

// tablePID returns the pid of the first row of the table that listens on the port.
func tablePID(table []byte, port, rowSize, portAt, pidAt int) (pid int, found bool) {
	tableRows(table, port, rowSize, portAt, pidAt, func(p int) bool {
		pid, found = p, true
		return true
	})
	return pid, found
}

// listens says whether a row of either table has the pid and the port. A port can have a row for each address, so every
// row is read.
func listens(v4, v6 []byte, pid, port int) bool {
	found := false
	see := func(p int) bool {
		found = found || p == pid
		return found
	}
	tableRows(v4, port, row4Size, row4PortAt, row4PIDAt, see)
	tableRows(v6, port, row6Size, row6PortAt, row6PIDAt, see)
	return found
}

// pid4 and pid6 read the two tables.
func pid4(table []byte, port int) (int, bool) {
	return tablePID(table, port, row4Size, row4PortAt, row4PIDAt)
}

func pid6(table []byte, port int) (int, bool) {
	return tablePID(table, port, row6Size, row6PortAt, row6PIDAt)
}
