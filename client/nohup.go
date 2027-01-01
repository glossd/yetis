package client

import (
	"fmt"
	"github.com/glossd/yetis/common"
	"os"
	"os/exec"
)

type Daemon interface {
	Start(pathToConfig, oldVersion string) error
	CleanUp() error
}

func getDaemonEngine(c common.YetisConfig) Daemon {
	switch c.Daemon {
	case common.Nohup:
		return &NohupDaemon{}
	case common.Systemd:
		return &SystemdDaemon{}
	default:
		err := isSystemdAvailable()
		if err == nil {
			return &SystemdDaemon{}
		} else {
			fmt.Println("Systemd is not installed, yetis will not restart on reboot: ", err)
			return &NohupDaemon{}
		}
	}
}

type NohupDaemon struct {
	conf common.YetisConfig
}

func (d *NohupDaemon) Start(pathToConfig, oldVersion string) error {
	file, err := os.OpenFile(d.conf.LogFilePath(), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0750)
	if err != nil {
		fmt.Println("Failed to open log file at", d.conf.LogFilePath(), err)
	}
	command := []string{"yetis", "run", "-f", pathToConfig, "-o", oldVersion}
	cmd := exec.Command("nohup", command...)
	cmd.Stdout = file
	cmd.Stderr = file
	return cmd.Start()
}

func (d *NohupDaemon) CleanUp() error {
	return nil
}
