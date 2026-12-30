package secrets

import (
	"fmt"
	"github.com/glossd/fetch"
	"github.com/glossd/yetis/common"
	"net/http"
	"time"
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
	var res []SecretListInfo
	err := repo.Range(func(key string, e Secret) {
		res = append(res, SecretListInfo{Name: e.Spec.Name})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

func GetSecret(r fetch.Request[fetch.Empty]) (*Secret, error) {
	name := r.PathValues["name"]
	if name == "" {
		return nil, fmt.Errorf("name can't be empty")
	}
	s, err := repo.Get(name)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func DeleteSecret(r fetch.Request[fetch.Empty]) error {
	name := r.PathValues["name"]
	if name == "" {
		return fmt.Errorf(`name can't be empty`)
	}
	return repo.Delete(name)
}

type UpsertSecretResponse struct {
	Existed bool
}

func UpsertSecret(s common.SecretSpec) (*UpsertSecretResponse, error) {
	// todo race condition
	var existed bool
	old, err := repo.Get(s.Name)
	if err == nil {
		existed = true
	}
	err = s.Validate()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	createdAt := now
	if existed {
		createdAt = old.CreatedAt
	}
	err = repo.Save(Secret{
		Spec:      s,
		UpdatedAt: now,
		CreatedAt: createdAt,
	}, true)
	if err != nil {
		return nil, err
	}
	return &UpsertSecretResponse{Existed: existed}, nil
}
