package secrets

import (
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"net/http"
)

func ApplyHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /secrets", fetch.ToHandlerFuncEmptyIn(ListSecrets))
	mux.HandleFunc("GET /secrets/{name}", fetch.ToHandlerFunc(GetSecret))
	mux.HandleFunc("PUT /secrets", fetch.ToHandlerFunc(UpsertSecret))
	mux.HandleFunc("DELETE /secrets/{name}", fetch.ToHandlerFuncEmptyOut(DeleteSecret))
}

type SecretListInfo struct {
	Name string
}

func ListSecrets() ([]SecretListInfo, error) {
	panic("not implemented")
}

type SecretFullInfo struct {
	Name string
}

func GetSecret(r fetch.Request[fetch.Empty]) (*SecretFullInfo, error) {
	name := r.PathValues["name"]
	if name == "" {
		return nil, fmt.Errorf("name can't be empty")
	}
	panic("not implemented")
}

func DeleteSecret(r fetch.Request[fetch.Empty]) error {
	name := r.PathValues["name"]
	if name == "" {
		return fmt.Errorf(`name can't be empty`)
	}
	panic("not implemented")
}

type UpsertSecretResponse struct {
	Existed bool
}

func UpsertSecret(r common.SecretSpec) (UpsertSecretResponse, error) {
	panic("not implemented")
}
