package server

import (
	"context"
	"fmt"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/common/unix"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

var mapOfLogFiles = common.Map[int, *os.File]{}

func launchProcess(c common.DeploymentSpec, wait bool) (pid int, logPath string, err error) {
	if c.Logdir == "stdout" {
		pid, err = launchProcessWithOut(c, nil, wait)
		return pid, "stdout", err
	} else {
		logName := c.Name + "-" + strconv.Itoa(getLogCounter(c.Name, c.Logdir)+1) + ".log"
		fullPath := filepath.Join(c.Logdir, logName)
		file, err := os.OpenFile(fullPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0750)
		if err != nil {
			return 0, "", fmt.Errorf("failed to create log file for '%s': %s", c.Name, err)
		}

		if serverConfig.Deployment.Username != "" {
			uid, gid, err := unix.GetUserIdAndGroupId(serverConfig.Deployment.Username)
			if err != nil {
				return 0, "", fmt.Errorf("failed to chown log file: couldn't get uid/gid of deployment user %s: %s", serverConfig.Deployment.Username, err)
			}
			if err := file.Chown(int(uid), int(gid)); err != nil {
				file.Close()
				return 0, "", fmt.Errorf("failed to chown log file: %w", err)
			}
		}

		pid, err = launchProcessWithOut(c, file, wait)
		mapOfLogFiles.Store(pid, file)
		return pid, fullPath, err
	}
}

func launchProcessWithOut(c common.DeploymentSpec, w io.Writer, wait bool) (int, error) {
	if c.PreCmd != "" {
		sysCreds, err := getSysCreds()
		if err != nil {
			return 0, fmt.Errorf("failed to run preCmd command: %s", err)
		}
		cmd := exec.Command("sh", "-c", c.PreCmd)
		cmd.Dir = c.Workdir
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: sysCreds}
		err = cmd.Run()
		if err != nil {
			exitErr, ok := err.(*exec.ExitError)
			exitCode := 0
			if ok {
				exitCode = exitErr.ExitCode()
			}
			return 0, fmt.Errorf("running precmd error: %s (command: %q, exit code: %d)", err, c.PreCmd, exitCode)
		}
	}
	sysCreds, err := getSysCreds()
	if err != nil {
		return 0, fmt.Errorf("failed to run cmd command: %s", err)
	}

	var ev strings.Builder
	for i, envVar := range c.Env {
		if i > 0 {
			ev.WriteString(" ")
		}
		val := envVar.Value
		if val == "$"+yetisPortEnv {
			val = strconv.Itoa(c.YetisPort())
		}
		if strings.Contains(envVar.Value, "'") {
			// escaping single quotes.
			val = strings.ReplaceAll(val, "'", `'\''`)
		}
		ev.WriteString(fmt.Sprintf("%s='%s'", envVar.Name, val))
	}
	err = checkExecutable(c)
	if err != nil {
		return 0, err
	}
	shCmd := append([]string{"sh", "-c", ev.String() + " " + c.Cmd})
	cmd := exec.Command(shCmd[0], shCmd[1:]...)
	if w != nil {
		cmd.Stdout = w
		cmd.Stderr = w
	}
	cmd.Dir = c.Workdir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Credential: sysCreds}
	if wait {
		err = cmd.Run()
	} else {
		err = cmd.Start()
	}
	if err != nil {
		err = fmt.Errorf("failed to start '%s' command: %s", c.Cmd, err)
		log.Println(err)
		return 0, err
	}
	pid := cmd.Process.Pid

	if isYetisPortUsed(c) {
		log.Printf("launched '%s' deployment with port=%d, pid=%d\n", c.Name, c.LivenessProbe.Port(), pid)
	} else {
		log.Printf("launched '%s' deployment, pid=%d\n", c.Name, pid)
	}
	if pid == 0 {
		log.Printf("pid of %s is zero value", c.Name)
		return 0, fmt.Errorf("pid is zero")
	}
	return pid, nil
}

func checkExecutable(c common.DeploymentSpec) error {
	firstExec := strings.Split(c.Cmd, " ")[0]
	if !unix.ExecutableExists(firstExec) {
		if unix.DirContainsFile(c.Workdir, firstExec) {
			if !unix.IsExecutable(filepath.Join(c.Workdir, firstExec)) {
				return fmt.Errorf("%s is not executable", firstExec)
			}
		} else {
			return fmt.Errorf("%s is not found in $PATH nor in workdir %s", firstExec, c.Workdir)
		}
	}
	return nil
}

func terminateProcess(ctx context.Context, pid int) error {
	if pid != 0 {
		err := unix.TerminateSession(ctx, pid)
		if err != nil && err != context.DeadlineExceeded {
			return err
		}
		logFile, ok := mapOfLogFiles.LoadAndDelete(pid)
		if ok {
			if logFile != nil {
				logFile.Close()
			} else {
				log.Printf("mapOfLogFiles: log file is nil for pid %d", pid)
			}
		} else {
			log.Printf("mapOfLogFiles: failed to find log file for pid %d", pid)
		}
	}
	return nil
}

func getSysCreds() (*syscall.Credential, error) {
	if serverConfig.Deployment.Username == "" {
		return nil, nil
	}
	uid, gid, err := unix.GetUserIdAndGroupId(serverConfig.Deployment.Username)
	if err != nil {
		return nil, fmt.Errorf("couldn't get uid/gid of deployment user %s: %s", serverConfig.Deployment.Username, err)
	}
	return &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}, nil
}
