package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const defaultSSEHeartbeatInterval = 10 * time.Second

// sseWriter serializes writes to an http.ResponseWriter and emits periodic SSE
// comment heartbeats so FN Connect / reverse proxies do not drop idle streams.
type sseWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher

	mu     sync.Mutex
	closed bool
	stopCh chan struct{}
	doneCh chan struct{}
}

func newSSEWriter(w http.ResponseWriter, ctx context.Context, heartbeat time.Duration) (*sseWriter, bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, false
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	sw := &sseWriter{
		w:       w,
		flusher: flusher,
		stopCh:  make(chan struct{}),
		doneCh:  make(chan struct{}),
	}

	// Send an initial comment frame immediately so proxies observe non-zero
	// response bytes instead of timing out on an empty 200 stream.
	_ = sw.SendComment("connected")

	if heartbeat > 0 {
		go func() {
			defer close(sw.doneCh)
			ticker := time.NewTicker(heartbeat)
			defer ticker.Stop()
			for {
				select {
				case <-sw.stopCh:
					return
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := sw.SendComment("ping"); err != nil {
						return
					}
				}
			}
		}()
	} else {
		close(sw.doneCh)
	}

	return sw, true
}

func (sw *sseWriter) Send(event string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	sw.mu.Lock()
	defer sw.mu.Unlock()
	if sw.closed {
		return io.ErrClosedPipe
	}
	if _, err := fmt.Fprintf(sw.w, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return err
	}
	sw.flusher.Flush()
	return nil
}

func (sw *sseWriter) SendComment(comment string) error {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if sw.closed {
		return io.ErrClosedPipe
	}
	if _, err := fmt.Fprintf(sw.w, ": %s\n\n", comment); err != nil {
		return err
	}
	sw.flusher.Flush()
	return nil
}

// Close stops the heartbeat goroutine and waits for it to exit so nothing writes
// to http.ResponseWriter after the HTTP handler returns.
func (sw *sseWriter) Close() {
	sw.mu.Lock()
	if sw.closed {
		sw.mu.Unlock()
		return
	}
	sw.closed = true
	close(sw.stopCh)
	sw.mu.Unlock()
	<-sw.doneCh
}
