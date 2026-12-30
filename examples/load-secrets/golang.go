package load_secrets

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func loadSecrets() (map[string]string, error) {
	var fd uintptr = 3 // file descriptor 3
	pipeFile := os.NewFile(fd, "env_pipe")
	if pipeFile == nil {
		return nil, fmt.Errorf("invalid pipe file descriptor: %d", fd)
	}
	defer pipeFile.Close()

	raw, err := io.ReadAll(pipeFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read pipe: %s", err)
	}

	envMap := make(map[string]string)
	if err := json.Unmarshal(raw, &envMap); err != nil {
		return nil, fmt.Errorf("failed to decode JSON: %s", err)
	}

	return envMap, nil
}
