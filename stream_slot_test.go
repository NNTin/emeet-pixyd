//go:build linux

package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LarsArtmann/emeet-pixyd/internal/pixy"
)

// endlessFFmpegScript emits frames for as long as they are read, like a camera,
// so the socket buffers of a viewer that stops reading fill up.
const endlessFFmpegScript = `#!/bin/sh
while :; do
	printf '\377\330'
	head -c 500000 /dev/zero
	printf '\377\331'
done
`

// startSlotServer serves a daemon with an endless fake ffmpeg through the real
// middleware stack, whose response recorder hides the connection's deadlines.
func startSlotServer(t *testing.T, slotWait, writeTimeout time.Duration) (*Daemon, string) {
	t.Helper()

	binDir := t.TempDir()

	err := os.WriteFile(filepath.Join(binDir, ffmpegBin), []byte(endlessFFmpegScript), 0o700)
	if err != nil {
		t.Fatalf("write fake ffmpeg: %v", err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	oldSlotWait, oldWriteTimeout := streamSlotWait, streamWriteTimeout
	streamSlotWait, streamWriteTimeout = slotWait, writeTimeout

	t.Cleanup(func() { streamSlotWait, streamWriteTimeout = oldSlotWait, oldWriteTimeout })

	d := newTestDaemon(t, pixy.DesiredTracking, "/dev/video0", "/dev/hidraw7")
	server := startStackServer(t, d)

	// Every test ends with the slot free: no handler outlives its test.
	t.Cleanup(func() {
		_ = server.Close()

		select {
		case d.streamSema <- struct{}{}:
		case <-time.After(5 * time.Second):
			t.Error("a stream handler still holds the slot")
		}
	})

	return d, strings.TrimPrefix(server.url, "http://")
}

// viewStream sends a stream request on a connection of its own. The response is
// read only as far as the caller reads it.
func viewStream(t *testing.T, addr string) net.Conn {
	t.Helper()

	conn, err := new(net.Dialer).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	t.Cleanup(func() { _ = conn.Close() })

	if _, err = fmt.Fprint(conn, "GET /api/stream HTTP/1.1\r\nHost: localhost\r\n\r\n"); err != nil {
		t.Fatalf("send request: %v", err)
	}

	return conn
}

func wantStreamStatus(t *testing.T, conn net.Conn, want int) {
	t.Helper()

	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatalf("set read deadline: %v", err)
	}

	line, err := bufio.NewReaderSize(conn, 16).ReadString('\n')
	if err != nil {
		t.Fatalf("read status line: %v", err)
	}

	if !strings.Contains(line, fmt.Sprintf(" %d ", want)) {
		t.Fatalf("status line = %q, want %d", strings.TrimSpace(line), want)
	}
}

// A viewer that stays connected but stops reading must lose the stream.
func TestStreamSlot_StalledViewerIsDropped(t *testing.T) { //nolint:paralleltest // t.Setenv PATH
	_, addr := startSlotServer(t, 5*time.Second, 200*time.Millisecond)

	wantStreamStatus(t, viewStream(t, addr), http.StatusOK)
	wantStreamStatus(t, viewStream(t, addr), http.StatusOK)
}

// A reloading page asks for the new stream before the old one has ended.
func TestStreamSlot_ReloadGetsTheStream(t *testing.T) { //nolint:paralleltest // t.Setenv PATH
	_, addr := startSlotServer(t, 5*time.Second, time.Minute)

	before := viewStream(t, addr)
	wantStreamStatus(t, before, http.StatusOK)

	after := viewStream(t, addr)

	time.AfterFunc(100*time.Millisecond, func() { _ = before.Close() })
	wantStreamStatus(t, after, http.StatusOK)
}

// Waiting for the slot must neither share the camera nor take it from a viewer
// that keeps reading.
func TestStreamSlot_SecondLiveViewerIsRefused(t *testing.T) { //nolint:paralleltest // t.Setenv PATH
	_, addr := startSlotServer(t, 300*time.Millisecond, 200*time.Millisecond)

	first := viewStream(t, addr)
	wantStreamStatus(t, first, http.StatusOK)

	ended := make(chan error, 1)

	go func() {
		_, err := io.Copy(io.Discard, first)
		ended <- err
	}()

	wantStreamStatus(t, viewStream(t, addr), http.StatusServiceUnavailable)

	select {
	case err := <-ended:
		t.Fatalf("the first viewer lost its stream: %v", err)
	default:
	}
}

// Entering privacy mode must also reach a viewer that stalls behind the real
// middleware, long before the write timeout does.
func TestStreamSlot_PrivacyDropsStalledViewer(t *testing.T) { //nolint:paralleltest // t.Setenv PATH
	d, addr := startSlotServer(t, time.Second, time.Minute)

	wantStreamStatus(t, viewStream(t, addr), http.StatusOK)
	time.Sleep(300 * time.Millisecond) // the socket buffers fill up

	d.mu.Lock()
	d.state.Camera = pixy.DesiredPrivacy
	d.mu.Unlock()
	d.broadcastStateChanged()

	select {
	case d.streamSema <- struct{}{}:
		<-d.streamSema
	case <-time.After(5 * time.Second):
		t.Fatal("privacy mode did not end the stalled stream")
	}
}
