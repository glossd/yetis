package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/server/secrets"
	"github.com/tidwall/buntdb"
	"log"
	"strings"
	"time"
)

var repo *common.Repository[deployment]

func initDB(dbFilePath string) func() error {
	var db *buntdb.DB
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
	repo = common.NewRepository[deployment](db, "deployment")
	secrets.InitDB(db)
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

func (d deployment) Marshal() (string, error) {
	res, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	return string(res), nil
}

func unmarshalDeployment(data string) (deployment, error) {
	var d deployment
	err := json.Unmarshal([]byte(data), &d)
	if err != nil {
		return deployment{}, err
	}
	return d, nil
}

func (d deployment) Unmarshal(data string) (common.Entity, error) {
	var e deployment
	err := json.Unmarshal([]byte(data), &e)
	if err != nil {
		return deployment{}, err
	}
	return e, nil
}

func (d deployment) Name() string {
	return "deployment"
}

func (d deployment) KeyString() string {
	return d.key().String()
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

	err := repo.Save(dep, upsert)
	if err != nil {
		if errors.Is(err, common.ErrInsertDuplicate) {
			log.Println("try to upsert deployment with upsert disabled:", err)
		}
		return dep, err
	}

	addKeyToNameIndex(dep.key())

	return dep, nil
}

func updateDeployment(key deploymentKey, s common.DeploymentSpec, pid int, logPath string, incRestarts bool) error {
	return repo.Update(key.String(), func(d deployment) deployment {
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
	err := repo.Update(key.String(), func(d deployment) deployment {
		d.Status = status
		return d
	})
	if err != nil {
		log.Printf("Failed to update deployment status '%s': %s\n", key.name, err)
	}
}

func deleteDeployment(key deploymentKey) error {
	err := repo.Delete(key.String())
	if err == nil || errors.Is(err, buntdb.ErrNotFound) {
		removeKeyFromNameIndex(key)
	}
	return err
}

func getDeployment(key deploymentKey) (deployment, error) {
	return repo.Get(key.String())
}

// Deprecated, use getDeployment,
// key is in format of ("%s-%d", depname, counter)
func getDeploymentByKeyString(key string) (deployment, bool) {
	d, err := repo.Get(key)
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
	return repo.Range(f)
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
	num, _ := repo.Length()
	return num
}

func deploymentTable(key string) string {
	return fmt.Sprintf("deployment:%s", key)
}
