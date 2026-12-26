//go:build windows

package worker

import (
	"os"
	"sync"
	"syscall"
	"time"
)

var procCancelIoEx = syscall.NewLazyDLL("kernel32.dll").NewProc("CancelIoEx")

func defaultEnv() []string {
	return []string{"SystemRoot=" + os.Getenv("SystemRoot")}
}

// pipeFile wraps an anonymous pipe endpoint so close() cannot deadlock on
// Windows when a concurrent goroutine enters synchronous ReadFile/WriteFile
// just after internal/poll.(*FD).Close issues its single CancelIoEx. Holding a
// private, non-inheritable duplicate of the same kernel FILE_OBJECT lets us
// re-issue CancelIoEx safely while File.Close waits without risking a recycled
// handle.
type pipeFile struct {
	mu     sync.Mutex
	file   *os.File
	dup    syscall.Handle
	closed bool
}

func trackPipe(f *os.File) *pipeFile {
	p := &pipeFile{file: f, dup: syscall.InvalidHandle}
	if proc, err := syscall.GetCurrentProcess(); err == nil {
		var dup syscall.Handle
		if syscall.DuplicateHandle(proc, syscall.Handle(f.Fd()), proc, &dup, 0, false, syscall.DUPLICATE_SAME_ACCESS) == nil {
			p.dup = dup
		}
	}
	return p
}

func (p *pipeFile) close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	dup := p.dup
	p.dup = syscall.InvalidHandle
	p.mu.Unlock()

	if dup == syscall.InvalidHandle {
		_ = p.file.Close()
		return
	}
	defer syscall.CloseHandle(dup)

	closed := make(chan struct{})
	go func() {
		_ = p.file.Close()
		close(closed)
	}()

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		_, _, _ = procCancelIoEx.Call(uintptr(dup), 0)
		select {
		case <-closed:
			return
		case <-ticker.C:
		}
	}
}
