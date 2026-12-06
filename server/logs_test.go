package server

import (
	"github.com/glossd/yetis/common"
	"os"
	"os/exec"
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

	_, ok := PreviousLogPath("./logrotation/hello.log")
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

	path, ok := PreviousLogPath("./logrotation/hello-3.log")
	assert(t, ok, true)
	assert(t, path, "logrotation/hello-2.log")

	// todo use deployment.username to save the log file.
}
