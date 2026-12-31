package main

import (
	"fmt"
	"github.com/glossd/yetis/client"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/server"
	"log"
	"os"
	"strconv"
	"strings"
	"time"
)

func main() {
	args := os.Args
	if len(args) < 2 {
		printHelp()
		return
	}

	var serverless = map[string]bool{
		"start": true,
		"run":   true,
		"help":  true,
	}
	if !serverless[args[1]] {
		if !client.IsServerRunning() {
			fmt.Println("Yetis server isn't running")
			return
		}
	}

	switch args[1] {
	case "version":
		fallthrough
	case "info":
		client.Info()
		fmt.Printf("Client: version=%s\n", common.YetisVersion)
	case "run":
		// starts Yetis server in the foreground, internal command used from the start command.
		var path, oldVersion string

		for i := 2; i < len(args); i++ {
			switch {
			case args[i] == "-f" && i+1 < len(args):
				i++ // consume the filename
				path = args[i]
			case (args[i] == "-o") && i+1 < len(args):
				i++ // consume the old version
				oldVersion = args[i]
			default:
				printFlags("run",
					Flag{Def: "-f FILENAME", Des: "path to the yetis config"},
					Flag{Def: "-o OLDVERSION", Des: "version of yetis running before the upgrade, triggers DB migrations on startup"},
				)
				return
			}
		}

		if err := server.RunFull(path, oldVersion); err != nil {
			log.Fatalf("Yetis server failed: %v", err)
		}
	case "start":
		var path string
		var yes bool

		for i := 2; i < len(args); i++ {
			switch {
			case args[i] == "-y":
				yes = true
			case args[i] == "-f" && i+1 < len(args):
				i++ // consume the filename
				path = args[i]
			default:
				printFlags("start",
					Flag{Def: "-f FILENAME", Des: "path to the yetis config"},
					Flag{Def: "-y", Des: "assume yes"},
				)
				return
			}
		}

		err := client.StartBackground(path, "", yes)
		if err != nil {
			log.Fatalf("Yetis start failed: %v", err)
		}
	case "shutdown":
		if len(args) == 2 {
			client.ShutdownServer(5 * time.Minute)
			return
		}
		secondsStr := args[2]
		seconds, err := strconv.Atoi(secondsStr)
		if err != nil {
			fmt.Println("second argument should be the timeout in seconds")
		}
		client.ShutdownServer(time.Duration(seconds) * time.Second)
	case "upgrade":
		if len(args) == 2 {
			err := client.Upgrade("")
			if err != nil {
				log.Fatalf("Upgrade failed: %s", err)
			}
			return
		}

		if len(args) != 4 || args[2] != "-v" {
			printFlags("start", Flag{Def: "-v VERSION", Des: "version of yetis to upgrade to, e.g. v0.4.4"})
			return
		}

		err := client.Upgrade(args[3])
		if err != nil {
			log.Fatalf("Upgrade failed: %s", err)
		}
	case "get": // deprecated.
		fallthrough
	case "list": // is back in business
		if len(args) == 2 {
			client.GetDeployments()
			return
		}
		if args[2] == "-w" {
			client.WatchGetDeployments()
		} else {
			printHelp()
		}
	case "logs":
		if len(os.Args) < 3 {
			needName()
			return
		}

		switch os.Args[2] {
		case "-p":
			if len(os.Args) < 4 {
				needName()
				return
			}
			client.Logs(os.Args[3], false, true)
		case "-f":
			if len(os.Args) < 4 {
				needName()
				return
			}
			client.Logs(os.Args[3], true, false)
		default:
			client.Logs(os.Args[2], false, false)
		}
	case "describe":
		if len(os.Args) < 3 {
			needName()
			return
		}
		client.DescribeDeployment(os.Args[2])
	case "delete":
		if len(os.Args) < 3 {
			needName()
			return
		}
		client.DeleteDeployment(os.Args[2])
	case "apply":
		if len(os.Args) < 4 || os.Args[2] != "-f" {
			fmt.Println("expected command 'apply -f /path/to/config.yaml'")
			return
		}

		path := os.Args[3]
		errs := client.Apply(path)
		if len(errs) > 0 {
			for _, err := range errs {
				fmt.Println(err.Error())
			}
			os.Exit(1)
		}
	case "restart":
		if len(os.Args) < 3 {
			needName()
			return
		}

		client.Restart(os.Args[2])
	case "liveness":
		client.ListLiveness()
	case "secrets":
		fallthrough
	case "secret":
		applySecretCommands(os.Args[2:])
	case "help":
		printHelp()
	default:
		fmt.Printf("%s is not a valid command\n", args[1])
		printHelp()
	}
}

type Flag struct {
	// Definition e.g. -f FILENAME
	Def string
	// Description e.g. path to the config
	Des string
}

func printFlags(cmd string, flags ...Flag) {
	fmt.Printf("The flags for %s command are:\n", cmd)
	for _, f := range flags {
		fmt.Println("	" + f.Def + "    " + f.Des)
	}
}

func needName() {
	fmt.Println("provide the name of the deployment")
}

func printHelp() {
	fmt.Printf(`The commands are:
Server Commands:
	start [-f FILENAME]     start Yetis server
	shutdown                terminate Yetis server
	upgrade [-v VERSION]    upgrade Yetis server keeping the deployments running. VERSION defaults to latest.
	info                    print server status
Resources Commands:
	apply -f FILENAME       apply a process configuration from yaml file, creates new or restarts existing ones.
	list [-w]               print the list the deployments
	logs [-f | -p] NAME     print the logs of the selected deployment, -f follow, -p previous 
	describe NAME           print a detailed description of the selected deployment
	delete NAME             delete and terminate the selected deployment
	restart NAME            restart the selected deployment according to its strategy type 
	help                    print the list of the commands
	secret help             list the available commands to manage secrets
`)
}

func applySecretCommands(args []string) {
	if len(args) == 0 {
		printSecretsHelp()
		return
	}

	switch args[0] {
	case "list":
		client.ListSecrets()
	case "create":
		createSecretCommand(args[1:])
	case "edit":
		editSecretCommand(args[1:])
	case "delete":
		deleteSecretCommand(args[1:])
	case "describe":
		describeSecretCommand(args[1:])
	case "help":
		fallthrough
	default:
		printSecretsHelp()
	}
}

func createSecretCommand(args []string) {
	if len(args) < 1 {
		fmt.Println("expected command 'create NAME -e KEY=VALUE [-e KEY=VALUE ...] [-a deployment-name ...]'")
		printSecretsHelp()
		return
	}
	name, access, envs := parseSecretCreateArgs(args)
	if name == "" {
		fmt.Println("missing secret name for create command")
		printSecretsHelp()
		return
	}
	if err := client.UpsertSecret(name, access, envs); err != nil {
		log.Fatal(err)
	}
}

// ParseSecretCreateArgs parses -e KEY=VALUE and -a ACCESS flags for secret create.
func parseSecretCreateArgs(args []string) (name string, access []string, envs []common.EnvVar) {
	var i int
	for i = 0; i < len(args); i++ {
		switch args[i] {
		case "-e":
			if i+1 < len(args) {
				parts := strings.SplitN(args[i+1], "=", 2)
				if len(parts) == 2 {
					envs = append(envs, common.EnvVar{Name: parts[0], Value: parts[1]})
				}
				i++
			}
		case "-a":
			if i+1 < len(args) {
				access = append(access, args[i+1])
				i++
			}
		default:
			name = args[i]
			break
		}
	}
	return
}

func editSecretCommand(args []string) {
	if len(args) < 1 {
		fmt.Println("expected command 'edit NAME'")
		printSecretsHelp()
		return
	}
	name := args[0]
	client.EditSecret(name)
}

func deleteSecretCommand(args []string) {
	if len(args) < 1 {
		fmt.Println("expected command 'delete NAME'")
		printSecretsHelp()
		return
	}
	name := args[0]
	client.DeleteSecret(name)
}

func describeSecretCommand(args []string) {
	if len(args) < 1 {
		fmt.Println("expected command 'describe NAME'")
		printSecretsHelp()
		return
	}
	name := args[0]
	client.DescribeSecret(name)
}

func printSecretsHelp() {
	fmt.Printf(`The commands to manage secrets are:
	secret create NAME -e USER=admin   repeat -e to add multiple envs, repeat -a to restrict access
	secret edit NAME                   edit the secrets in the terminal
	secret delete NAME                 delete the secret by its name
	secret describe NAME               print the data contained in the selected secret
	secret list                        print the list of all secrets 
	secret help                        list the available commands to manage secrets  
`)
}
