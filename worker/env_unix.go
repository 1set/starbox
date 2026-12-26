//go:build !windows

package worker

func defaultEnv() []string {
	return []string{}
}
