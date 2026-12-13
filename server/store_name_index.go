package server

import (
	"slices"
	"sync"
)

// since buntDB does not support secondary indexes, this will hold references to DeploymentKeys by deployment names
// concurrent reads are supported by built-in map
var indexDeploymentName = make(map[string][]deploymentKey)
var indexLock sync.RWMutex

func addKeyToNameIndex(key deploymentKey) {
	indexLock.Lock()
	defer indexLock.Unlock()
	indexDeploymentName[key.name] = append(indexDeploymentName[key.name], key)
}

func removeKeyFromNameIndex(key deploymentKey) {
	indexLock.Lock()
	defer indexLock.Unlock()
	keys, ok := indexDeploymentName[key.name]
	if !ok {
		return
	}
	indexDeploymentName[key.name] = slices.DeleteFunc(keys, func(v deploymentKey) bool {
		return v == key
	})
}

func getKeysByDeploymentName(name string) []deploymentKey {
	indexLock.RLock()
	defer indexLock.RUnlock()
	return slices.Clone(indexDeploymentName[name])
}
