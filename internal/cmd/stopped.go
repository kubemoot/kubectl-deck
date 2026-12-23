package cmd

import (
	"fmt"
	"io"
)

// stoppedMessage is what a deck that held forwards says when a termination signal ended it, which is what kubectl deck
// stop sends from another terminal.
const stoppedMessage = "kubectl deck was told to terminate, as kubectl deck stop or the forwards panel in another terminal does; its forwards are stopped"

// sayTerminated says so in the terminal of a deck that was told to end.
func (a *app) sayTerminated(w io.Writer) {
	if a.terminated != nil && a.terminated() {
		_, _ = fmt.Fprintln(w, stoppedMessage)
	}
}
