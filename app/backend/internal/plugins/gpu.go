package plugins

import (
	"os"
	"strings"
)

// envGPU turns graphics card access for plugins on. It is off unless whoever
// runs HolyArrs sets it: the access widens the sandbox.
const envGPU = "HOLYARRS_PLUGIN_GPU"

func gpuOn() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(envGPU))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
