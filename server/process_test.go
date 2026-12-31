package server

import (
	"bytes"
	"github.com/glossd/yetis/common"
	"strings"
	"testing"
)

var sleepConfig = common.DeploymentSpec{
	Name:   "default",
	Cmd:    "sleep 0.01",
	Logdir: "stdout",
}

func TestLaunchProcess_PassEnvVar(t *testing.T) {
	cfg := common.DeploymentSpec{
		Name:   "default",
		Cmd:    "printenv YETIS_FOO",
		Logdir: "stdout",
		Env:    []common.EnvVar{{Name: "YETIS_FOO", Value: "foo"}},
	}
	var buf = &bytes.Buffer{}
	_, err := launchProcessWithOut(cfg, buf, true, nil)
	if err != nil {
		t.Error(err)
	}
	res := strings.TrimSpace(buf.String())
	if res != "foo" {
		t.Errorf("expected foo instead of %s", res)
	}
}

func TestLaunchProcess_PassJsonAsEnvVar(t *testing.T) {
	jsonVal := `{"key": "value"}`
	cfg := common.DeploymentSpec{
		Name:   "default",
		Cmd:    "printenv YETIS_FOO",
		Logdir: "stdout",
		Env:    []common.EnvVar{{Name: "YETIS_FOO", Value: jsonVal}},
	}
	var buf = &bytes.Buffer{}
	_, err := launchProcessWithOut(cfg, buf, true, nil)
	if err != nil {
		t.Error(err)
	}
	res := strings.TrimSpace(buf.String())
	if res != jsonVal {
		t.Errorf("expected foo instead of %s", res)
	}
}

func TestLaunchProcess_PassEnvVarWithSingleQuotes(t *testing.T) {
	envVal := `foo'bar`
	cfg := common.DeploymentSpec{
		Name:   "default",
		Cmd:    "printenv YETIS_FOO",
		Logdir: "stdout",
		Env:    []common.EnvVar{{Name: "YETIS_FOO", Value: envVal}},
	}
	var buf = &bytes.Buffer{}
	_, err := launchProcessWithOut(cfg, buf, true, nil)
	if err != nil {
		t.Error(err)
	}
	res := strings.TrimSpace(buf.String())
	if res != envVal {
		t.Errorf("expected foo instead of %s", res)
	}
}

func TestLaunchNonExistingExecutable(t *testing.T) {
	_, _, err := launchProcess(common.DeploymentSpec{Name: "hello", Cmd: "bogus 4000", Logdir: "stdout"}, false, nil)
	if err == nil {
		t.Fatalf("expected error")
	}
}

func assert[T comparable](t *testing.T, got, want T) {
	t.Helper()

	if got != want {
		t.Fatalf("got %v, wanted %v", got, want)
	}
}
