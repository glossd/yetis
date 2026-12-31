package itests

import (
	"bytes"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/client"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/server"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRoot_RunDeploymentFromYetisConfig(t *testing.T) {
	skipIfNotRoot(t)

	configPath := pwd(t) + "/cfg/yetis-deployment-username.yaml"
	go server.Run(configPath)
	t.Cleanup(server.Stop)
	waitForServerToStart(t)

	errs := client.Apply(pwd(t) + "/specs/nc.yaml")
	if len(errs) != 0 {
		t.Fatalf("apply errors: %v", errs)
	}
	checkDeploymentRunning(t, "hello")

	ncPid, err := common.GetPidByPort(27000)
	if err != nil {
		t.Fatalf("could not get pid of member 27000: %v", err)
	}

	owner, err := getUnixProcessOwner(ncPid)
	if err != nil {
		t.Fatalf("could not get owner of server: %v", err)
	}
	if owner == "root" {
		t.Errorf("owner of nc process is root")
	}
	config, err := common.ReadServerConfig(configPath)
	assert(t, err, nil)
	expectedUsername := config.Deployment.Username
	if owner != expectedUsername {
		t.Errorf("owner of nc process is the username from deployment, got=%s, want=%s", owner, expectedUsername)
	}
}

func getUnixProcessOwner(pid int) (string, error) {
	cmd := exec.Command("ps", "-o", "user=", "-p", strconv.Itoa(pid))

	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}

	return strings.TrimSpace(out.String()), nil
}

func TestRoot_Upgrade(t *testing.T) {
	skipIfNotRoot(t)

	t.Run("should not upgrade to lesser or equal version", func(t *testing.T) {
		startServerAndWait(t, "")

		err := client.Upgrade("v0.4.3")
		if err == nil {
			t.Fatalf("upgrade should have failed")
		}
		if !strings.HasPrefix(err.Error(), "the target version") &&
			!strings.HasPrefix(err.Error(), "Yetis server is already at latest version") {
			t.Errorf("upgrade failed differently: %v", err)
		}
	})

	t.Run("should upgrade to test version", func(t *testing.T) {
		cmd := exec.Command("go", "build", `-ldflags=-X github.com/glossd/yetis/client.TestType=upgrade`, "-o", "upgrade-yetis", "main.go")
		cmd.Dir = ".."
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal("could not build main.go", err, string(out))
		}

		yetisPath := "/usr/local/bin/yetis"
		if err := moveFileAcrossFS(filepath.Join(pwd(t), "..", "upgrade-yetis"), yetisPath); err != nil {
			t.Fatal("could not move to yetis to default path", err)
		}
		t.Cleanup(func() {
			err := os.Remove(yetisPath)
			if err != nil {
				log.Println("could not remove update-yetis", err)
			}
		})

		out, err = exec.Command("yetis", "start", "-y").CombinedOutput()
		if err != nil {
			t.Fatal("could not run yetis for the upgrade", err, string(out))
		}
		waitForServerToStart(t)
		// Cleanup is LIFO
		t.Cleanup(func() {
			out, err := exec.Command("yetis", "shutdown").CombinedOutput()
			if err != nil {
				log.Println("could not shutdown yetis", err, out)
			}
		})

		get, err := fetch.Get[server.InfoResponse]("/info")
		if err != nil {
			t.Fatal("Server hasn't responded", err)
		}

		if get.Version != common.YetisVersion {
			t.Fatal("version mismatch")
		}

		out, err = exec.Command("yetis", "upgrade").CombinedOutput()
		if err != nil {
			t.Fatal("could not upgrade yetis", err, string(out))
		}
		waitForServerToStart(t)

		get, err = fetch.Get[server.InfoResponse]("/info")
		if err != nil {
			t.Fatal("Server hasn't responded", err)
		}

		if get.Version == common.YetisVersion {
			t.Fatal("expected updated version of yetis, got=", get.Version)
		}
	})
}

func moveFileAcrossFS(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}

	// Same directory as dst, so the final rename stays on one filesystem.
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()

	if _, err = io.Copy(tmp, in); err != nil {
		return err
	}
	// CreateTemp uses 0600, so restore the executable bits.
	if err = tmp.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), dst); err != nil {
		return err
	}
	return os.Remove(src)
}

func TestRoot_Secrets(t *testing.T) {
	skipIfNotRoot(t)
	startServerAndWait(t, "./cfg/yetis-dbdir-in-memory.yaml")

	errs := client.Apply(pwd(t) + "/specs/secret-port-creds.yaml")
	if len(errs) != 0 {
		t.Fatalf("apply errors: %v", errs)
	}

	errs = client.Apply(pwd(t) + "/specs/secret-deployment.yaml")
	if len(errs) != 0 {
		t.Fatalf("apply errors: %v", errs)
	}

	checkDeploymentRunning(t, "secret-deployment")

	if !common.IsPortOpenRetry(27003, 1*time.Millisecond, 50) {
		t.Fatal("secret deployment hasn't started")
	}
}

func startServerAndWait(t *testing.T, configPath string) {
	t.Helper()
	go func() {
		err := server.Run(configPath)
		if err != nil {
			panic("Failed to start the server: " + err.Error())
		}
	}()
	t.Cleanup(server.Stop)

	waitForServerToStart(t)
}

func skipIfNotRoot(t *testing.T) {
	if !common.IsRoot() {
		t.SkipNow()
	}
}
