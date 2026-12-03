package ingest

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

// ErrLocked means another process is already ingesting the same database.
var ErrLocked = errors.New("another ingestion is already running")

// Lock keeps a CLI ingest and a startup ingest from running at the same time.
type Lock struct {
	file *os.File
}

// AcquireLock takes an advisory lock next to the database file. In-memory
// databases are not locked.
func AcquireLock(dbPath string) (*Lock, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" || dbPath == ":memory:" {
		return &Lock{}, nil
	}
	file, err := os.OpenFile(dbPath+".ingest.lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("cannot open ingest lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("cannot lock ingestion: %w", err)
	}
	return &Lock{file: file}, nil
}

// Release unlocks and closes the lock file.
func (l *Lock) Release() {
	if l == nil || l.file == nil {
		return
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	_ = l.file.Close()
	l.file = nil
}
