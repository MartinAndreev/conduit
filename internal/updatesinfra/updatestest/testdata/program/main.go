// This program stands for both programs of Conduit in the tests of updates.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var (
	version = "0.0.0"
	broken  = ""
)

func main() {
	if len(os.Args) < 2 {
		return
	}
	switch os.Args[1] {
	case "--version":
		fmt.Println("conduit " + version)
	case "daemon":
		dataDir := os.Args[2]
		if broken != "" {
			// Like a version that converts the data and then fails.
			_ = os.WriteFile(filepath.Join(dataDir, "conduit.db"), []byte("converted"), 0o600)
			_ = os.WriteFile(filepath.Join(dataDir, "conduit.db-wal"), []byte("new"), 0o600)
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(dataDir, "running-version"), []byte(version), 0o600); err != nil {
			os.Exit(1)
		}
		for range 600 {
			if _, err := os.Stat(filepath.Join(dataDir, "stop")); err == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}
