package secrets

import (
	"fmt"
	"github.com/glossd/yetis/common"
	"github.com/tidwall/buntdb"
	"time"
)

var db *buntdb.DB

func InitDB(con *buntdb.DB) {
	db = con
}

type Secret struct {
	Spec      common.SecretSpec
	UpdatedAt time.Time
	CreatedAt time.Time
}

func secretsTable(name string) string {
	return fmt.Sprintf("secret:%s", name)
}
