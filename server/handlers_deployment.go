package server

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/proxy"
	"github.com/glossd/yetis/server/secrets"
	"log"
	"slices"
	"strconv"
	"time"
)

type CRDeploymentResponse struct {
	// True if restarted, false if created
	Existed bool
}

func CreateOrRestartDeployment(req fetch.Request[common.DeploymentSpec]) (*CRDeploymentResponse, error) {
	spec := req.Body
	// Validation
	if spec.Strategy.Type == common.Recreate {
		if spec.Proxy.Port == 0 && spec.LivenessProbe.Port() == 0 {
			return nil, fmt.Errorf("either livenessProbe.tcpSocket.port or proxy.port must be specified for Recreate strategy")
		}
	}
	if spec.Strategy.Type == common.RollingUpdate {
		if spec.LivenessProbe.Port() > 0 {
			return nil, fmt.Errorf("livenessProxy.tcpSocket.port can't be specified with RollingUpdate strategy")
		}
		if spec.Proxy.Port == 0 {
			return nil, fmt.Errorf("proxy.port must be specified with RollingUpdate strategy")
		}
	}

	if spec.Proxy.Port > 0 && spec.LivenessProbe.Port() > 0 {
		return nil, fmt.Errorf("livenessProxy.tcpSocket.port can't be specified with proxy.port")
	}

	// If the deployment already exists, restart it
	keys := getKeysByDeploymentName(spec.Name)
	if len(keys) > 0 {
		err := restartDeployment(req.Context, spec.Name, &spec)
		if err != nil {
			return nil, err
		}
		return &CRDeploymentResponse{Existed: true}, nil
	}

	if spec.LivenessProbe.Port() > 0 {
		if common.IsPortOpen(spec.LivenessProbe.Port()) {
			return nil, fmt.Errorf("port of livenessProbe %d is already busy", spec.LivenessProbe.Port())
		}
	}

	// Begin creating the deployment
	spec, err := setYetisPortEnv(spec.WithDefaults().(common.DeploymentSpec))
	if err != nil {
		return nil, err
	}

	if spec.Proxy.Port > 0 {
		err := proxy.CreatePortForwarding(spec.Proxy.Port, spec.LivenessProbe.Port())
		if err != nil {
			return nil, fmt.Errorf("failed to create proxy: %s", err)
		}
	}

	dep, err := startDeploymentWithEnv(spec, 0, false, false)
	if err != nil {
		if spec.Proxy.Port > 0 {
			_ = proxy.DeletePortForwarding(spec.Proxy.Port, spec.LivenessProbe.Port())
		}
		return nil, err
	}

	startLivenessCheck(dep.key(), spec)

	return &CRDeploymentResponse{Existed: false}, nil
}

func NoSecrets_CreateOrRestartDeployment(req fetch.Request[common.DeploymentSpec]) (*CRDeploymentResponse, error) {
	spec := req.Body
	if len(spec.EnvFrom) == 0 {
		return CreateOrRestartDeployment(req)
	}
	return nil, fmt.Errorf("no secrets allowed on the unsecured endpoint")
}

func startDeploymentWithEnv(spec common.DeploymentSpec, rollingRestarts int, upsert, setYetisPort bool) (deployment, error) {
	key := deploymentKey{name: spec.Name, rollingUpdateRestarts: rollingRestarts}
	var err error
	if setYetisPort {
		spec, err = setYetisPortEnv(spec.WithDefaults().(common.DeploymentSpec))
		if err != nil {
			return deployment{}, err
		}
	}
	err = spec.Validate()
	if err != nil {
		return deployment{}, fmt.Errorf("deployment %s spec is invalid: %s", spec.Name, err)
	}

	dep, err := saveDeploymentRollingUpdate(spec, rollingRestarts, upsert)
	if err != nil {
		return deployment{}, fmt.Errorf("saving deployment '%s': %s", spec.Name, err)
	}

	allSecretEnvs, err := getAllSecretEnvs(dep.Spec)
	if err != nil {
		return deployment{}, fmt.Errorf("getting all secret envs: %s", err)
	}
	// todo also liveness check
	pid, logPath, err := launchProcess(spec, false, allSecretEnvs)
	if err != nil {
		delErr := deleteDeployment(key)
		if delErr != nil {
			log.Printf("launchProcess failure, failed to delete deployment '%s': %s", spec.Name, err)
		}
		return deployment{}, err
	}
	err = updateDeployment(key, spec, pid, logPath, false)
	if err != nil {
		err := fmt.Errorf("deployment was launched, but Yetis failed to persist the update, deployment=%s, pid=%d : %v", key.name, pid, err)
		log.Printf("Data corruption! %s\n", err.Error())
		return dep, err
	}
	return dep, nil
}

const yetisPortEnv = "YETIS_PORT"

func setYetisPortEnv(c common.DeploymentSpec) (common.DeploymentSpec, error) {
	freePort, err := common.GetFreePort()
	if err != nil {
		return common.DeploymentSpec{}, fmt.Errorf("failed to assigned port: %s", err)
	}
	if c.LivenessProbe.Port() == 0 || isYetisPortUsed(c) {
		c.LivenessProbe.TcpSocket.Port = freePort
	}

	var newEnvs []common.EnvVar
	for _, envVar := range c.Env {
		if envVar.Name == yetisPortEnv {
			// remove old env
			continue
		}
		newEnvs = append(newEnvs, envVar)
	}
	newEnvs = append(newEnvs, common.EnvVar{Name: yetisPortEnv, Value: strconv.Itoa(freePort)})
	c.Env = newEnvs
	return c, nil
}

func isYetisPortUsed(c common.DeploymentSpec) bool {
	return c.YetisPort() == c.LivenessProbe.TcpSocket.Port
}

func getAllSecretEnvs(depSpec common.DeploymentSpec) ([]byte, error) {
	if len(depSpec.EnvFrom) == 0 {
		return nil, nil
	}

	var allEnvs []common.EnvVar
	// todo use socket
	// todo create batch endpoint
	for _, envFrom := range depSpec.EnvFrom {
		r := fetch.Request[fetch.Empty]{}
		r.PathValues = map[string]string{"name": envFrom.Secret}
		s, err := secrets.GetSecret(r)
		if err != nil {
			return nil, fmt.Errorf("getting secret '%s': %s", depSpec.Name, err)
		}
		if len(s.Spec.Access) > 0 && !slices.Contains(s.Spec.Access, depSpec.Name) {
			return nil, fmt.Errorf("deployment %s does not have access to secret %s", depSpec.Name, s.Spec.Name)
		}
		allEnvs = append(allEnvs, s.Spec.Env...)
	}

	var buffer bytes.Buffer
	for _, env := range allEnvs {
		buffer.WriteString(env.Name)
		buffer.WriteString("=")
		buffer.WriteString(env.Value)
		buffer.WriteString("\n")
	}
	return buffer.Bytes(), nil
}

type DeploymentInfo struct {
	Name     string
	Status   string
	Pid      int
	Restarts int
	Age      string
	Command  string
	// Deprecated.
	LivenessPort int
	PortInfo     string
}

func ListDeployment() ([]DeploymentInfo, error) {
	var res []DeploymentInfo
	rangeDeployments(func(name string, p deployment) {
		portInfo := strconv.Itoa(p.Spec.LivenessProbe.Port())
		if p.Spec.Proxy.Port > 0 {
			portInfo = strconv.Itoa(p.Spec.Proxy.Port) + " to " + strconv.Itoa(p.Spec.LivenessProbe.Port())
		}
		displayName := p.Spec.Name
		if p.Spec.Strategy.Type == common.RollingUpdate && p.RollingUpdateRestarts > 0 {
			displayName = fmt.Sprintf("%s(%d)", displayName, p.RollingUpdateRestarts)
		}
		res = append(res, DeploymentInfo{
			Name:         displayName,
			Status:       p.Status.String(),
			Pid:          p.Pid,
			Restarts:     p.Restarts,
			Age:          ageSince(p.CreatedAt),
			Command:      p.Spec.Cmd,
			LivenessPort: p.Spec.LivenessProbe.Port(),
			PortInfo:     portInfo,
		})
	})

	sortDeployments(res)
	return res, nil
}

func sortDeployments(res []DeploymentInfo) {
	slices.SortFunc(res, func(a, b DeploymentInfo) int {
		return cmp.Compare(a.Name, b.Name)
	})
}

func ageSince(t time.Time) string {
	age := time.Now().Sub(t)
	if age > 48*time.Hour {
		days := age.Hours() / 24
		return fmt.Sprintf("%.0fd", days)
	}
	if age > time.Hour {
		return fmt.Sprintf("%dh%dm", int(age.Hours()), int(age.Minutes())-(int(age.Hours())*60))
	}
	if age > time.Minute {
		return fmt.Sprintf("%dm%ds", int(age.Minutes()), int(age.Seconds())-(int(age.Minutes())*60))
	}
	return fmt.Sprintf("%ds", int(age.Seconds()))
}

type DeploymentFullInfo struct {
	Pid                   int
	Restarts              int
	Status                string
	Age                   string
	LogPath               string
	RollingUpdateRestarts int
	Spec                  common.DeploymentSpec
}

func GetDeployment(r fetch.Request[fetch.Empty]) (*DeploymentFullInfo, error) {
	name := r.PathValues["name"]
	if name == "" {
		return nil, fmt.Errorf("name can't be empty")
	}
	d, err := getDeploymentByName(name)
	if err != nil {
		return nil, err
	}
	return deploymentToInfo(d), nil
}

func deploymentToInfo(p deployment) *DeploymentFullInfo {
	return &DeploymentFullInfo{
		Pid:                   p.Pid,
		Restarts:              p.Restarts,
		RollingUpdateRestarts: p.RollingUpdateRestarts,
		Status:                p.Status.String(),
		Age:                   ageSince(p.CreatedAt),
		LogPath:               p.LogPath,
		Spec:                  p.Spec,
	}
}

func DeleteDeployment(r fetch.Request[fetch.Empty]) error {
	name := r.PathValues["name"]
	if name == "" {
		return fmt.Errorf(`name can't be empty`)
	}

	d, err := getDeploymentByName(name)
	if err != nil {
		return err
	}
	name = d.Spec.Name

	updateDeploymentStatus(d.key(), Terminating)

	err = terminateProcess(r.Context, d.Pid)
	if err != nil {
		return err
	}

	err = deleteDeployment(d.key())
	if err != nil {
		log.Printf("Deployment was not deleted from bunt db '%s': %v", d.Spec.Name, err)
	}
	deleteLivenessCheck(d.key())
	if d.Spec.Proxy.Port > 0 {
		err := proxy.DeletePortForwarding(d.Spec.Proxy.Port, d.Spec.LivenessProbe.Port())
		if err != nil {
			log.Println("Failed to delete port forwarding:", err)
		}
	}
	log.Printf("Deleted deployment '%s'\n", d.Spec.Name)
	return nil
}

func RestartDeployment(r fetch.Request[fetch.Empty]) error {
	name := r.PathValues["name"]
	if name == "" {
		return fmt.Errorf(`name can't be empty`)
	}
	return restartDeployment(r.Context, name, nil)
}

func restartDeployment(ctx context.Context, name string, reapplySpec *common.DeploymentSpec) error {
	oldDeployment, err := getDeploymentByName(name)
	if err != nil {
		return err
	}

	if reapplySpec != nil {
		if oldDeployment.Spec.Strategy.Type != reapplySpec.Strategy.Type {
			return fmt.Errorf("couldn't restart deployment '%s': strategy.type must be the same, delete the existing one and apply again", reapplySpec.Name)
		}
		if oldDeployment.Spec.Proxy.Port != reapplySpec.Proxy.Port {
			return fmt.Errorf("couldn't restart deployment '%s': proxy.prot must be the same, delete the existing one and apply again", reapplySpec.Name)
		}
	}

	deleteLivenessCheck(oldDeployment.key())
	if oldDeployment.Spec.Strategy.Type == common.RollingUpdate {
		applySpec := oldDeployment.Spec
		if reapplySpec != nil {
			applySpec = *reapplySpec
		}
		newKey := deploymentKey{name: oldDeployment.Spec.Name, rollingUpdateRestarts: oldDeployment.RollingUpdateRestarts + 1}
		newDep, err := startDeploymentWithEnv(applySpec, newKey.rollingUpdateRestarts, false, true)
		if err != nil {
			return fmt.Errorf("rastart failed: the new rolling deployment of '%s' failed to start: %s", oldDeployment.Spec.Name, err)
		}
		startLivenessCheck(newDep.key(), newDep.Spec)
		// check that the new deployment is healthy

		duration := 10000*time.Millisecond + newDep.Spec.LivenessProbe.InitialDelayDuration() + time.Duration(newDep.Spec.LivenessProbe.FailureThreshold)*newDep.Spec.LivenessProbe.PeriodDuration()
		timeout := time.After(duration)
	loop:
		for {
			select {
			case <-timeout:
				// don't delete, need to see what went wrong.
				return fmt.Errorf("rastart failed: the new '%s' deployment isn't healthy: context deadline exceeded", newKey.String())
			default:
				depStatus, ok := getDeploymentStatus(newKey)
				if !ok {
					// shouldn't happen
					return fmt.Errorf("rastart failed: new '%s' deployment not found", oldDeployment.Spec.Name)
				}
				if depStatus == Running {
					break loop
				}
			}
		}

		// point to the new port
		err = proxy.UpdatePortForwarding(newDep.Spec.Proxy.Port, oldDeployment.Spec.LivenessProbe.Port(), newDep.Spec.LivenessProbe.Port())
		if err != nil {
			return fmt.Errorf("started new deployment but failed to update proxy: %s", err)
		}

		// give it 50 millis in case the deployment doesn't have graceful shutdown
		time.Sleep(50 * time.Millisecond)

		// delete old deployment
		err = DeleteDeployment(fetch.Request[fetch.Empty]{Context: ctx, PathValues: map[string]string{"name": oldDeployment.key().String()}})
		if err != nil {
			return fmt.Errorf("failed to delete old deployment '%s': %s", oldDeployment.Spec.Name, err)
		}

	} else {
		err := terminateProcess(ctx, oldDeployment.Pid)
		if err != nil {
			return fmt.Errorf("failed to terminate deployment's process: %s", err)
		}
		var applySpec = oldDeployment.Spec
		if reapplySpec != nil {
			applySpec = *reapplySpec
		}
		newDep, err := startDeploymentWithEnv(applySpec, 0, true, true)
		if err != nil {
			return fmt.Errorf("faield to start deployment: %s", err)
		}

		if newDep.Spec.Proxy.Port > 0 {
			err := proxy.UpdatePortForwarding(newDep.Spec.Proxy.Port, oldDeployment.Spec.LivenessProbe.Port(), newDep.Spec.LivenessProbe.Port())
			if err != nil {
				return fmt.Errorf("restarted deployment but failed to update proxy port: %s", err)
			}
		}

		startLivenessCheck(newDep.key(), newDep.Spec)
	}

	return nil
}
