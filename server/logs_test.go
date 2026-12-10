package server

import (
	"github.com/glossd/yetis/common"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetLogCounter(t *testing.T) {
	got := getLogCounter("hello-service", "./logcounter")
	if got != 3 {
		t.Errorf("wrong log counter, expected=%d, got=%d", 3, got)
	}

	got = getLogCounter("noexist", "./logcounter")
	if got != -1 {
		t.Errorf("wrong log counter, expected=%d, got=%d", -1, got)
	}
}

func TestLogRotation(t *testing.T) {
	rm := func() {
		out, err := exec.Command("rm", "-rf", "./logrotation").Output()
		if err != nil {
			t.Fatal("failed to clean dir", string(out), err)
		}
	}
	rm()
	t.Cleanup(rm)
	err := exec.Command("mkdir", "logrotation").Run()
	if err != nil {
		t.Fatal("failed to create dir", err)
	}
	config := common.DeploymentSpec{
		Name:          "hello",
		Cmd:           "echo 'Hello World!'",
		LivenessProbe: common.Probe{TcpSocket: common.TcpSocket{Port: 1234}},
		Logdir:        "./logrotation",
	}
	_, _, err = launchProcess(config, true)
	assert(t, err, nil)
	counter := getLogCounter("hello", "./logrotation")
	assert(t, counter, 0)

	_, ok := PreviousLogPath("./logrotation/hello.log", false)
	assert(t, ok, false)

	_, _, err = launchProcess(config, true)
	assert(t, err, nil)
	counter = getLogCounter("hello", "./logrotation")
	assert(t, counter, 1)
	_, _, err = launchProcess(config, true)
	assert(t, err, nil)
	counter = getLogCounter("hello", "./logrotation")
	assert(t, counter, 2)
	file, err := os.ReadFile("./logrotation/hello-0.log")
	assert(t, err, nil)
	assert(t, strings.TrimSpace(string(file)), "Hello World!")

	path, ok := PreviousLogPath("./logrotation/hello-3.log", false)
	assert(t, ok, true)
	assert(t, path, "logrotation/hello-2.log")
}

// todo remove after https://github.com/glossd/yetis/issues/63
func TestPreviousLogPath(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		name    string
		in      string
		want    string
		ok      bool
		rolling bool
	}{
		{"non-rolling first log", "hello-0.log", "", false, false},
		{"non-rolling", "hello-1.log", "hello-0.log", true, false},
		{"rolling first generation", "deployment-0.log", "", false, true},
		{"rolling gen1 first log", "deployment-1-0.log", "deployment-0.log", true, true},
		{"rolling gen2 first log", "deployment-2-0.log", "deployment-1-0.log", true, true},
		{"rolling gen12 first log", "deployment-12-0.log", "deployment-11-0.log", true, true},
		{"rolling same generation", "deployment-2-3.log", "deployment-2-2.log", true, true},
		{"rolling name with dashes", "hello-1-sec-1-0.log", "hello-1-sec-0.log", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := PreviousLogPath(filepath.Join(dir, c.in), c.rolling)
			assert(t, ok, c.ok)
			if c.ok {
				assert(t, got, filepath.Join(dir, c.want))
			}
		})
	}
}

func TestPreviousLogPathRollingExistingLogs(t *testing.T) {
	dir := t.TempDir()
	// Generation 0 ("deployment") was restarted twice by liveness, generation 1 once.
	for _, name := range []string{
		"deployment-0.log", "deployment-1.log", "deployment-2.log",
		"deployment-1-0.log", "deployment-1-1.log",
		"deployment-2-0.log",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, ok := PreviousLogPath(filepath.Join(dir, "deployment-2-0.log"), true)
	assert(t, ok, true)
	assert(t, got, filepath.Join(dir, "deployment-1-1.log"))

	got, ok = PreviousLogPath(filepath.Join(dir, "deployment-1-0.log"), true)
	assert(t, ok, true)
	assert(t, got, filepath.Join(dir, "deployment-2.log"))
}
