package filelock

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// holdAndLog takes the lock, writes a start and an end line around a short
// critical section, then releases it. Overlapping holders would interleave
// their lines.
func holdAndLog(lockPath, logPath, id string) error {
	unlock, err := Lock(context.Background(), lockPath, nil)
	if err != nil {
		return err
	}
	defer func() { _ = unlock() }()

	appendLine := func(s string) error {
		f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = fmt.Fprintln(f, s)
		return err
	}
	if err := appendLine("start " + id); err != nil {
		return err
	}
	time.Sleep(30 * time.Millisecond)
	return appendLine("end " + id)
}

func assertNoOverlap(t *testing.T, logPath string, want int) {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2*want {
		t.Fatalf("got %d log lines, want %d:\n%s", len(lines), 2*want, b)
	}
	for i := 0; i < len(lines); i += 2 {
		start, end := lines[i], lines[i+1]
		if !strings.HasPrefix(start, "start ") || end != "end "+strings.TrimPrefix(start, "start ") {
			t.Fatalf("critical sections overlap at line %d:\n%s", i, b)
		}
	}
}

func TestLockExcludesGoroutines(t *testing.T) {
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "locks", "x.lock")
	logPath := filepath.Join(dir, "log")

	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- holdAndLog(lockPath, logPath, fmt.Sprint(i))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	assertNoOverlap(t, logPath, n)
}

// TestLockExcludesProcesses runs the critical section in separate processes,
// which is how concurrent credential_process invocations behave.
func TestLockExcludesProcesses(t *testing.T) {
	if os.Getenv("FILELOCK_CHILD") != "" {
		return
	}
	dir := t.TempDir()
	lockPath := filepath.Join(dir, "x.lock")
	logPath := filepath.Join(dir, "log")

	const n = 5
	cmds := make([]*exec.Cmd, n)
	for i := range n {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLockChildHelper$")
		cmd.Env = append(os.Environ(),
			"FILELOCK_CHILD=1",
			"FILELOCK_LOCK="+lockPath,
			"FILELOCK_LOG="+logPath,
			fmt.Sprintf("FILELOCK_ID=%d", i))
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds[i] = cmd
	}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	assertNoOverlap(t, logPath, n)
}

func TestLockChildHelper(t *testing.T) {
	if os.Getenv("FILELOCK_CHILD") == "" {
		t.Skip("helper for TestLockExcludesProcesses")
	}
	if err := holdAndLog(os.Getenv("FILELOCK_LOCK"), os.Getenv("FILELOCK_LOG"), os.Getenv("FILELOCK_ID")); err != nil {
		t.Fatal(err)
	}
}

func TestLockHonoursContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.lock")
	unlock, err := Lock(context.Background(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unlock() }()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	waited := false
	_, err = Lock(ctx, path, func() { waited = true })
	if err == nil {
		t.Fatal("second Lock succeeded while the first is held")
	}
	if !waited {
		t.Error("onWait was not called")
	}
}
