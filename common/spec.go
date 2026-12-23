package common

import (
	"fmt"
	"strconv"
	"time"
)

type Kind string

const (
	Deployment Kind = "Deployment"
	Secret     Kind = "Secret"
)

type StrategyType string

const (
	RollingUpdate StrategyType = "RollingUpdate"
	Recreate      StrategyType = "Recreate"
)

type Spec interface {
	Validate() error
	Kind() Kind
	WithDefaults() Spec
}

type DeploymentSpec struct {
	Name          string
	Cmd           string
	PreCmd        string
	Workdir       string
	Logdir        string
	Strategy      DeploymentStrategy
	LivenessProbe Probe `yaml:"livenessProbe"`
	Env           []EnvVar
	EnvFrom       []EnvSecret
	Proxy         Proxy
}

func (ds DeploymentSpec) Validate() error {
	if ds.Cmd == "" {
		return fmt.Errorf("invalid spec: cmd is required")
	}
	if ds.Name == "" {
		return fmt.Errorf("invalid spec: name is required")
	}
	if ds.Strategy.Type != Recreate && ds.Strategy.Type != RollingUpdate {
		return fmt.Errorf("invalid strategy type: %s", ds.Strategy.Type)
	}

	return nil
}

func (ds DeploymentSpec) Kind() Kind {
	return Deployment
}

func (ds DeploymentSpec) WithDefaults() Spec {
	if ds.LivenessProbe.InitialDelaySeconds == 0 {
		ds.LivenessProbe.InitialDelaySeconds = 10
	}
	if ds.LivenessProbe.PeriodSeconds == 0 {
		ds.LivenessProbe.PeriodSeconds = 10
	}
	if ds.LivenessProbe.FailureThreshold == 0 {
		ds.LivenessProbe.FailureThreshold = 3
	}
	if ds.LivenessProbe.SuccessThreshold == 0 {
		ds.LivenessProbe.SuccessThreshold = 1
	}
	if ds.Strategy.Type == "" {
		ds.Strategy.Type = Recreate
	}
	return ds
}

func (ds DeploymentSpec) YetisPort() int {
	port, err := strconv.Atoi(ds.GetEnv("YETIS_PORT"))
	if err != nil {
		return 0
	}
	return port
}

func (ds DeploymentSpec) GetEnv(name string) string {
	for _, envVar := range ds.Env {
		if envVar.Name == name {
			return envVar.Value
		}
	}
	return ""
}

type Probe struct {
	TcpSocket           TcpSocket `yaml:"tcpSocket"`
	InitialDelaySeconds float64   `yaml:"initialDelaySeconds"`
	PeriodSeconds       float64   `yaml:"periodSeconds"`
	FailureThreshold    int       `yaml:"failureThreshold"`
	SuccessThreshold    int       `yaml:"successThreshold"`
}

type TcpSocket struct {
	Port int
}

func (p Probe) Port() int {
	return p.TcpSocket.Port
}

func (p Probe) InitialDelayDuration() time.Duration {
	return time.Millisecond * time.Duration(p.InitialDelaySeconds*1000)
}

func (p Probe) PeriodDuration() time.Duration {
	return time.Millisecond * time.Duration(p.PeriodSeconds*1000)
}

type EnvVar struct {
	Name  string
	Value string
}

type EnvSecret struct {
	Secret string
}
type DeploymentStrategy struct {
	Type StrategyType
}

type Proxy struct {
	Port int
}

type SecretSpec struct {
	Name   string
	Access []string
	Env    []EnvVar
}

func (s SecretSpec) Validate() error {
	if s.Name == "" {
		return fmt.Errorf("invalid spec: name is required")
	}
	if len(s.Env) == 0 {
		return fmt.Errorf("invalid spec: at least one env is required")
	}
	return nil
}

func (s SecretSpec) Kind() Kind {
	return Secret
}

func (s SecretSpec) WithDefaults() Spec {
	return s
}
