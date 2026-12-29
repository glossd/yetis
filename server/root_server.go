package server

import (
	"log"
	"net"
	"net/http"
	"os"
)

func startHttpServerOverUnixSocket(socketPath string, applyHandlers func(*http.ServeMux)) {
	// Remove any leftover socket file from a previous run so bind doesn't fail.
	if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
		log.Fatalf("Starting HTTP server over unix socket failed: remove socket failed: %s\n", err)
	}

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		log.Fatalf("Starting HTTP server over unix socket failed: listen error: %s\n", err)
	}
	defer listener.Close()

	mux := http.NewServeMux()
	applyHandlers(mux)
	server := &http.Server{
		Handler: mux,
	}

	log.Printf("secondary HTTP server is listening on socket: %s", socketPath)
	if err := server.Serve(listener); err != nil {
		log.Fatalf("Error starting HTTP server over unix socket: %s\n", err)
	}
}
