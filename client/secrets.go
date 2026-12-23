package client

import (
	"context"
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"github.com/glossd/yetis/server"
	"github.com/glossd/yetis/server/secrets"
	"log"
	"net"
	"net/http"
	"path/filepath"
)

func ListSecrets() {
	serverClientVersionsWarning()
	list, err := fetch.Get[[]secrets.SecretListInfo]("/secrets", fetch.Config{Client: mustGetClient()})
	if err != nil {
		log.Fatalf("Error fetching secrets: %v", err)
	}
	for _, info := range list {
		fmt.Println(info.Name)
	}
}

func UpsertSecret(name string, access []string, envs []common.EnvVar) error {
	res, err := fetch.Put[secrets.UpsertSecretResponse]("/secrets", common.SecretSpec{
		Name:   name,
		Access: access,
		Env:    envs,
	}, fetch.Config{Client: mustGetClient()})
	if err != nil {
		return fmt.Errorf("error creating secret: %v", err)
	}
	if res.Existed {
		fmt.Printf("Secret %s updated\n", name)
	} else {
		fmt.Printf("Secret %s created\n", name)
	}
	return nil
}

// will set the transport layer over the secured unix socket.
func mustGetClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return net.Dial("unix", mustGetSocketPath())
			},
		},
	}
}

func mustGetSocketPath() string {
	yetConf, err := fetch.Get[server.ConfigResponse]("/config")
	if err != nil {
		log.Fatalf("error fetching Yetis server config: %v\n", err)
	}
	return filepath.Join(yetConf.SecureSocketdir, common.YetisSocketFileName)
}
