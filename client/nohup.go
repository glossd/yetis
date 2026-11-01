package client

import (
	"fmt"
	"github.com/glossd/yetis/common"
	"os"
	"os/exec"
)

func startInBackgroundWithNohup(conf common.YetisConfig) error {
	file, err := os.OpenFile(conf.LogFilePath(), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0750)
	if err != nil {
		return fmt.Errorf("failed to open log file at %s: %v", conf.LogFilePath(), err)
	}
	cmd := exec.Command("nohup", "yetis", "run", "-f", conf.PathToConfig())
	cmd.Stdout = file
	cmd.Stderr = file
	return cmd.Start()
}
