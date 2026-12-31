package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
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

	fmt.Println(envVars)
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

	raw, err := io.ReadAll(pipeFile)
	if err != nil {
		log.Fatal("failed to read pipe:", err)
	}

	envMap := make(map[string]string)
	if err := json.Unmarshal(raw, &envMap); err != nil {
		log.Fatal("failed to decode JSON:", err)
	}

	return envMap, nil
}
