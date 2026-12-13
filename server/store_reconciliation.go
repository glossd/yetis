package server

import (
	"fmt"
	"github.com/glossd/yetis/common/unix"
	"log"
	"os"
	"strings"
	"syscall"
)

func reconcileDB(oldVersion string) error {
	if db == nil {
		return fmt.Errorf("buntDB is not initialized")
	}
	deployments, err := getAllDeployments()
	if err != nil {
		return fmt.Errorf("get deployments failed: %v", err)
	}
	var left []deployment
	for _, d := range deployments {
		err := verifyProcessIsRunning(d.Pid)
		if err != nil {
			deleteErr := deleteDeployment(d.key())
			if deleteErr != nil {
				return fmt.Errorf("failed to reconcile, delete deployment %s failed: %v\n", d.Spec.Name, deleteErr)
			} else {
				log.Printf("DB reconciliation: deployment %s is not running (deleted from internal db): %s\n", d.Spec.Name, err)
				continue
			}
		}

		err = verifyProcessHasTheSameCommand(d)
		if err != nil {
			deleteErr := deleteDeployment(d.key())
			if deleteErr != nil {
				return fmt.Errorf("failed to reconcile, delete deployment %s failed: %v\n", d.Spec.Name, deleteErr)
			} else {
				log.Printf("DB reconciliation: deployment %s has a different command (deleted from internal db): %s\n", d.Spec.Name, err)
			}
		}
		left = append(left, d)
		// todo pid could be reused, and the new process could contain the same command, add e.g. linux's starttime
	}

	for _, d := range left {
		addKeyToNameIndex(d.key())
	}

	err = runMigrations(oldVersion)
	if err != nil {
		return fmt.Errorf("DB migration failed, : %v\n", err)
	}

	return nil
}

func verifyProcessHasTheSameCommand(d deployment) error {
	cmdLine, err := unix.GetProcessCommand(d.Pid)
	if err != nil {
		log.Printf("Failed to get process command line for deployment %s: %v\n", d.Spec.Name, err)
		return nil
	}
	// some os adds prefix e.g. /run/rosetta/rosetta
	// some could trim or remove a space
	normalize := func(s string) string {
		return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	}
	if !strings.Contains(normalize(cmdLine), normalize(d.Spec.Cmd)) {
		return fmt.Errorf("deployment %s command %s does not contain the one of the pid %d with command %s", d.Spec.Name, d.Spec.Cmd, d.Pid, cmdLine)
	}
	return nil
}

func verifyProcessIsRunning(pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("process %d not found: %v\n", pid, err)
	}

	err = process.Signal(syscall.Signal(0))
	if err != nil {
		return fmt.Errorf("process %d is not running: %v\n", pid, err)
	}
	return nil
}
