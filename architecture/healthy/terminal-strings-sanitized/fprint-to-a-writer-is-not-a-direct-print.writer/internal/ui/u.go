package ui

import (
	"fmt"
	"io"
)

func p(w io.Writer) {
	fmt.Fprintf(w, "x")
}
