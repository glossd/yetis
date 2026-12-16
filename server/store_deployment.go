package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/glossd/yetis/common"
	"github.com/tidwall/buntdb"
	"log"
	"strings"
	"time"
)

var db *buntdb.DB

func initDB(dbFilePath string) func() error {
	var err error
	if dbFilePath == "" {
		log.Println("WARNING: No database path specified. Using in-memory setting.")
		db, err = buntdb.Open(":memory:")
	} else {
		// It will be created if it doesn't exist.
		db, err = buntdb.Open(dbFilePath)
	}
	if err != nil {
		log.Fatalf("Failed to initialize bunt database %s: %s\n", "at "+dbFilePath, err)
	}
	return db.Close
}

type deployment struct {
	Pid                   int                   `json:"pid"`
	LogPath               string                `json:"log_path"`
	Restarts              int                   `json:"restarts"`
	Status                ProcessStatus         `json:"status"`
	CreatedAt             time.Time             `json:"created_at"`
	Spec                  common.DeploymentSpec `json:"spec"`
	RollingUpdateRestarts int                   `json:"rolling_update_restarts"`
}

func (d deployment) getPid() int {
	return d.Pid
}

func (d deployment) getPort() int {
	return d.Spec.LivenessProbe.Port()
}

type deploymentKey struct {
	name                  string
	rollingUpdateRestarts int
}

func (key deploymentKey) String() string {
	if key.rollingUpdateRestarts > 0 {
		return fmt.Sprintf("%s-%d", key.name, key.rollingUpdateRestarts)
	}
	// number is completely omitted for Recreate strategy
	return key.name
}

func (key deploymentKey) TableString() string {
	return deploymentTable(key.String())
}

func (d deployment) key() deploymentKey {
	return deploymentKey{name: d.Spec.Name, rollingUpdateRestarts: d.RollingUpdateRestarts}
}

func (d deployment) json() string {
	res, err := json.Marshal(d)
	if err != nil {
		panic("failed to marshal deployment: " + err.Error())
	}
	return string(res)
}

func unmarshalDeployment(data string) (deployment, error) {
	var d deployment
	err := json.Unmarshal([]byte(data), &d)
	if err != nil {
		return deployment{}, err
	}
	return d, nil
}

type ProcessStatus int

const (
	Pending ProcessStatus = iota
	Running
	Failed
	Terminating
)

var processStatusMap = map[ProcessStatus]string{
	Pending:     "Pending",
	Running:     "Running",
	Failed:      "Failed",
	Terminating: "Terminating",
}

func (pc ProcessStatus) String() string {
	return processStatusMap[pc]
}

// Deprecated, use saveDeploymentRollingUpdate
func saveDeployment(s common.DeploymentSpec, upsert bool) bool {
	_, err := saveDeploymentRollingUpdate(s, 0, upsert)
	return err == nil
}

func saveDeploymentRollingUpdate(s common.DeploymentSpec, restarts int, upsert bool) (deployment, error) {
	dep := deployment{CreatedAt: time.Now(), Spec: s, RollingUpdateRestarts: restarts}

	err := db.Update(func(tx *buntdb.Tx) error {
		if !upsert {
			_, err := tx.Get(dep.key().TableString())
			if err == nil {
				return fmt.Errorf("strict insert failed: deployment '%s' already exists", dep.Spec.Name)
			} else if !errors.Is(err, buntdb.ErrNotFound) {
				return err
			}
		}
		_, _, err := tx.Set(dep.key().TableString(), dep.json(), nil)
		return err
	})

	if err != nil {
		if !strings.HasPrefix(err.Error(), "strict insert failed") {
			log.Println("saveDeployment failed with database error:", err)
		}
		return deployment{}, err
	}

	addKeyToNameIndex(dep.key())

	return dep, nil
}

func updateDeployment(key deploymentKey, s common.DeploymentSpec, pid int, logPath string, incRestarts bool) error {
	return setDeployment(key, func(d deployment) deployment {
		d.Pid = pid
		d.LogPath = logPath
		if incRestarts {
			d.Restarts++
		}
		d.Spec = s
		return d
	})
}

func updateDeploymentStatus(key deploymentKey, status ProcessStatus) {
	err := setDeployment(key, func(d deployment) deployment {
		d.Status = status
		return d
	})
	if err != nil {
		log.Printf("Failed to update deployment status '%s': %s\n", key.name, err)
	}
}

func setDeployment(key deploymentKey, apply func(d deployment) deployment) error {
	err := db.Update(func(tx *buntdb.Tx) error {
		data, err := tx.Get(key.TableString())
		if err != nil {
			return err
		}
		d, err := unmarshalDeployment(data)
		if err != nil {
			return fmt.Errorf("failed to unmarshal deployment from buntdb: %v", err)
		}
		d = apply(d)
		_, _, err = tx.Set(d.key().TableString(), d.json(), nil)
		return err
	})
	if errors.Is(err, buntdb.ErrNotFound) {
		return fmt.Errorf("deployment %s doesn't exist", key.name)
	}
	return err
}

func deleteDeployment(key deploymentKey) error {
	err := db.Update(func(tx *buntdb.Tx) error {
		_, err := tx.Delete(key.TableString())
		return err
	})
	if err == nil || errors.Is(err, buntdb.ErrNotFound) {
		removeKeyFromNameIndex(key)
	}
	return err
}

func getDeployment(key deploymentKey) (deployment, error) {
	var d deployment
	err := db.View(func(tx *buntdb.Tx) error {
		data, err := tx.Get(key.TableString())
		if err != nil {
			return err
		}
		d, err = unmarshalDeployment(data)
		if err != nil {
			return fmt.Errorf("failed to unmarshal deployment from buntdb: %v", err)
		}
		return nil
	})
	if err != nil && strings.HasPrefix(err.Error(), "failed to unmarshal deployment from buntdb") {
		panic("getDeployment failed with unmarshalling error: " + err.Error())
	}
	return d, err
}

// Deprecated, use getDeployment,
// key is in format of ("%s-%d", depname, counter)
func getDeploymentByKeyString(key string) (deployment, bool) {
	var d deployment
	err := db.View(func(tx *buntdb.Tx) error {
		data, err := tx.Get(deploymentTable(key))
		if err != nil {
			return err
		}
		d, err = unmarshalDeployment(data)
		if err != nil {
			return err
		}
		return nil
	})
	return d, err == nil
}

func getDeploymentByName(name string) (deployment, error) {
	keys := getKeysByDeploymentName(name)
	if len(keys) == 1 {
		return getDeployment(keys[0])
	}
	if len(keys) > 1 {
		dep, ok := getDeploymentByKeyString(name)
		if !ok {
			available := make([]string, len(keys))
			for i, key := range keys {
				available[i] = key.String()
			}
			return deployment{}, fmt.Errorf("found multiple deployments of '%s', none matched exactly the provided name, available: %s", name, strings.Join(available, ","))
		}
		return dep, nil
	}
	// fallback, get by the key in case the RollingUpdate deployments are stuck.
	if dep, ok := getDeploymentByKeyString(name); ok {
		return dep, nil
	}
	return deployment{}, fmt.Errorf("deployment '%s' not found", name)
}

func getDeploymentStatus(key deploymentKey) (ProcessStatus, bool) {
	dep, err := getDeployment(key)
	if err != nil {
		return Pending, false
	}
	return dep.Status, true
}

func rangeDeployments(f func(namenum string, p deployment)) error {
	err := db.View(func(tx *buntdb.Tx) error {
		err := tx.Ascend("", func(key, value string) bool {
			dep, err := unmarshalDeployment(value)
			if err != nil {
				log.Printf("Failed to unmarshal deployment from buntdb: %v ||| value=%s", err, value)
				return true // continue iteration
			}
			f(untableKey(key), dep)
			return true // continue iteration
		})
		return err
	})
	return err
}

func getAllDeployments() ([]deployment, error) {
	var deps []deployment
	err := rangeDeployments(func(name string, p deployment) {
		deps = append(deps, p)
	})
	if err != nil {
		return nil, err
	}
	return deps, nil
}

func deploymentsNum() int {
	var num int
	db.View(func(tx *buntdb.Tx) error {
		num, _ = tx.Len()
		return nil
	})
	return num
}

func deploymentTable(key string) string {
	return fmt.Sprintf("deployment:%s", key)
}

func untableKey(deploymentKey string) string {
	length := len("deployment:")
	if len(deploymentKey) <= length {
		log.Println("Deployment key too short", deploymentKey)
		return deploymentKey
	}
	return deploymentKey[length:]
}
