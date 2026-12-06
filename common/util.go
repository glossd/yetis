package common

import "os"

func IsRoot() bool {
	return os.Getuid() == 0
}

func Truncate(s string, maxChars int, suffix string) string {
	if maxChars <= 0 {
		return ""
	}

	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}

	return string(runes[:maxChars]) + suffix
}
