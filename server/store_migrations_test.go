package server

import (
	"github.com/glossd/yetis/common"
	"github.com/tidwall/buntdb"
	"testing"
)

func TestMigrations_AddRollingUpdateRestartsToDeployments(t *testing.T) {
	resetDeploymentStore(t)
	dep, err := saveDeploymentRollingUpdate(common.DeploymentSpec{Name: "dep", Strategy: common.DeploymentStrategy{Type: common.RollingUpdate}}, 0, false)
	if err != nil {
		t.Fatal(err)
	}

	dep.Spec.Name = "old-2"

	err = repo.GetDB().Update(func(tx *buntdb.Tx) error {
		_, _, err := tx.Set(deploymentTable("old-2"), dep.MustJSON(), nil)
		return err
	})
	assert(t, err, nil)

	_, ok := getDeploymentByKeyString("old-2")
	if !ok {
		t.Error("old-2 deployment doesn't exist")
	}

	err = addRollingUpdateRestartsToDeployments()
	assert(t, err, nil)

	// should not
	dep, ok = getDeploymentByKeyString("old-2")
	if !ok {
		t.Error("old deployment doesn't exist")
	}
	if dep.RollingUpdateRestarts != 2 {
		t.Error("old rolling update doesn't have 2 restarts")
	}
}
