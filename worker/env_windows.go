//go:build windows

package worker

import "os"

func defaultEnv() []string {
	return []string{"SystemRoot=" + os.Getenv("SystemRoot")}
}
