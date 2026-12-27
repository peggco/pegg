package tool

import (
	"context"
	"io"
	"strings"
	"sync"
	"time"
)

const (
	outputFlushInterval = 100 * time.Millisecond
	outputFlushBytes    = 8 * 1024
)

type OutputFunc func(stream, chunk string)

type outputStream struct {
	buf      strings.Builder
	timer    *time.Timer
	timerSeq uint64
	lastEmit time.Time
}

type OutputSink struct {
	mu       sync.Mutex
	emitMu   sync.Mutex
	emit     OutputFunc
	streams  map[string]*outputStream
	closed   bool
	interval time.Duration
	now      func() time.Time
}

func NewOutputSink(emit OutputFunc) *OutputSink {
	return newOutputSink(emit, outputFlushInterval, time.Now)
}

func newOutputSink(emit OutputFunc, interval time.Duration, now func() time.Time) *OutputSink {
	if interval <= 0 {
		interval = outputFlushInterval
	}
	if now == nil {
		now = time.Now
	}
	return &OutputSink{
		emit:     emit,
		interval: interval,
		now:      now,
	}
}

func (s *OutputSink) Write(stream, chunk string) {
	if s == nil || chunk == "" {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	st := s.streams[stream]
	if st == nil {
		if s.streams == nil {
			s.streams = make(map[string]*outputStream)
		}
		st = &outputStream{}
		s.streams[stream] = st
	}
	st.buf.WriteString(chunk)
	if st.buf.Len() >= outputFlushBytes && s.canEmitLocked(st) {
		s.mu.Unlock()
		s.tryFlush(stream, true)
		return
	}
	s.scheduleLocked(stream, st)
	s.mu.Unlock()
}

func (s *OutputSink) canEmitLocked(st *outputStream) bool {
	if st.lastEmit.IsZero() {
		return true
	}
	return s.now().Sub(st.lastEmit) >= s.interval
}

func (s *OutputSink) stopTimerLocked(st *outputStream) {
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	st.timerSeq++
}

func (s *OutputSink) scheduleLocked(stream string, st *outputStream) {
	if s.closed || st.timer != nil || st.buf.Len() == 0 {
		return
	}
	delay := s.interval
	if !st.lastEmit.IsZero() {
		if remaining := s.interval - s.now().Sub(st.lastEmit); remaining > 0 {
			delay = remaining
		}
	}
	st.timerSeq++
	seq := st.timerSeq
	st.timer = time.AfterFunc(delay, func() {
		s.mu.Lock()
		if cur := s.streams[stream]; cur != nil && cur.timerSeq == seq {
			cur.timer = nil
		}
		s.mu.Unlock()
		s.tryFlush(stream, false)
	})
}

func (s *OutputSink) tryFlush(stream string, sizeTriggered bool) {
	if s == nil {
		return
	}
	s.emitMu.Lock()
	defer s.emitMu.Unlock()

	s.mu.Lock()
	st := s.streams[stream]
	if st == nil || st.buf.Len() == 0 {
		s.mu.Unlock()
		return
	}
	if sizeTriggered && st.buf.Len() < outputFlushBytes {
		s.mu.Unlock()
		return
	}
	if !s.canEmitLocked(st) {
		s.scheduleLocked(stream, st)
		s.mu.Unlock()
		return
	}
	chunk := st.buf.String()
	st.buf.Reset()
	s.stopTimerLocked(st)
	st.lastEmit = s.now()
	emit := s.emit
	s.mu.Unlock()
	if emit != nil {
		emit(stream, chunk)
	}
}

func (s *OutputSink) Close() {
	if s == nil {
		return
	}
	s.emitMu.Lock()
	defer s.emitMu.Unlock()

	type pendingChunk struct {
		stream string
		chunk  string
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	var chunks []pendingChunk
	for stream, st := range s.streams {
		if st.buf.Len() > 0 {
			chunks = append(chunks, pendingChunk{stream: stream, chunk: st.buf.String()})
			st.buf.Reset()
		}
		s.stopTimerLocked(st)
	}
	emit := s.emit
	s.mu.Unlock()
	if emit != nil {
		for _, c := range chunks {
			emit(c.stream, c.chunk)
		}
	}
}

type outputSinkKey struct{}

func WithOutputSink(ctx context.Context, sink *OutputSink) context.Context {
	if sink == nil {
		return ctx
	}
	return context.WithValue(ctx, outputSinkKey{}, sink)
}

func OutputSinkFromContext(ctx context.Context) *OutputSink {
	if sink, _ := ctx.Value(outputSinkKey{}).(*OutputSink); sink != nil {
		return sink
	}
	if rt := runtimeFrom(ctx); rt != nil {
		return rt.OutputSink()
	}
	return nil
}

func OutputWriter(ctx context.Context, stream string) io.Writer {
	sink := OutputSinkFromContext(ctx)
	if sink == nil {
		return io.Discard
	}
	return &outputWriter{sink: sink, stream: stream}
}

type outputWriter struct {
	sink   *OutputSink
	stream string
}

func (w *outputWriter) Write(p []byte) (int, error) {
	w.sink.Write(w.stream, string(p))
	return len(p), nil
}
