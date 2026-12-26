//go:build !windows

package worker

import "os"

func defaultEnv() []string {
	return []string{}
}

type pipeFile struct {
	file *os.File
}

func trackPipe(f *os.File) *pipeFile {
	return &pipeFile{file: f}
}

func (p *pipeFile) close() {
	_ = p.file.Close()
}
