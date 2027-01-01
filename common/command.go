package common

import (
	"os/exec"
	"strings"
)

func Command(cmd string) *exec.Cmd {
	split := strings.Fields(cmd)
	if len(split) > 1 {
		return exec.Command(split[0], split[1:]...)
	} else {
		return exec.Command(split[0])
	}
}
