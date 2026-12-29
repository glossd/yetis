package common

import (
	"errors"
	"fmt"
	"github.com/tidwall/buntdb"
	"log"
	"reflect"
	"strings"
)

var ErrInsertDuplicate = errors.New("insert failed: duplicate key with upsert disabled")

type Entity interface {
	KeyString() string
	Marshal() (string, error)
	Unmarshal(data string) (Entity, error)
}

type Repository[E Entity] struct {
	db *buntdb.DB
	// prefix before each key for uniqueness.
	table string
}

func NewRepository[E Entity](db *buntdb.DB, table string) *Repository[E] {
	return &Repository[E]{db: db, table: table}
}

func (r *Repository[E]) Save(value E, upsert bool) error {
	if IsNil(value) {
		return fmt.Errorf("save to buntDB, value is nil")
	}
	valString, err := value.Marshal()
	if err != nil {
		return fmt.Errorf("marshal failed %s to save in buntDB: %w", r.table, err)
	}
	err = r.db.Update(func(tx *buntdb.Tx) error {
		if !upsert {
			_, err := tx.Get(r.tableKey(value.KeyString()))
			if err == nil {
				return ErrInsertDuplicate
			} else if !errors.Is(err, buntdb.ErrNotFound) {
				return err
			}
		}
		_, _, err := tx.Set(r.tableKey(value.KeyString()), valString, nil)
		return err
	})

	if err != nil {
		return err
	}

	return nil
}

func (r *Repository[E]) Delete(key string) error {
	return r.db.Update(func(tx *buntdb.Tx) error {
		_, err := tx.Delete(r.tableKey(key))
		return err
	})
}

func (r *Repository[E]) Get(key string) (E, error) {
	var e E
	err := r.db.View(func(tx *buntdb.Tx) error {
		data, err := tx.Get(r.tableKey(key))
		if err != nil {
			return err
		}
		e, err = r.unmarshal(data)
		if err != nil {
			return err
		}
		return nil
	})
	return e, err
}

func (r *Repository[E]) Update(key string, apply func(d E) E) error {
	err := r.db.Update(func(tx *buntdb.Tx) error {
		data, err := tx.Get(r.tableKey(key))
		if err != nil {
			return err
		}
		e, err := r.unmarshal(data)
		if err != nil {
			return err
		}
		e = apply(e)
		data, err = e.Marshal()
		if err != nil {
			return err
		}
		_, _, err = tx.Set(r.tableKey(key), data, nil)
		return err
	})
	if errors.Is(err, buntdb.ErrNotFound) {
		return fmt.Errorf("%s %s doesn't exist: %w", r.table, key, err)
	}
	return err
}

func (r *Repository[E]) Range(f func(key string, e E)) error {
	err := r.db.View(func(tx *buntdb.Tx) error {
		err := tx.Ascend("", func(key, value string) bool {
			if !strings.HasPrefix(key, r.table) {
				return true // continue iteration
			}
			dep, err := r.unmarshal(value)
			if err != nil {
				log.Printf("Failed to unmarshal %s from buntdb: %v ||| value=%s", r.table, err, value)
				return true // continue iteration
			}
			f(r.untableKey(key), dep)
			return true // continue iteration
		})
		return err
	})
	return err
}

func (r *Repository[E]) GetAll() ([]E, error) {
	var es []E
	err := r.Range(func(name string, e E) {
		es = append(es, e)
	})
	if err != nil {
		return nil, err
	}
	return es, nil
}

func (r *Repository[E]) Length() (int, error) {
	var num int
	r.db.View(func(tx *buntdb.Tx) error {
		var err error
		num, err = tx.Len()
		if err != nil {
			return err
		}
		return nil
	})
	return num, nil
}

func (r *Repository[E]) unmarshal(data string) (E, error) {
	var e E
	if IsNil(e) {
		return e, fmt.Errorf("unmarshal failed %s to nil", reflect.TypeFor[E]())
	}
	p, err := e.Unmarshal(data)
	if err != nil {
		return e, fmt.Errorf("failed to unmarshal %s from buntdb: %v", r.table, err)
	}
	if v, ok := p.(E); ok {
		e = v
	}
	return e, nil
}

func (r *Repository[E]) untableKey(key string) string {
	length := len(r.table) + 1 // plus :
	if len(key) <= length {
		return key
	}
	return key[length:]
}

func (r *Repository[E]) tableKey(key string) string {
	return fmt.Sprintf("%s:%s", r.table, key)
}

func (r *Repository[E]) GetDB() *buntdb.DB {
	return r.db
}

func IsNil[E any](value E) bool {
	v := reflect.ValueOf(value)
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return v.IsNil()
	}
	return false
}
