package unix

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	xunix "golang.org/x/sys/unix"
	"io"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func TerminateProcessTimeout(pid int, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return TerminateProcess(ctx, pid)
}

func TerminateProcess(ctx context.Context, pid int) error {
	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("couldn't find process %d: %s", pid, err)
	}

	// todo delete all children processes created by the command.
	err = process.Signal(syscall.SIGTERM)
	if err != nil {
		return fmt.Errorf("failed to terminate %d process: %s", pid, err)
	}

	// Wait until the process terminates
	for {
		select {
		case <-ctx.Done():
			err = process.Signal(syscall.SIGKILL)
			if err != nil {
				log.Printf("context deadline exceeded but failed to kill %d process: %s\n", pid, err)
				return err
			}
			return context.DeadlineExceeded
		default:
			if !IsProcessAlive(process.Pid) {
				return nil
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// Blocking. Once context expires, it sends SIGKILL.
func TerminateSession(ctx context.Context, parentPid int) error {
	// syscall doesn't have Getsid for Linix, and it has been frozen.
	sid, err := xunix.Getsid(parentPid)
	if err != nil {
		return err
	}
	err = syscall.Kill(-sid, syscall.SIGTERM)
	if err != nil {
		return err
	}

	// Wait until the process terminates, but think of the children!
	for {
		select {
		case <-ctx.Done():
			err = syscall.Kill(-sid, syscall.SIGKILL)
			if err != nil {
				log.Printf("context deadline exceeded: failed to kill %d session: %s\n", sid, err)
				return err
			}
			return context.DeadlineExceeded
		default:
			if !IsProcessAlive(parentPid) {
				return nil
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func IsProcessAlive(pid int) bool {
	// 'ps -o pid= -p $PID' command works on MacOS and Linux
	res, err := exec.Command("ps", "-o", "pid=", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		if err.Error() != "exit status 1" {
			log.Printf("ps -o pid= -p failed: %s\n", err)
		}
		return false
	}
	if len(res) > 0 {
		if strings.HasSuffix(strings.TrimSpace(string(res)), "<defunct>") {
			return false
		}
		return true
	}
	return false
}

func GetPidByPort(port int) (int, error) {
	cmd := exec.Command("lsof", "-i", fmt.Sprintf(":%d", port), "-sTCP:LISTEN", "-t")
	output, err := cmd.Output()
	if err != nil {
		if err.Error() == "exit status 1" {
			return 0, fmt.Errorf("port %d is closed", port)
		}
		return 0, fmt.Errorf("searching for port %d: %s", port, err)
	}
	if len(output) == 0 {
		return 0, fmt.Errorf("port %d is closed", port)
	}

	pids := strings.Split(string(output), "\n")
	var filtered []string
	for _, p := range pids {
		if strings.TrimSpace(p) != "" {
			filtered = append(filtered, p)
		}
	}
	pids = filtered
	if len(pids) > 1 {
		fmt.Println("Warning: GetPidByPort has more than one pid, count=", len(pids))
	}
	pid, err := strconv.Atoi(pids[0])
	if err != nil {
		panic("failed to convert string pid to int, pid=" + pids[0] + "," + err.Error())
	}
	return pid, nil
}

func KillByPort(port int, wait bool) error {
	pid, err := GetPidByPort(port)
	if err != nil {
		return err
	}
	if !wait {
		return Kill(pid)
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	err = proc.Kill()
	if err != nil {
		return err
	}
	proc.Wait()

	return nil
}

func Kill(pid int) error {
	return exec.Command("kill", "-9", strconv.Itoa(pid)).Start()
}

func Cat(filePath string, stream bool) error {
	return printFileTo(filePath, os.Stdout, stream)
}
func printFileTo(filePath string, w io.Writer, stream bool) error {
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("open file: %s", err)
	}
	buf := make([]byte, 1024)
	for {
		n, err := f.Read(buf)
		if err != nil && err != io.EOF {
			return err
		}
		if n == 0 {
			if stream {
				time.Sleep(10 * time.Millisecond)
				continue
			} else {
				return nil
			}
		}
		_, err = w.Write(buf[:n])
		if err != nil {
			return err
		}
	}
}

func ExecutableExists(executable string) bool {
	_, err := exec.LookPath(executable)
	return err == nil
}

func DirContainsFile(dir, fileName string) bool {
	// Construct the full path to the file
	filePath := filepath.Join(dir, fileName)

	// Check if the file exists
	info, err := os.Stat(filePath)
	if os.IsNotExist(err) {
		return false
	}
	if err != nil {
		return false
	}

	return !info.IsDir()
}

func IsExecutable(filepath string) bool {
	info, err := os.Stat(filepath)
	if err != nil {
		return false
	}

	if info.IsDir() {
		return false
	}

	return info.Mode()&0111 != 0
}

func AskForConfirmation(prompt string) bool {
	input := ReadInput(prompt + " [y/n]")
	input = strings.TrimSpace(input)
	input = strings.ToLower(input)
	return input == "y" || input == "yes"
}

func ReadInput(prompt string) string {
	reader := bufio.NewReader(os.Stdin)

	for {
		fmt.Printf("%s: ", prompt)

		// Read user input until they hit Enter
		input, err := reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Println("\nReached EOF. Stopping input.")
				return input
			}
			fmt.Println("Error reading input. Please try again.")
			continue
		}
		return input
	}
}

func GetUserIdAndGroupId(username string) (uint64, uint64, error) {
	targetUser, err := user.Lookup(username)
	if err != nil {
		return 0, 0, fmt.Errorf("Error looking up user %s: %v\n", username, err)
	}

	uid, err := strconv.ParseUint(targetUser.Uid, 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("error converting user id to int: %v\n", err)
	}
	gid, err := strconv.ParseUint(targetUser.Gid, 10, 32)
	if err != nil {
		return 0, 0, fmt.Errorf("error converting group id to int: %v\n", err)
	}
	return uid, gid, nil
}

func MkDirIfNotExists(path string) error {
	info, err := os.Stat(path)
	if err == nil {
		if info.IsDir() {
			return nil
		} else {
			return fmt.Errorf("path %s exists but is not a directory", path)
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		err := os.MkdirAll(path, 0750)
		if err != nil {
			return fmt.Errorf("error creating directory %s: %v", path, err)
		}
		return nil
	}
	return err
}

func GetProcessCommand(pid int) (string, error) {
	// -ww unlimited width output
	cmd := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "args=")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("ps failed (process may not exist): %w", err)
	}

	return strings.TrimSpace(string(out)), nil
}

// linux only
//func GetProcessCommand(pid int) (string, error) {
//	path := fmt.Sprintf("/proc/%d/cmdline", pid)
//	data, err := os.ReadFile(path)
//	if err != nil {
//		return "", err
//	}
//
//	// Kernel processes or zombies often have an empty cmdline
//	if len(data) == 0 {
//		return "", nil
//	}
//
//	// Trim trailing null byte and split arguments by null byte
//	data = bytes.TrimRight(data, "\x00")
//	args := strings.Split(string(data), "\x00")
//	fullCmd := strings.Join(args, " ")
//
//	return fullCmd, nil
//}
