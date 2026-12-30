package entry

// The values of an entry's Start.
const (
	// StartNow starts the port-forward at once.
	StartNow = "now"
	// StartOnFirstUse binds the local port at once and starts the forward on the first connection to it.
	StartOnFirstUse = "on-first-use"
)

// Starts are the choices the settings page offers for Start: empty is now.
var Starts = []string{"", StartNow, StartOnFirstUse}
