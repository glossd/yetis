package client

import (
	"fmt"
	"github.com/glossd/yetis/common"
	"os"
	"os/exec"
	"strings"
)

const (
	systemdServiceName = "yetis"
	systemdUnitPath    = "/etc/systemd/system/" + systemdServiceName + ".service"
)

func startInBackgroundWithSystemD(conf common.YetisConfig, pathToConfig string) error {
	if isSystemdAvailable() {
		return fmt.Errorf("systemd is not available")
	}
	if os.Geteuid() != 0 {
		return fmt.Errorf("must be root to add yetis to systemd")
	}
	err := installService(pathToConfig, conf.LogFilePath())
	if err != nil {
		return fmt.Errorf("could not install yetis as systemd service: %v", err)
	}

	if err := exec.Command("systemctl", "start", systemdServiceName).Run(); err != nil {
		return err
	}
	return nil
}

// https://superuser.com/a/1183819
func isSystemdAvailable() bool {
	res, err := common.Command("ps --no-headers -o comm 1").Output()
	if err != nil {
		fmt.Println("Warning: systemd is not running:", err)
		return false
	}

	return strings.TrimSpace(string(res)) == "systemd"
}

// installService writes the unit file and enables+starts the service.
func installService(pathToConfig string, logFilePath string) error {
	content := fmt.Sprintf(`[Unit]
Description=Yetis service
After=network.target

[Service]
Type=simple
ExecStart=yetis run -f %s
StandardOutput=append:%s
StandardError=inherit
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target`, pathToConfig, logFilePath)
	if err := os.WriteFile(systemdUnitPath, []byte(content), 0644); err != nil {
		return err
	}

	if err := common.Command("systemctl daemon-reload").Run(); err != nil {
		return err
	}
	if err := common.Command("systemctl enable --now " + systemdServiceName).Run(); err != nil {
		return err
	}
	return nil
}

func shutdownSystemdService() error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("shutdown must run as root")
	}
	_ = exec.Command("systemctl", "disable", "--now", systemdServiceName).Run()
	if err := os.Remove(systemdUnitPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := exec.Command("systemctl", "daemon-reload").Run(); err != nil {
		return err
	}
	fmt.Printf("%s removed from systemd\n", systemdServiceName)
	return nil
}

// systemdServiceExists reports whether systemd already knows a unit with this name,
// either as a file on disk or as a loaded unit from any unit directory.
func systemdServiceExists() bool {
	if _, err := os.Stat(systemdServiceName); err == nil {
		return true
	}
	// `systemctl cat` exits 0 only if the unit is found.
	cmd := exec.Command("systemctl", "cat", systemdServiceName+".service")
	return cmd.Run() == nil
}
