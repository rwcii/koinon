//go:build linux

package core

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// A FIFO swapped in after the regular-file check does not block the orient read (#923).
func TestOrientFileReadDoesNotBlockOnSwappedFIFO(t *testing.T) {
	dir := t.TempDir()
	progress := filepath.Join(dir, "progress.md")
	if err := os.WriteFile(progress, []byte("# Progress\n"), 0600); err != nil {
		t.Fatal(err)
	}
	swap := filepath.Join(dir, "swap")
	if err := unix.Mkfifo(swap, 0600); err != nil {
		t.Fatal(err)
	}
	// Hold the FIFO open so a blocking read cannot finish until this writer closes.
	fd, err := unix.Open(swap, unix.O_RDWR|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if fd >= 0 {
			unix.Close(fd)
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	stop, stopped := make(chan struct{}), make(chan struct{})
	var exchanged atomic.Int64
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				if unix.Renameat2(unix.AT_FDCWD, progress, unix.AT_FDCWD, swap, unix.RENAME_EXCHANGE) == nil {
					exchanged.Add(1)
				}
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	for i := 0; i < 2000; i++ {
		done := make(chan OrientFile, 1)
		go func() {
			done <- readOrientFile(root, dir, ".", "progress.md", orientProgressMaxBytes, false)
		}()
		select {
		case <-done:
		case <-time.After(250 * time.Millisecond):
			unix.Close(fd)
			fd = -1
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("orient file read did not return after the FIFO writer was released")
			}
			t.Fatalf("orient file read blocked on a FIFO swapped after the regular-file stat (attempt %d)", i)
		}
	}
	if exchanged.Load() == 0 {
		t.Fatal("the FIFO and the regular file were never exchanged")
	}
}

// Listing uses the opened directory inside the root, so a symlink to another tree
// contributes no names (#923).
func TestOrientDirectoryListDoesNotFollowOutsideSymlink(t *testing.T) {
	rootDir := t.TempDir()
	outside := t.TempDir()
	const secret = "2099-01-01-000000.md"
	if err := os.WriteFile(filepath.Join(outside, secret), []byte("outside-secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(rootDir, "handoff")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(rootDir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	entries, err := orientDirEntries(root, "handoff")
	if err == nil {
		for _, e := range entries {
			if e.Name() == secret {
				t.Fatal("handoff listing followed a symlink out of the checkout")
			}
		}
		t.Fatal("an outside symlink was accepted as the handoff directory")
	}
}

// A FIFO where the handoff directory belongs does not block the listing (#923).
func TestOrientDirectoryOpenDoesNotBlockOnFIFO(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "handoff")
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	done := make(chan error, 1)
	go func() {
		_, err := orientDirEntries(root, "handoff")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a FIFO is not a handoff directory")
		}
	case <-time.After(250 * time.Millisecond):
		fd, openErr := unix.Open(fifo, unix.O_RDWR|unix.O_NONBLOCK, 0)
		if openErr != nil {
			t.Fatal(openErr)
		}
		unix.Close(fd)
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("handoff directory listing did not return after the FIFO was released")
		}
		t.Fatal("handoff directory listing blocked on a FIFO")
	}
}
