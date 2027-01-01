package server

import (
	"context"
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/common/unix"
	"github.com/glossd/yetis/server/secrets"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

// ports from 0-1023 are system or well-known ports.
// ports from 1024-49151 are user or registered.
// ports from 49152-65535 are called dynamic.

const YetisServerPort = 34711

var serverConfig = common.YetisConfig{}.WithDefaults()
var serverConfigPath = ""

func Run(configPath string) error {
	return RunFull(configPath, "")
}

func RunFull(configPath, oldVersion string) error {
	log.SetFlags(log.LstdFlags | log.Lmicroseconds) // adds time to the log

	if configPath != "" {
		var err error
		serverConfig, err = common.ReadServerConfig(configPath)
		if err != nil {
			log.Fatal("Failed to read server config", err)
		}
		serverConfigPath, err = unix.ToAbsPath(configPath)
		if err != nil {
			log.Println("Failed to get absolute path for config file", err)
			serverConfigPath = configPath
		}
	}

	var yetisDbFile string
	if serverConfig.Dbdir != "" {
		if err := unix.MkDirIfNotExists(serverConfig.Dbdir); err != nil {
			log.Fatalf("Server db directory %s: %s\n", serverConfig.Dbdir, err)
		}

		yetisDbFile = filepath.Join(serverConfig.Dbdir, common.YetisDbFileName)
	}

	closeDB := initDB(yetisDbFile)
	defer closeDB()

	if yetisDbFile != "" {
		err := reconcileDB(oldVersion)
		if err != nil {
			panic(fmt.Sprintf("failed to reconcile DB: %s", err))
		}
		deps, err := getAllDeployments()
		if err != nil {
			panic(fmt.Sprintf("failed to reconcile DB: could not get all deployments: %s", err))
		}
		for _, dep := range deps {
			startLivenessCheck(dep.key(), dep.Spec)
		}
	}

	mux := http.NewServeMux()

	fetch.SetHandlerConfig(fetch.HandlerConfig{
		ErrorHook: func(err error) {
			log.Println("fetch.Handler error", err)
		},
	})
	mux.HandleFunc("GET /info", fetch.ToHandlerFuncEmptyIn(Info))
	mux.HandleFunc("GET /config", fetch.ToHandlerFuncEmptyIn(Config))
	mux.HandleFunc("GET /liveness", fetch.ToHandlerFuncEmptyIn(ListLiveness))

	mux.HandleFunc("GET /deployments", fetch.ToHandlerFuncEmptyIn(ListDeployment))
	mux.HandleFunc("GET /deployments/{name}", fetch.ToHandlerFunc(GetDeployment))
	mux.HandleFunc("POST /deployments", fetch.ToHandlerFunc(NoSecrets_CreateOrRestartDeployment))

	if serverConfig.SecureSocketdir == "" {
		log.Fatalf("Secure socket directory not specified")
	}

	if err := unix.MkDirIfNotExists(serverConfig.SecureSocketdir); err != nil {
		log.Fatalf("Server socket directory %s: %s\n", serverConfig.SecureSocketdir, err)
	}
	// By default, the endpoints of secrets, and modifying deployments are accessible only to root user.
	socketFile := filepath.Join(serverConfig.SecureSocketdir, common.YetisSocketFileName)
	unixServer := startHttpServerOverUnixSocket(socketFile, func(mux *http.ServeMux) {
		mux.HandleFunc("POST /deployments", fetch.ToHandlerFunc(CreateOrRestartDeployment))
		mux.HandleFunc("DELETE /deployments/{name}", fetch.ToHandlerFuncEmptyOut(DeleteDeployment))
		mux.HandleFunc("PUT /deployments/{name}/restart", fetch.ToHandlerFuncEmptyOut(RestartDeployment))
		secrets.ApplyHandlers(mux)
	})

	runWithGracefulShutDown(mux, unixServer)
	return nil
}

var quit = make(chan os.Signal)
var finished = make(chan bool, 1)

// https://github.com/gin-gonic/examples/blob/master/graceful-shutdown/graceful-shutdown/server.go
func runWithGracefulShutDown(r *http.ServeMux, unixServer *http.Server) {
	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", YetisServerPort),
		Handler: r,
	}

	go func() {
		log.Printf("Starting server %s on port %d\n", common.YetisVersion, YetisServerPort)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed to listen: %s\n", err)
		}
	}()

	signal.Ignore(syscall.SIGHUP)
	// kill (no param) default send syscall.SIGTERM
	// kill -2 syscall.SIGINT shuts down only the server
	// kill -15 syscall.SIGTERM shuts down the server and all the deployments
	// kill -9 syscall.SIGKILL can't be caught, so don't need to add it
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	log.Printf("Shutting down Yetis server %s...\n", common.YetisVersion)

	if sig == syscall.SIGTERM {
		deleteDeploymentsGracefully()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := unixServer.Shutdown(ctx); err != nil {
		log.Fatalf("Unix server force shutdown: %s", err)
	}
	ctx, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server force shutdown: %s", err)
	}

	log.Println("Yetis server exiting")
	finished <- true
}

func Stop() {
	quit <- syscall.SIGTERM
	<-finished
}

func StopServerOnly() {
	quit <- syscall.SIGINT
	<-finished
}

func deleteDeploymentsGracefully() {
	deployments, err := getAllDeployments()
	if err != nil {
		log.Printf("Error getting all deployments during graceful shutdown: %s\n", err)
	}

	for _, d := range deployments {
		func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := DeleteDeployment(fetch.Request[fetch.Empty]{
				Context:    ctx,
				PathValues: map[string]string{"name": d.key().String()},
			})
			if err == nil {
				log.Println("Deleted deployment", d.Spec.Name)
			} else {
				log.Printf("Failed to delete %s deployment: %s\n", d.Spec.Name, err)
			}
		}()
	}
	if err != nil {
		log.Fatalf("Failed to delete all deployments gracefully: %s", err)
	}
}

type InfoResponse struct {
	Version             string
	NumberOfDeployments int
}

func Info() (*InfoResponse, error) {
	return &InfoResponse{
		Version:             common.YetisVersion,
		NumberOfDeployments: deploymentsNum(),
	}, nil
}

type ConfigResponse struct {
	ConfigPath string
	common.YetisConfig
}

func Config() (*ConfigResponse, error) {
	var copyServerConfig common.YetisConfig
	copyServerConfig = serverConfig
	copyServerConfig.Alerting.Mail = common.Mail{}
	return &ConfigResponse{
		ConfigPath:  serverConfigPath,
		YetisConfig: copyServerConfig,
	}, nil
}
