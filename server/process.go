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

func launchProcess(c common.DeploymentSpec, wait bool, allSecretEnvs []byte) (pid int, logPath string, err error) {
	if c.Logdir == "stdout" {
		pid, err = launchProcessWithOut(c, os.Stdout, wait, allSecretEnvs)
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

		pid, err = launchProcessWithOut(c, file, wait, allSecretEnvs)
		mapOfLogFiles.Store(pid, file)
		return pid, fullPath, err
	}
}

func launchProcessWithOut(c common.DeploymentSpec, w io.Writer, wait bool, allSecretEnvs []byte) (int, error) {
	if c.PreCmd != "" {
		sysCreds, err := getSysCreds()
		if err != nil {
			return 0, fmt.Errorf("failed to run preCmd command: %s", err)
		}
		cmd := exec.Command("sh", "-c", c.PreCmd)
		if w != nil {
			cmd.Stdout = w
			cmd.Stderr = w
		}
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

	err = checkExecutable(c)
	if err != nil {
		return 0, err
	}
	shCmd := splitArgs(c.Cmd)
	cmd := exec.Command(shCmd[0], shCmd[1:]...)
	if w != nil {
		cmd.Stdout = w
		cmd.Stderr = w
	}
	cmd.Env = os.Environ()
	for _, envVar := range c.Env {
		val := envVar.Value
		if val == "$"+yetisPortEnv {
			val = strconv.Itoa(c.YetisPort())
		}
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", envVar.Name, val))
	}

	// safely pass secrets to the file descriptor
	pr, pw, err := os.Pipe()
	if err != nil {
		return 0, fmt.Errorf("failed to create pipe for fd3: %s", err)
	}
	defer pr.Close()
	// limit 64KB,
	// todo consider starting the child before streaming the payload and provide cancellation and cleanup for a child that does not read.
	_, err = pw.Write(allSecretEnvs)
	if err != nil {
		return 0, fmt.Errorf("failed to write to the pipe fd3: %s", err)
	}
	pw.Close()
	cmd.ExtraFiles = []*os.File{pr}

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

// AI
func splitArgs(cmd string) []string {
	var args []string
	var current strings.Builder
	var quote rune

	for _, r := range cmd {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ' ' || r == '\t':
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}
