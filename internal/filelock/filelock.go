// Package filelock provides an exclusive advisory lock on a file, shared
// between processes, used to serialise SSO logins and token refreshes.
package filelock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// pollInterval is how often a waiting caller retries a held lock.
const pollInterval = 50 * time.Millisecond

// errWouldBlock is returned by tryLock when another holder owns the lock.
var errWouldBlock = errors.New("lock is held by another process")

// Lock blocks until it holds an exclusive lock on path, or ctx is done.
// The file and its parent directory are created when missing. onWait, when
// not nil, is called once if the lock is not free on the first attempt.
// The returned function releases the lock.
func Lock(ctx context.Context, path string, onWait func()) (func() error, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}

	waited := false
	for {
		err := tryLock(f)
		if err == nil {
			return func() error {
				uerr := unlock(f)
				cerr := f.Close()
				return errors.Join(uerr, cerr)
			}, nil
		}
		if !errors.Is(err, errWouldBlock) {
			_ = f.Close()
			return nil, err
		}
		if !waited && onWait != nil {
			onWait()
		}
		waited = true

		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}
