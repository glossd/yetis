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

func PreviousLogPath(logPath string, isRollingUpdate bool) (string, bool) {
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

	// Delete after solving https://github.com/glossd/yetis/issues/63

	if !isRollingUpdate {
		return logPath, false
	}

	// RollingUpdate: the file is "<deployment>-<logCounter>.log" and the
	// deployment name itself ends in "-<generation>", e.g.
	// "deployment-1-0.log" is generation 1, log counter 0. The previous
	// log is the last log of generation 0 ("deployment"), whose counter
	// can't be derived from the name alone (liveness restarts increment
	// it: "deployment-2.log"), so look it up in the log directory when
	// possible and fall back to counter 0 of the previous generation.
	depName := logFileName[:lastDash]
	genDash := strings.LastIndex(depName, "-")
	if genDash == -1 {
		return logPath, false
	}
	gen, err := strconv.Atoi(depName[genDash+1:])
	if err != nil || gen == 0 {
		return logPath, false
	}
	prefix := depName[:genDash]
	prevDepName := prefix + "-" + strconv.Itoa(gen-1)
	entries, err := os.ReadDir(logDir)
	if err == nil {
		if gen > 1 {
			if highest := highestLogCounter(entries, prevDepName); highest >= 0 {
				return filepath.Join(logDir, prevDepName+"-"+strconv.Itoa(highest)+".log"), true
			}
			return filepath.Join(logDir, prevDepName+"-0.log"), true
		}
		// Generation 1: the previous deployment is either the root name
		// ("deployment-1" -> "deployment", logs "deployment-<n>.log") or,
		// if the root itself ended in "-0", its name with the generation
		// decremented ("app-1" -> "app-0", logs "app-0-<n>.log").
		if highest := highestLogCounter(entries, prevDepName); highest >= 0 {
			return filepath.Join(logDir, prevDepName+"-"+strconv.Itoa(highest)+".log"), true
		}
		if highest := highestLogCounter(entries, prefix); highest >= 0 {
			return filepath.Join(logDir, prefix+"-"+strconv.Itoa(highest)+".log"), true
		}
	}
	return filepath.Join(logDir, prefix+"-0.log"), true
}
