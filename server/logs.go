package server

import (
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func getLogCounter(name, logDir string) int {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		log.Printf("Couldn't read logdir: %s\n", err)
		return -1
	}
	return highestLogCounter(entries, name)
}

func highestLogCounter(entries []os.DirEntry, name string) int {
	var highest = -1
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), name+"-") && strings.HasSuffix(entry.Name(), ".log") {
			numStr := entry.Name()[(len(name) + 1):(len(entry.Name()) - 4)]
			num, err := strconv.Atoi(numStr)
			if err == nil {
				highest = max(num, highest)
			}
		}
	}
	return highest
}

func PreviousLogPath(logPath string) (string, bool) {
	logDir := filepath.Dir(logPath)
	logFileName := filepath.Base(logPath)

	lastDash := strings.LastIndex(logFileName, "-")
	if lastDash == -1 {
		return logPath, false
	}

	counterStr := logFileName[lastDash+1:]
	if len(counterStr) <= 4 { // at least ".log" suffix
		return logPath, false
	}
	counterStr = counterStr[:len(counterStr)-4] // strip ".log"
	counter, err := strconv.Atoi(counterStr)
	if err != nil {
		return logPath, false
	}
	if counter > 0 {
		prevFileName := logFileName[:lastDash+1] + strconv.Itoa(counter-1) + ".log"
		return filepath.Join(logDir, prevFileName), true
	}

	return logPath, false
}
