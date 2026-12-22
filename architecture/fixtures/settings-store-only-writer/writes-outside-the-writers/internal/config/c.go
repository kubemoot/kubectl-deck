package config

import "os"

func w() {
	os.WriteFile("settings.json", nil, 0)
}
