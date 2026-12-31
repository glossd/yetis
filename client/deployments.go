package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/common/unix"
	"github.com/glossd/yetis/server"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sigs.k8s.io/yaml"
	"syscall"
	"text/tabwriter"
	"time"
)

var baseHost = fmt.Sprintf("http://127.0.0.1:%d", server.YetisServerPort)

func init() {
	var baseURL = fmt.Sprintf(baseHost)
	fetch.SetBaseURL(baseURL)
}

func GetDeployments() {
	serverClientVersionsWarning()
	printDeploymentTable()
}

func WatchGetDeployments() {
	watch(printDeploymentTable)
}

func printDeploymentTable() (int, bool) {
	views, err := fetch.Get[[]server.DeploymentInfo]("/deployments")
	if err != nil {
		fmt.Println(err)
		return 0, false
	} else {
		tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(tw, "NAME\tSTATUS\tPID\tRESTARTS\tAGE\tPORT\tCOMMAND")
		for _, d := range views {
			fmt.Fprintln(tw, fmt.Sprintf("%s\t%s\t%d\t%d\t%s\t%s\t%s",
				d.Name, d.Status, d.Pid, d.Restarts, d.Age, d.PortInfo, common.Truncate(d.Command, 25, "...")))
		}
		tw.Flush()
		return len(views), true
	}
}

const upLine = "\033[A"

func watch(f func() (numberOfLines int, ok bool)) {
	var returnToStart string
	preventSignalInterrupt()
	for {
		os.Stdout.WriteString(returnToStart)
		returnToStart = ""
		numberOfLines, ok := f()
		if !ok {
			return
		}
		returnToStart = upLine
		for i := 0; i < numberOfLines; i++ {
			returnToStart += upLine
		}
		returnToStart += "\r"
		time.Sleep(time.Second)
	}
}

func preventSignalInterrupt() {
	go func() {
		// prevent 'signal: interrupt' message from being printed on exit with Ctr^C
		signalChan := make(chan os.Signal, 1)
		signal.Notify(signalChan, os.Interrupt, syscall.SIGTERM)
		<-signalChan
		os.Exit(0)
	}()
}

func DescribeDeployment(name string) {
	serverClientVersionsWarning()
	r, err := GetDeployment(name)
	if err != nil {
		fmt.Println(err)
	} else {
		buf := bytes.Buffer{}
		buf.WriteString(fmt.Sprintf("PID: %d\n", r.Pid))
		buf.WriteString(fmt.Sprintf("Restarts: %d\n", r.Restarts))
		buf.WriteString(fmt.Sprintf("Status: %s\n", r.Status))
		buf.WriteString(fmt.Sprintf("Age: %s\n", r.Age))
		buf.WriteString(fmt.Sprintf("Log Path: %s\n", r.LogPath))
		if r.Spec.Strategy.Type == common.RollingUpdate {
			buf.WriteString(fmt.Sprintf("Rolling Update Restarts: %d\n", r.RollingUpdateRestarts))
		}
		c, err := yaml.Marshal(r.Spec)
		if err != nil {
			panic("failed to marshal config" + err.Error())
		}
		buf.Write(c)
		fmt.Println(buf.String())
	}
}

func GetDeployment(name string) (server.DeploymentFullInfo, error) {
	return fetch.Get[server.DeploymentFullInfo]("/deployments/" + name)
}

func DeleteDeployment(name string) error {
	serverClientVersionsWarning()
	_, err := fetch.Delete[fetch.Empty]("/deployments/"+name, fetch.Config{Client: MustSocketClient()})
	if err != nil {
		fmt.Println(err)
	} else {
		fmt.Printf("Successfully deleted '%s' deployment\n", name)
	}
	return err
}

func Apply(path string) []error {
	serverClientVersionsWarning()
	var errs []error
	configs, err := common.ReadConfigs(path)
	if err != nil {
		errs = append(errs, err)
	}
	for _, config := range configs {
		switch config.Spec.Kind() {
		case common.Secret:
			spec := config.Spec.(common.SecretSpec)
			err = UpsertSecret(spec.Name, spec.Access, spec.Env)
			if err != nil {
				errs = append(errs, err)
			}
		case common.Deployment:
			spec := config.Spec.(common.DeploymentSpec)
			client := http.DefaultClient
			if len(spec.EnvFrom) > 0 {
				client = MustSocketClient()
			}
			res, err := fetch.Post[server.CRDeploymentResponse]("/deployments", spec, fetch.Config{Client: client})
			if err != nil {
				errs = append(errs, err)
				fmt.Printf("Failure applying %s deployment: %s\n", spec.Name, err)
			} else {
				if res.Existed {
					fmt.Printf("Restarted %s deployment successfully\n", spec.Name)
				} else {
					fmt.Printf("Created %s deployment successfully\n", spec.Name)
				}
			}
		}
	}
	return errs
}

func Logs(name string, stream, previous bool) {
	r, err := fetch.Get[server.DeploymentFullInfo]("/deployments/" + name)
	if err != nil {
		fmt.Println(err)
	} else {
		path := r.LogPath
		if stream {
			preventSignalInterrupt()
		}
		if previous {
			var ok bool
			path, ok = server.PreviousLogPath(path)
			if !ok {
				log.Fatalf("Could not find previous log file for deployment %s\n", name)
			}
		}

		err := unix.Cat(path, stream)
		if err != nil {
			fmt.Println("failed to print log file", err)
		}
	}
}

func Restart(name string) error {
	// todo it might take a while, need to have a status
	fmt.Println("Restarting deployment...")
	_, err := fetch.Put[fetch.Empty]("/deployments/"+name+"/restart", nil, fetch.Config{Client: MustSocketClient()})
	if err != nil {
		fmt.Println(err)
	} else {
		fmt.Printf("Successfully restarted '%s' deployment\n", name)
	}
	return err
}

func ListLiveness() {
	raw, err := fetch.Get[[]byte]("/liveness")
	if err != nil {
		fmt.Printf("Failed to list liveness stats: %v\n", err)
		fmt.Println("Body: ", raw)
		os.Exit(1)
	}
	fmt.Println(prettifyJSON(raw))
}

func prettifyJSON(raw []byte) string {
	var prettyJSON bytes.Buffer
	err := json.Indent(&prettyJSON, raw, "", "  ")
	if err != nil {
		return string(raw)
	}
	return prettyJSON.String()
}

func serverClientVersionsWarning() {
	get, err := fetch.Get[server.InfoResponse]("/info")
	if err == nil {
		if get.Version != common.YetisVersion {
			fmt.Printf("Warning: yetis version mismatch, client=%s, server=%s\n", common.YetisVersion, get.Version)
		}
	}
}
