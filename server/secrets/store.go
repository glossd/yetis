package secrets

import (
	"encoding/json"
	"github.com/glossd/yetis/common"
	"github.com/tidwall/buntdb"
	"time"
)

var repo *common.Repository[Secret]

func InitDB(con *buntdb.DB) {
	repo = common.NewRepository[Secret](con, "secret")
}

type Secret struct {
	Spec      common.SecretSpec
	UpdatedAt time.Time
	CreatedAt time.Time
}

func (s Secret) KeyString() string {
	return s.Spec.Name
}

func (s Secret) Marshal() (string, error) {
	v, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return string(v), nil
}

func (s Secret) Unmarshal(data string) (common.Entity, error) {
	var e Secret
	err := json.Unmarshal([]byte(data), &e)
	if err != nil {
		return Secret{}, err
	}
	return e, nil
}
