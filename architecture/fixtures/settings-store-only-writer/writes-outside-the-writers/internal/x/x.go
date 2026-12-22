package x

import "os"

func w() {
	os.WriteFile("a", nil, 0)
}
