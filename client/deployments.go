package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/common/unix"
	"github.com/glossd/yetis/server"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sigs.k8s.io/yaml"
	"syscall"
	"text/tabwriter"
	"time"
)

var TestType = ""

var baseHost = fmt.Sprintf("http://127.0.0.1:%d", server.YetisServerPort)

func init() {
	var baseURL = fmt.Sprintf(baseHost)
	fetch.SetBaseURL(baseURL)
}

type Settings struct {
	Alerting
}

type Alerting interface {
}

type MailAlerting struct {
	Host     string
	From     string
	Username string
	Password string
}

func StartBackground(pathToConfig, oldVersion string, skipQuestions bool) error {
	if !unix.ExecutableExists("yetis") {
		fmt.Println("yetis is not installed")
	}

	c := common.YetisConfig{}.WithDefaults()
	if pathToConfig != "" {
		var err error
		c, err = common.ReadServerConfig(pathToConfig)
		if err != nil {
			return err
		}
	}

	if common.IsRoot() {
		if c.Deployment.Username == "" {
			fmt.Println("Warning: deployment.username is not configured, the commands will be executed with root user.")
			if !skipQuestions {
				yes := unix.AskForConfirmation("Do you still want to proceed?")
				if !yes {
					os.Exit(0)
				}
			}
		} else {
			if _, _, err := unix.GetUserIdAndGroupId(c.Deployment.Username); err != nil {
				return fmt.Errorf("unable to get user id and group id of %s: %s\n", c.Deployment.Username, err)
			}
		}
	} else {
		fmt.Println("Running not as root, proxy directive will not work.")
		if !skipQuestions {
			yes := unix.AskForConfirmation("Do you still want to proceed?")
			if !yes {
				os.Exit(0)
			}
		}
	}

	if err := unix.MkDirIfNotExists(c.Logdir); err != nil {
		return fmt.Errorf("server log directory %s: %s\n", c.Logdir, err)
	}
	logFilePath := filepath.Join(c.Logdir, common.YetisLogFileName)
	file, err := os.OpenFile(logFilePath, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0750)
	if err != nil {
		fmt.Println("Failed to open log file at", logFilePath, err)
	}
	command := []string{"yetis", "run", "-f", pathToConfig}
	command = append(command, "-o", oldVersion)
	cmd := exec.Command("nohup", command...)
	cmd.Stdout = file
	cmd.Stderr = file
	err = cmd.Start()
	if err != nil {
		fmt.Println("Failed to start Yetis:", err)
	}
	time.Sleep(15 * time.Millisecond)
	if !common.IsPortOpenRetry(server.YetisServerPort, 10*time.Millisecond, 20) {
		fmt.Println("Yetis hasn't started, check the log at", logFilePath)
	}
	fmt.Println("Yetis started successfully")
	return nil
}

func Info() {
	get, err := fetch.Get[server.InfoResponse]("/info")
	if err != nil {
		fmt.Println("Server hasn't responded", err)
	}
	fmt.Printf("Server: version=%s, deployments=%d\n", get.Version, get.NumberOfDeployments)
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

func IsServerRunning() bool {
	return common.IsPortOpen(server.YetisServerPort)
}

func ShutdownServer(timeout time.Duration) {
	err := stopYetis(timeout, syscall.SIGTERM, true)
	if err != nil {
		log.Fatalf("Failed to shut down yetis: %v", err)
	}
	fmt.Println("Yetis server and all the deployments were shut down.")
}

func stopYetis(timeout time.Duration, sig os.Signal, shouldKill bool) error {
	fmt.Println("Shutting down yetis server...")
	if !IsServerRunning() {
		return fmt.Errorf("could not stop Yetis server, server is not running.")
	}
	pid, err := common.GetPidByPort(server.YetisServerPort)
	if err != nil {
		return fmt.Errorf("could not stop Yetis server, failed to get Yetis pid: %s", err)
	}

	process, err := os.FindProcess(pid)
	if err != nil {
		return fmt.Errorf("couldn't find Yetis process (pid %d): %s\n", pid, err)
	}

	err = process.Signal(sig)
	if err != nil {
		return fmt.Errorf("failed to terminate server (pid %d): %s\n", pid, err)
	}
	after := time.After(timeout)
loop:
	for {
		select {
		case <-after:
			if !IsServerRunning() {
				break loop
			}
			if shouldKill {
				err = process.Kill()
				if err != nil {
					fmt.Printf("Failed to kill %d server rapidly: %s\n", pid, err)
				}
				if common.IsPortOpenRetry(server.YetisServerPort, 30*time.Millisecond, 20) {
					fmt.Println("Failed to kill Yetis server")
				} else {
					fmt.Println("Yetis server killed.")
				}
			}
			return context.DeadlineExceeded
		default:
			if IsServerRunning() {
				continue loop
			} else {
				break loop
			}
		}
	}
	return nil
}

func Upgrade(version string) error {
	serverClientVersionsWarning()

	oldYetConf, err := fetch.Get[server.ConfigResponse]("/config")
	if err != nil {
		return fmt.Errorf("error fetching Yetis server config: %v", err)
	}
	oldYetInfo, err := fetch.Get[server.InfoResponse]("/info")
	if err != nil {
		return fmt.Errorf("error fetching Yetis server info: %v", err)
	}
	if oldYetConf.IsDBinMemory() {
		fmt.Println("Yetis server is running in-memory database, the deployments will be shut down.")
		yes := unix.AskForConfirmation("Do you still want to proceed?")
		if !yes {
			os.Exit(0)
		}
	}

	if version == "" {
		version = "latest"
	}
	if TestType != "upgrade" {
		err := validateUpgradeVersion(version)
		if err != nil {
			return err
		}
	}

	exePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to find yetis executable path: %v", err)
	}
	realPath, err := filepath.EvalSymlinks(exePath)
	if err != nil {
		return fmt.Errorf("failed to resolve symlinks: %v", err)
	}
	expectPath := "/usr/local/bin/yetis"
	if realPath != expectPath {
		fmt.Printf("Path to executable Yetis file is not %s, will replace %s", expectPath, realPath)
	}

	tmpPath := realPath + "-upgrade-tmp"
	err = os.Rename(realPath, tmpPath)
	if err != nil {
		return fmt.Errorf("failed to move old Yetis executable: %s", err)
	}

	successfullyStarted := false
	defer func() {
		if successfullyStarted {
			err := os.Remove(tmpPath)
			if err != nil {
				fmt.Printf("Failed to remove old Yetis executable: %s", err)
			}
		} else {
			err := os.Rename(tmpPath, realPath)
			if err != nil {
				fmt.Printf("DATA CORRUPTION! Failed to return old Yetis executable: %s", err)
			}
		}
	}()

	url := fmt.Sprintf("https://github.com/glossd/yetis/releases/download/%s/yetis", version)
	if version == "latest" {
		url = "https://github.com/glossd/yetis/releases/latest/download/yetis"
	}

	if TestType == "upgrade" {
		url = "https://github.com/glossd/yetis/releases/download/v0.5.1/yetis"
	}

	err = downloadBinaryTo(url, realPath)
	if err != nil {
		return fmt.Errorf("failed to download new Yetis executable: %v", err)
	}

	if err := os.Chmod(realPath, 0755); err != nil {
		return fmt.Errorf("error setting permissions on Yetis executable: %v", err)
	}

	sig := syscall.SIGINT
	if oldYetConf.IsDBinMemory() {
		sig = syscall.SIGTERM
	}
	err = stopYetis(10*time.Second, sig, false)
	if err != nil {
		return fmt.Errorf("error stopping Yetis server: %v\n", err)
	}
	fmt.Println("Yetis server stopped...")

	err = StartBackground(oldYetConf.ConfigPath, oldYetInfo.Version, true)
	if err != nil {
		return fmt.Errorf("failed to restart Yetis server: %v", err)
	}
	if !common.IsPortOpenRetry(server.YetisServerPort, time.Millisecond, 3000) {
		return fmt.Errorf("server has not started on port %d", server.YetisServerPort)
	}
	fmt.Println("Yetis server was upgraded successfully.")
	successfullyStarted = true
	return nil
}

func downloadBinaryTo(url string, realPath string) error {
	resp, err := http.Get(url)
	if err != nil {
		return fmt.Errorf("error downloading Yetis file: %s\n", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("error downloading Yetis file, http status: %d\n", resp.StatusCode)
	}

	out, err := os.OpenFile(realPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("error create new Yetis executable: %v\n", err)
	}
	defer out.Close()

	if _, err := io.Copy(out, resp.Body); err != nil {
		return fmt.Errorf("error saving new Yetis executable: %v\n", err)
	}
	return nil
}

func validateUpgradeVersion(version string) error {
	// validate input
	serverInfo, err := fetch.Get[server.InfoResponse]("/info")
	if err != nil {
		return fmt.Errorf("failed to fetch yetis server version: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	latestVersion, err := common.FetchLatestVersion(ctx)
	if err != nil {
		log.Printf("could not find yetis latest version: %v", err)
	} else {
		if latestVersion == serverInfo.Version {
			return fmt.Errorf("Yetis server is already at latest version: %s\n", serverInfo.Version)
		}
	}

	if version != "latest" {
		compare, err := common.CompareVersion(version, serverInfo.Version)
		if err != nil {
			return fmt.Errorf("failed to compare yetis server version: %v", err)
		}
		if compare <= 0 {
			return fmt.Errorf("the target version %s is not greater than the server version %s", version, serverInfo.Version)
		}
	}
	return nil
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
