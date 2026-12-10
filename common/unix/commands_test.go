package unix

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIsProcessAlive(t *testing.T) {
	cmd := exec.Command("sleep", "10")
	err := cmd.Start()
	if err != nil {
		t.Fatalf("error launching process: %s", err)
	}
	pid := cmd.Process.Pid
	if !IsProcessAlive(pid) {
		t.Errorf("process should exist")
	}
	if IsProcessAlive(32768) {
		t.Errorf("pid shouldn't exist") // probs:)
	}
	err = cmd.Process.Kill()
	if err != nil {
		t.Errorf("error killing process: %s", err)
	}
	time.Sleep(time.Millisecond)
	if IsProcessAlive(pid) {
		t.Fatal("sleep should have terminated")
	}
}

func TestTerminateProcess(t *testing.T) {
	cmd := exec.Command("sleep", "10")
	err := cmd.Start()
	if err != nil {
		t.Fatalf("error launching process: %s", err)
	}
	pid := cmd.Process.Pid

	ctx, _ := context.WithTimeout(context.Background(), 2*time.Second)
	err = TerminateProcess(ctx, cmd.Process.Pid)
	if err != nil {
		t.Fatalf("failed to terminated the process: %s", err)
	}

	if IsProcessAlive(pid) {
		t.Errorf("process is still alive")
	}
}

func TestKill(t *testing.T) {
	cmd := exec.Command("sleep", "10")
	err := cmd.Start()
	if err != nil {
		t.Fatalf("error launching process: %s", err)
	}

	pid := cmd.Process.Pid
	err = Kill(pid)
	if err != nil {
		t.Fatalf("failed to terminated the process: %s", err)
	}
	time.Sleep(time.Millisecond)
	if IsProcessAlive(pid) {
		t.Fatal("should've been killed")
	}
}

func TestCatStream(t *testing.T) {
	assert(t, os.Truncate("./cat.txt", 0), nil)
	buf := bytes.NewBuffer([]byte{})
	go func() {
		err := printFileTo("./cat.txt", buf, true)
		assert(t, err, nil)
	}()
	f, err := os.OpenFile("./cat.txt", os.O_WRONLY, os.ModeAppend)
	assert(t, err, nil)
	_, err = f.WriteString("Hello\n")
	assert(t, err, nil)
	time.Sleep(15 * time.Millisecond)
	assert(t, buf.String(), "Hello\n")
	_, err = f.WriteString("World\n")
	assert(t, err, nil)
	time.Sleep(15 * time.Millisecond)
	assert(t, buf.String(), "Hello\nWorld\n")
}

func assert[T comparable](t *testing.T, got, want T) {
	t.Helper()

	if got != want {
		t.Fatalf("got %v, wanted %v", got, want)
	}
}

func TestExecutableExists(t *testing.T) {
	assert(t, ExecutableExists("cat"), true)
	assert(t, ExecutableExists("dskdywkcnoiuiuhjvncueiho"), false)
}

func TestDirContainsFile(t *testing.T) {
	assert(t, DirContainsFile(".", "cat.txt"), true)
	assert(t, DirContainsFile(".", "noexist.bin"), false)
}

func TestIsExecutable(t *testing.T) {
	assert(t, IsExecutable("../../build/yetis"), true)
	assert(t, IsExecutable("./cat.txt"), false)
}

func TestGetProcessCommand(t *testing.T) {
	cmd := exec.Command("sleep", "1")
	err := cmd.Start()
	if err != nil {
		t.Fatalf("error launching process: %s", err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
	})

	command, err := GetProcessCommand(cmd.Process.Pid)
	if err != nil {
		t.Fatalf("error getting process command: %s", err)
	}

	if !strings.Contains(command, "sleep 1") {
		t.Fatalf("process command should contain sleep 1, got %s", command)
	}

}

func TestToAbsPath(t *testing.T) {
	absPath, err := ToAbsPath("./commands.go")
	assert(t, err, nil)
	if !strings.HasSuffix(absPath, "/common/unix/commands.go") {
		t.Errorf("absolute path should comtain suffix /common/unix/: %s", absPath)
	}

	fullPath := "/etc/hosts"
	absPath, err = ToAbsPath(fullPath)
	assert(t, err, nil)
	if fullPath != absPath {
		t.Errorf("absolute path should be %s, got %s", fullPath, absPath)
	}

	// AI-written test:
	// Isolated home directory (HOME on Unix, USERPROFILE on Windows).
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}

	// An absolute path that is valid on the current OS.
	absInput := filepath.Join(t.TempDir(), "file.txt")

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "empty", input: "", wantErr: true},
		{name: "relative file", input: "file.txt", want: filepath.Join(wd, "file.txt")},
		{name: "current dir", input: ".", want: wd},
		{name: "parent dir", input: "../data", want: filepath.Join(filepath.Dir(wd), "data")},
		{name: "unclean relative", input: "a/./b/../c", want: filepath.Join(wd, "a", "c")},
		{name: "absolute", input: absInput, want: absInput},
		{name: "home only", input: "~", want: home},
		{name: "home subpath", input: "~/docs", want: filepath.Join(home, "docs")},
		{name: "tilde user not expanded", input: "~bob", want: filepath.Join(wd, "~bob")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ToAbsPath(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ToAbsPath(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("ToAbsPath(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
