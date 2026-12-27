package tool

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestOutputSinkCoalescesAndFlushes(t *testing.T) {
	var chunks []string
	sink := NewOutputSink(func(stream, chunk string) {
		chunks = append(chunks, stream+":"+chunk)
	})

	sink.Write("stdout", "a\n")
	sink.Write("stdout", "b\n")
	sink.Close()

	if got := strings.Join(chunks, ""); got != "stdout:a\nb\n" {
		t.Fatalf("streamed %q, want %q", got, "stdout:a\nb\n")
	}
}

func TestOutputSinkFlushesOnSize(t *testing.T) {
	var chunks []string
	sink := NewOutputSink(func(stream, chunk string) {
		chunks = append(chunks, chunk)
	})

	sink.Write("stdout", strings.Repeat("x", outputFlushBytes))
	if len(chunks) != 1 || len(chunks[0]) != outputFlushBytes {
		t.Fatalf("got %d chunks, want one %d-byte chunk", len(chunks), outputFlushBytes)
	}
	sink.Close()
}

func TestOutputSinkRateLimitsSizeFlushes(t *testing.T) {
	var mu sync.Mutex
	var chunks []string
	sink := newOutputSink(func(stream, chunk string) {
		mu.Lock()
		chunks = append(chunks, chunk)
		mu.Unlock()
	}, time.Second, time.Now)

	payload := strings.Repeat("a", outputFlushBytes)
	sink.Write("stdout", payload)
	sink.Write("stdout", payload)

	mu.Lock()
	got := len(chunks)
	mu.Unlock()
	if got != 1 {
		t.Fatalf("chunks after immediate second size write = %d, want 1", got)
	}

	sink.Close()
	mu.Lock()
	joined := strings.Join(chunks, "")
	got = len(chunks)
	mu.Unlock()
	if got != 2 {
		t.Fatalf("chunks after close = %d, want 2", got)
	}
	if len(joined) != 2*len(payload) {
		t.Fatalf("total flushed bytes = %d, want %d", len(joined), 2*len(payload))
	}
}

func TestOutputSinkFlushesOnTimer(t *testing.T) {
	const interval = 40 * time.Millisecond
	done := make(chan string, 1)
	sink := newOutputSink(func(stream, chunk string) {
		done <- chunk
	}, interval, time.Now)
	defer sink.Close()

	sink.Write("stdout", "tick")
	select {
	case got := <-done:
		if got != "tick" {
			t.Fatalf("chunk = %q, want tick", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for timer flush")
	}
}

func TestOutputSinkFastProducerBoundedEmits(t *testing.T) {
	var mu sync.Mutex
	var chunks []string
	sink := newOutputSink(func(stream, chunk string) {
		mu.Lock()
		chunks = append(chunks, chunk)
		mu.Unlock()
	}, time.Hour, time.Now)

	const writes = 512
	payload := strings.Repeat("b", outputFlushBytes)
	for i := 0; i < writes; i++ {
		sink.Write("stdout", payload)
	}

	mu.Lock()
	emits := len(chunks)
	total := 0
	for _, c := range chunks {
		total += len(c)
	}
	mu.Unlock()
	if emits != 1 {
		t.Fatalf("emits during burst = %d, want 1 (rate limited)", emits)
	}
	if total != len(payload) {
		t.Fatalf("bytes emitted during burst = %d, want %d", total, len(payload))
	}

	sink.Close()
	mu.Lock()
	emits = len(chunks)
	joined := strings.Join(chunks, "")
	mu.Unlock()
	if emits != 2 {
		t.Fatalf("emits after close = %d, want 2", emits)
	}
	if len(joined) != writes*len(payload) {
		t.Fatalf("total bytes = %d, want %d", len(joined), writes*len(payload))
	}
}

func TestOutputWriterWithoutSinkDiscards(t *testing.T) {
	w := OutputWriter(t.Context(), "stdout")
	if _, err := w.Write([]byte("ignored")); err != nil {
		t.Fatalf("write: %v", err)
	}
}
