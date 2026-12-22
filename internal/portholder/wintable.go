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

// tablePID returns the pid of the first row of a Windows listener table whose local port is the port. The port is
// stored in network byte order in the low 16 bits of its 32-bit field.
func tablePID(table []byte, port, rowSize, portAt, pidAt int) (int, bool) {
	if len(table) < tableHeader {
		return 0, false
	}
	n := int(binary.LittleEndian.Uint32(table))
	for i := 0; i < n; i++ {
		row := tableHeader + i*rowSize
		if row+rowSize > len(table) {
			return 0, false
		}
		raw := binary.LittleEndian.Uint32(table[row+portAt:])
		got := int(raw&0xff)<<networkShift | int(raw>>networkShift&0xff)
		if got == port {
			return int(binary.LittleEndian.Uint32(table[row+pidAt:])), true
		}
	}
	return 0, false
}

// pid4 and pid6 read the two tables.
func pid4(table []byte, port int) (int, bool) {
	return tablePID(table, port, row4Size, row4PortAt, row4PIDAt)
}

func pid6(table []byte, port int) (int, bool) {
	return tablePID(table, port, row6Size, row6PortAt, row6PIDAt)
}
