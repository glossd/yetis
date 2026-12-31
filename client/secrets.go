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
	"sigs.k8s.io/yaml"
)

func ListSecrets() {
	serverClientVersionsWarning()
	list, err := fetch.Get[[]secrets.SecretListInfo]("/secrets", fetch.Config{Client: MustSocketClient()})
	if err != nil {
		log.Fatalf("Error fetching secrets: %v", err)
	}
	for _, info := range list {
		fmt.Println(info.Name)
	}
}

func UpsertSecret(name string, access []string, envs []common.EnvVar) error {
	if len(envs) == 0 {
		log.Fatalf("No environment variables found for secret '%s'", name)
	}
	res, err := fetch.Put[secrets.UpsertSecretResponse]("/secrets", common.SecretSpec{
		Name:   name,
		Access: access,
		Env:    envs,
	}, fetch.Config{Client: MustSocketClient()})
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

func DescribeSecret(name string) {
	serverClientVersionsWarning()
	res, err := fetch.Get[[]byte]("/secrets/"+name, fetch.Config{Client: MustSocketClient()})
	if err != nil {
		log.Fatal(err)
	} else {
		fmt.Println(prettifyJSON(res))
	}
}

type EditSecretStruct struct {
	Spec common.SecretSpec
}

func EditSecret(name string) {
	secret, err := fetch.Get[secrets.Secret]("/secrets/"+name, fetch.Config{Client: MustSocketClient()})
	if err != nil {
		log.Fatal(err)
	}

	editS := EditSecretStruct{Spec: secret.Spec}
	yml, err := yaml.Marshal(editS)
	if err != nil {
		log.Fatal(err)
	}
	update := OpenInDefaultEditor(string(yml))
	var s EditSecretStruct
	err = yaml.Unmarshal([]byte(update), &s)
	if err != nil {
		log.Fatal(err)
	}
	err = UpsertSecret(s.Spec.Name, s.Spec.Access, s.Spec.Env)
	if err != nil {
		log.Fatal(err)
	}
}

func DeleteSecret(name string) error {
	serverClientVersionsWarning()
	_, err := fetch.Delete[fetch.Empty]("/secrets/"+name, fetch.Config{Client: MustSocketClient()})
	if err != nil {
		log.Fatal(err)
	} else {
		fmt.Printf("Successfully deleted '%s' secret\n", name)
	}
	return err
}

// MustSocketClient will set the transport layer over the secured unix socket.
func MustSocketClient() *http.Client {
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
