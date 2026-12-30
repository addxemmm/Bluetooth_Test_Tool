package bluetooth

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/addxemmm/bluetooth-test-tool/internal/sysop"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.b.Len() > 16*1024 {
		return len(p), nil
	}
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type hciCapture struct {
	cmd  *exec.Cmd
	path string
	done chan error
	out  *lockedBuffer
	once sync.Once
}

// startHCICapture launches `btmon [-i <adapter>] -w <path>` and verifies it did not exit immediately.
func (m *Manager) startHCICapture(adapter, path string) (*hciCapture, error) {
	if !m.cfg.EnableCapture {
		return nil, &UnsupportedError{Message: "HCI capture is disabled by BT_ENABLE_CAPTURE"}
	}
	if _, err := m.runner.LookPath("btmon"); err != nil {
		return nil, &UnsupportedError{Message: "btmon is not installed in this environment"}
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	args := []string{"-w", path}
	if adapter != "" {
		args = []string{"-i", adapter, "-w", path}
	}
	cmd := sysop.NewManagedCommand("btmon", args...)
	out := &lockedBuffer{}
	cmd.Stdout = out
	cmd.Stderr = out
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return nil, &UpstreamError{Message: "failed to start btmon", Err: err}
	}
	go func() { done <- cmd.Wait() }()

	grace := m.cfg.CaptureStartGrace
	if grace <= 0 {
		grace = 250 * time.Millisecond
	}
	select {
	case err := <-done:
		msg := out.String()
		if msg == "" {
			msg = fmt.Sprint(err)
		}
		return nil, &UpstreamError{Message: "btmon exited before capture started", Err: errors.New(truncate(msg, 400))}
	case <-time.After(grace):
	}
	select {
	case err := <-done:
		msg := out.String()
		if msg == "" {
			msg = fmt.Sprint(err)
		}
		return nil, &UpstreamError{Message: "btmon exited before capture started", Err: errors.New(truncate(msg, 400))}
	default:
	}
	return &hciCapture{cmd: cmd, path: path, done: done, out: out}, nil
}

// stop signals btmon (SIGINT), waits briefly for a clean btsnoop flush and
// force-kills it if it does not exit.
func (c *hciCapture) stop() error {
	if c == nil {
		return nil
	}
	var stopErr error
	c.once.Do(func() {
		sysop.InterruptProcess(c.cmd)
		select {
		case err := <-c.done:
			if err != nil && !errors.Is(err, os.ErrProcessDone) {
				// btmon may exit non-zero on SIGINT depending on version; do not
				// fail the run if the capture file is present.
				_ = err
			}
		case <-time.After(3 * time.Second):
			sysop.KillProcess(c.cmd)
			select {
			case <-c.done:
			case <-time.After(2 * time.Second):
			}
		}
		st, err := os.Stat(c.path)
		if err != nil {
			msg := c.out.String()
			if msg == "" {
				msg = err.Error()
			}
			stopErr = &UpstreamError{Message: "HCI capture file was not produced", Err: errors.New(truncate(msg, 400))}
			return
		}
		if st.Size() < btsnoopHeaderSize {
			stopErr = &UpstreamError{Message: "HCI capture file is incomplete", Err: fmt.Errorf("size %d bytes", st.Size())}
		}
	})
	return stopErr
}

// analyzeCapture parses the btsnoop file and returns a summary, or a warning
// string when parsing fails. Capture analysis never fails the workload itself.
func analyzeCapture(path string) (*HCIResult, string) {
	if _, err := os.Stat(path); err != nil {
		return nil, "capture file missing: " + err.Error()
	}
	res, err := AnalyzeBTSnoopFile(path)
	if err != nil {
		return nil, err.Error()
	}
	return res, ""
}
