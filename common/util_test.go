package common

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestGetFreePort(t *testing.T) {
	p, err := GetFreePort()
	assert(t, err, nil)
	if p == 0 {
		t.Errorf("port 0")
	}
}

func TestIsPortOpen(t *testing.T) {
	port := MustGetFreePort()
	s := http.Server{Addr: ":" + strconv.Itoa(port)}
	go s.ListenAndServe()
	defer s.Shutdown(context.Background())
	time.Sleep(time.Millisecond)
	if !IsPortOpen(port) {
		t.Errorf("port should be open")
	}

	if IsPortOpen(34567) { // some random port, there is a possibility it's open
		t.Errorf("port shouldn't be open")
	}
}

func TestGetPidByPort(t *testing.T) {
	port := MustGetFreePort()
	s := http.Server{Addr: ":" + strconv.Itoa(port)}
	go s.ListenAndServe()
	defer s.Shutdown(context.Background())
	time.Sleep(10 * time.Millisecond)

	pid, err := GetPidByPort(port)
	if err != nil {
		t.Errorf("port is closed: %s", err)
	}
	if pid == 0 {
		t.Errorf("pid is 0")
	}

	_, err = GetPidByPort(34567)
	if err == nil {
		t.Errorf("port should be closed")
	}
}
