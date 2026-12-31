package server

import (
	"context"
	"errors"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/proxy"
	"github.com/tidwall/buntdb"
	"log"
	"time"
)

var thresholdMap = common.Map[deploymentKey, Threshold]{}
var livenessMap = common.Map[deploymentKey, chan bool]{}

type Threshold struct {
	SuccessCount int
	FailureCount int
}

const defaultRestartLimit = 2

// Non-blocking
func startLivenessCheck(key deploymentKey, c common.DeploymentSpec) {
	runLivenessCheck(key, c.LivenessProbe.InitialDelayDuration(), c.LivenessProbe.PeriodDuration(), defaultRestartLimit, nil)
}

// Non-blocking.
func runLivenessCheck(key deploymentKey, init, period time.Duration, restartsLimit int, stop chan bool) {
	if stop == nil {
		stop = make(chan bool)
	}
	livenessMap.Store(key, stop)
	cleanUp := func() {
		livenessMap.Delete(key)
		thresholdMap.Delete(key)
	}
	go func() {
		select {
		case <-stop:
			cleanUp()
			return
		case <-time.After(init):
			var ticker = time.NewTicker(period).C

			// check instantly
			if t := heartbeat(key, restartsLimit); t == dead {
				cleanUp()
				return
			}
			for {
				select {
				case <-stop:
					cleanUp()
					return
				case <-ticker:
					switch heartbeat(key, restartsLimit) {
					case dead:
						cleanUp()
						return
					case tryAgain:
						select {
						case <-stop:
							cleanUp()
							return
						case <-time.After(time.Duration(restartsLimit/2) * time.Minute):
							runLivenessCheck(key, init, period, restartsLimit*2, stop)
							return
						}
					}
				}
			}
		}
	}()
}

// Blocking
// * it seems timeout happens during TestLivenessRestart on server shutdown.
func deleteLivenessCheck(key deploymentKey) bool {
	v, ok := livenessMap.Load(key)
	if ok {
		select {
		case v <- true:
			close(v)
			return true
		case <-time.After(3 * time.Second):
			log.Printf("delete liveness %s timeout\n", key)
			return false
		}
	}
	return false
}

type heartbeatResult int

const (
	dead = iota // releases the go routine for GC
	tryAgain
	alive
)

func heartbeat(key deploymentKey, restartsLimit int) heartbeatResult {
	dep, err := getDeployment(key)
	if err != nil {
		if errors.Is(err, buntdb.ErrNotFound) {
			return dead
		} else {
			log.Printf("heartbeat error: getDeployment: %v\n", err)
			return tryAgain
		}
	}
	if dep.Status == Terminating {
		return alive
	}

	var port = dep.Spec.LivenessProbe.Port()
	// Remove 10 milliseconds for everything to process and wait for the new tick.
	portOpen := isPortOpen(port, dep.Spec.LivenessProbe.PeriodDuration()-10*time.Millisecond)
	tsh, ok := thresholdMap.Load(key)
	if !ok {
		tsh = Threshold{}
	}
	if portOpen {
		tsh.FailureCount = 0
		tsh.SuccessCount++
	} else {
		tsh.FailureCount++
		tsh.SuccessCount = 0
	}
	thresholdMap.Store(key, tsh)

	if tsh.FailureCount >= dep.Spec.LivenessProbe.FailureThreshold {
		// isPortOpen would wait LivenessProbe.PeriodDuration (by default 10 sec)
		// getting the fresh version of the deployment.
		dep, err = getDeployment(key)
		if err != nil {
			if errors.Is(err, buntdb.ErrNotFound) {
				return dead
			} else {
				log.Printf("heartbeat error: getDeployment: %v\n", err)
				return tryAgain
			}
		}
		if dep.Restarts >= restartsLimit {
			updateDeploymentStatus(dep.key(), Failed)
			thresholdMap.Delete(dep.key())
			AlertFail(dep.key())
			return tryAgain
		}
		log.Printf("Restarting '%s' deployment, failureThreshold was reached\n", dep.Spec.Name)
		allSecretEnvs, err := getAllSecretEnvs(dep.Spec)
		if err != nil {
			// todo sent dead if the secret doesn't exist or the access was removed.
			log.Printf("Failed to get all secret envs for %s deployment: %s \n", dep.key(), err)
			return tryAgain
		}

		updateDeploymentStatus(dep.key(), Terminating)
		ctx, cancelCtx := context.WithTimeout(context.Background(), dep.Spec.LivenessProbe.PeriodDuration())
		defer cancelCtx()
		err = terminateProcess(ctx, dep.Pid)
		if err != nil {
			log.Printf("failed to terminate process, deployment=%s, pid=%d\n", dep.Spec.Name, dep.Pid)
		} else {
			log.Printf("terminated '%s' deployment, pid=%d\n", dep.Spec.Name, dep.Pid)
		}

		updateDeploymentStatus(dep.key(), Pending)

		newSpec, err := setYetisPortEnv(dep.Spec)
		if err != nil {
			log.Printf("failed to set prot env for %s deployment: %s \n", dep.key(), err)
			return tryAgain
		}

		_ = updateDeployment(dep.key(), newSpec, 0, "", false)

		pid, logPath, err := launchProcess(newSpec, false, allSecretEnvs)
		if err != nil {
			log.Printf("Liveness failed to restart deployment '%s': %s\n", newSpec.Name, err)
		}
		_ = updateDeployment(dep.key(), newSpec, pid, logPath, true)
		thresholdMap.Delete(dep.key())
		if newSpec.Proxy.Port > 0 {
			err := proxy.UpdatePortForwarding(newSpec.Proxy.Port, dep.Spec.LivenessProbe.Port(), newSpec.LivenessProbe.Port())
			if err != nil {
				log.Printf("Liveness restarted deployment, but failed to restart service: %s", err)
			} else {
				log.Printf("Liveness changed service of '%s' target port to %d\n", newSpec.Name, newSpec.LivenessProbe.Port())
			}
		}

		// wait for initial delay
		time.Sleep(newSpec.LivenessProbe.InitialDelayDuration())
		return alive
	}
	if tsh.SuccessCount >= dep.Spec.LivenessProbe.SuccessThreshold {
		updateDeploymentStatus(dep.key(), Running)
		if dep.Status != Running { // if it wasn't already running
			// Status could be Pending after Failed. Threshold could be cleaned after Failed.
			// It will be triggered at the start of the process for example, but AlertRecovery checks if the process failed before.
			// not specifying the right condition will spam logs with "alert was not triggered"
			AlertRecovery(dep.key())
		}
	}
	return alive
}

var isPortOpenMock *bool

func isPortOpen(port int, dur time.Duration) bool {
	if isPortOpenMock != nil {
		return *isPortOpenMock
	}
	return common.DialPort(port, dur) == nil
}

type ListLivenessResponse struct {
	LivenessRoutines []string
	ThresholdMap     map[string]Threshold
	InAlert          []string
}

func ListLiveness() (ListLivenessResponse, error) {
	var livenessRoutines []string
	livenessMap.Range(func(key deploymentKey, value chan bool) bool {
		livenessRoutines = append(livenessRoutines, key.String())
		return true
	})
	thrMap := make(map[string]Threshold)
	thresholdMap.Range(func(key deploymentKey, value Threshold) bool {
		thrMap[key.String()] = value
		return true
	})
	var inAlert []string
	alertStore.Range(func(key string, value struct{}) bool {
		inAlert = append(inAlert, key)
		return true
	})
	return ListLivenessResponse{
		LivenessRoutines: livenessRoutines,
		ThresholdMap:     thrMap,
		InAlert:          inAlert,
	}, nil
}
