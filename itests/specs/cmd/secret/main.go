package main

import (
	"bufio"
	"fmt"
	"net/http"
	"os"
	"strings"
)

func main() {
	http.HandleFunc("/hello", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte(`OK`))
	})
	// FD 3 corresponds to cmd.ExtraFiles[0]
	envVars, err := readEnvMapFromPipeFD()
	if err != nil {
		panic(err)
	}

	port := envVars["SECRET_PORT"]

	if port == "" {
		panic("SECRET_PORT is not specified")
	}
	http.ListenAndServe(":"+port, nil)
}

func readEnvMapFromPipeFD() (map[string]string, error) {
	var fd uintptr = 3 // FD 3 corresponds to cmd.ExtraFiles[0]
	pipeFile := os.NewFile(fd, "env_pipe")
	if pipeFile == nil {
		return nil, fmt.Errorf("invalid pipe file descriptor: %d", fd)
	}
	defer pipeFile.Close()

	envMap := make(map[string]string)
	scanner := bufio.NewScanner(pipeFile)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, val, found := strings.Cut(line, "=")
		if !found {
			continue
		}

		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)

		envMap[key] = val
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return envMap, nil
}
