//go:build !unix && !windows

package filelock

import "os"

// Platforms without flock or LockFileEx get no cross-process exclusion:
// concurrent callers may each log in, as they did before this lock existed.
func tryLock(f *os.File) error { return nil }

func unlock(f *os.File) error { return nil }
