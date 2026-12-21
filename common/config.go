package common

import (
	"errors"
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common/unix"
	"io"
	"log"
	"os"
	"path/filepath"
	yaml2 "sigs.k8s.io/yaml"
	yaml "sigs.k8s.io/yaml/goyaml.v2"
	"strings"
)

func ReadConfigs(path string) ([]Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	cs, err := unmarshal(f)
	if err != nil {
		return nil, err
	}

	absPath, err := unix.ToAbsPath(path)
	if err == nil {
		path = absPath
	}

	cs = setDefault(filepath.Dir(path), setEnvVars(cs))

	var errStr string
	for _, c := range cs {
		err := c.Spec.Validate()
		if err != nil {
			errStr += err.Error() + "\n"
		}
	}
	if errStr != "" {
		return nil, errors.New(errStr)
	}

	return cs, nil
}

func setEnvVars(configs []Config) []Config {
	var newConfigs []Config
	for _, config := range configs {
		switch config.Spec.Kind() {
		case Deployment:
			spec := config.Spec.(DeploymentSpec)
			var newEnvs []EnvVar
			for _, envVar := range spec.Env {
				if strings.HasPrefix(envVar.Value, "$") && len(envVar.Value) > 1 && envVar.Value != "$YETIS_PORT" {
					// $YETIS_PORT is set on the server.
					envVal := os.Getenv(envVar.Value[1:])
					if envVal != "" {
						envVar.Value = envVal
					}
					newEnvs = append(newEnvs, envVar)
				} else {
					newEnvs = append(newEnvs, envVar)
				}
			}
			spec.Env = newEnvs
			config.Spec = spec
		}
		newConfigs = append(newConfigs, config)
	}
	return newConfigs
}

func setDefault(defaultPath string, configs []Config) []Config {
	var newConfigs []Config
	for _, config := range configs {
		switch config.Spec.Kind() {
		case Deployment:
			spec := config.Spec.(DeploymentSpec)
			if spec.Workdir == "" {
				spec.Workdir = defaultPath
			}
			if spec.Logdir == "" {
				spec.Logdir = defaultPath
			}
			config.Spec = spec
		}
		config.Spec = config.Spec.WithDefaults()
		newConfigs = append(newConfigs, config)
	}
	return newConfigs
}
func getCurrentExecDir() string {
	ex, err := os.Executable()
	if err != nil {
		log.Fatalf("Could not get executable: %s", err)
	}
	return filepath.Dir(ex)
}

type Config struct {
	Kind Kind
	Spec Spec
}

func unmarshal(input io.Reader) ([]Config, error) {
	var configs []Config
	type ReadConfig struct {
		Kind Kind
		Spec any
	}

	d := yaml.NewDecoder(input)
	for {
		var c ReadConfig
		err := d.Decode(&c)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		switch c.Kind {
		case Secret:
			spec, err := unmarshalSpec[SecretSpec](c.Spec)
			if err != nil {
				return nil, fmt.Errorf("invalid deployment spec: %s", err)
			}
			configs = append(configs, Config{Kind: Deployment, Spec: spec})
		case "":
			fallthrough // backward compatibility
		case Deployment:
			spec, err := unmarshalSpec[DeploymentSpec](c.Spec)
			if err != nil {
				return nil, fmt.Errorf("invalid deployment spec: %s", err)
			}
			configs = append(configs, Config{Kind: Deployment, Spec: spec})
		default:
			return nil, fmt.Errorf("invalid kind: %s", c.Kind)
		}
	}

	return configs, nil
}

func unmarshalSpec[T Spec](in any) (T, error) {
	var t T
	yamlBytes, err := yaml.Marshal(in)
	if err != nil {
		return t, err
	}
	jsonBytes, err := yaml2.YAMLToJSONStrict(yamlBytes)
	if err != nil {
		return t, err
	}
	res, err := fetch.Unmarshal[T](string(jsonBytes))
	if err != nil {
		return t, err
	}
	return res, nil

}
