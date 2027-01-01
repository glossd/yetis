package server

import (
	"fmt"
	"github.com/glossd/yetis/common"
	"log"
	"strconv"
	"strings"
)

// todo oldVersion will start the migration process, if yetis restarts.
// for now they are idempotent.
// fixme persist the last migration to prevent repeating migrations.

func runMigrations(oldVersion string) error {
	if oldVersion == "" {
		return nil
	}
	res, err := common.CompareVersion(oldVersion, "v0.5.0")
	if err != nil {
		return fmt.Errorf("unsupported old version %s of Yetis: %s", oldVersion, err)
	}
	if res < 0 {
		// persistence was introduced in v0.5.0
		return nil
	}

	if res, err := common.CompareVersion(oldVersion, "v0.5.1"); err == nil && res == -1 {
		err := addRollingUpdateRestartsToDeployments()
		if err != nil {
			return fmt.Errorf("addRollingUpdateRestartsToDeployments migration failure: %v", err)
		}
	}
	return nil
}

// Idempotent
func addRollingUpdateRestartsToDeployments() error {
	deployments, err := getAllDeployments()
	if err != nil {
		return fmt.Errorf("errror getting all deployments: %v", err)
	}

	var deploymentsToUpdate []deployment
	for _, d := range deployments {
		if d.Spec.Strategy.Type == common.RollingUpdate {
			lastDash := strings.LastIndex(d.Spec.Name, "-")
			if lastDash == -1 {
				continue
			}

			counterStr := d.Spec.Name[lastDash+1:]
			counter, err := strconv.Atoi(counterStr)
			if err != nil {
				continue
			}
			if counter > 0 {
				d.RollingUpdateRestarts = counter
				d.Spec.Name = d.Spec.Name[:lastDash]
			}
			deploymentsToUpdate = append(deploymentsToUpdate, d)
		}
	}

	for _, d := range deploymentsToUpdate {
		err := repo.Save(d, true)
		if err != nil {
			log.Printf("AddRollingUpdateRestartsToDeployments: error adding rolling update: %v", err)
			continue
		}
		addKeyToNameIndex(d.key())
	}
	return nil
}
