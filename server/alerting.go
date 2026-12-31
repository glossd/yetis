package server

import (
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"log"
	yaml "sigs.k8s.io/yaml/goyaml.v2"
)

// Why not persist alerting?
// potentially the server could be shut down during a service failure,
// and after booting the service could start without failing, making
// the engineer on duty think it is still down. However, it is better
// to simply notify of the reboot.
// name of the deployment is used as a key, since restart can recover the deployment
var alertStore = common.Map[string, struct{}]{}

func AlertFail(key deploymentKey) error {
	d, err := getDeployment(key)
	if err != nil {
		log.Printf("AlertFail skipped: deployment %s not found\n", key)
		return err
	}
	_, loaded := alertStore.LoadOrStore(key.name, struct{}{})
	if loaded {
		return fmt.Errorf("alert has already been sent")
	}

	info, err := fetch.Marshal(deploymentToInfo(d))
	if err != nil {
		log.Printf("AlertFail skipped: marshal: %s\n", err)
		return err
	}
	err = serverConfig.Alerting.Send(fmt.Sprintf("Deployment %s Failed", d.Spec.Name), info)
	if err != nil {
		log.Printf("AlertFail skipped: send: %s", err)
		return err
	}
	return nil
}

func AlertRecovery(key deploymentKey) error {
	_, loaded := alertStore.LoadAndDelete(key.name)
	if !loaded {
		err := fmt.Errorf("alert not triggered for %s", key)
		log.Printf("AlertRecovery skipped: %s\n", err)
		return err
	}
	d, err := getDeployment(key)
	if err != nil {
		log.Printf("AlertRecovery skipped: %s\n", err)
		return err
	}
	info, err := yaml.Marshal(deploymentToInfo(d))
	if err != nil {
		log.Printf("AlertRecovery skipped: marshal: %s\n", err)
		return err
	}
	err = serverConfig.Alerting.Send(fmt.Sprintf("Deployment %s Recovered", d.Spec.Name), string(info))
	if err != nil {
		log.Printf("AlertRecovery skipped: send: %s", err)
		return err
	}
	return nil
}
