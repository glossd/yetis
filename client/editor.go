package client

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// ALL AI

func editStringInEditor(initialContent string) (string, error) {
	// 1. Create a temporary file
	tmpFile, err := os.CreateTemp("", "edit-*.txt")
	if err != nil {
		return "", fmt.Errorf("failed to create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath) // Clean up the file afterward

	// 2. Write the initial string and close the file so the editor can access it
	if _, err := tmpFile.WriteString(initialContent); err != nil {
		tmpFile.Close()
		return "", fmt.Errorf("failed to write to temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("failed to close temp file: %w", err)
	}

	// 3. Determine the default editor
	editor := getDefaultEditor()

	// Split editor string in case it includes flags (e.g., "code --wait" or "vim -u NONE")
	parts := strings.Fields(editor)
	args := append(parts[1:], tmpPath)

	// 4. Run the editor attached to the terminal's Stdin, Stdout, and Stderr
	cmd := exec.Command(parts[0], args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("editor exited with error: %w", err)
	}

	// 5. Read the updated content back from the temp file
	updatedBytes, err := os.ReadFile(tmpPath)
	if err != nil {
		return "", fmt.Errorf("failed to read updated temp file: %w", err)
	}

	return string(updatedBytes), nil
}

func getDefaultEditor() string {
	// Check standard environment variables first
	if editor := os.Getenv("VISUAL"); editor != "" {
		return editor
	}
	if editor := os.Getenv("EDITOR"); editor != "" {
		return editor
	}

	// Fallback defaults by OS
	if runtime.GOOS == "windows" {
		return "notepad"
	}
	return "vi" // Universal fallback for Linux/macOS
}

func OpenInDefaultEditor(original string) string {
	updated, err := editStringInEditor(original)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	return updated
}
