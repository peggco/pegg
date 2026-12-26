package session

import (
	"testing"
	"time"

	"github.com/peggco/pegg/internal/llm"
)

func TestShouldAutoRevertInterrupt(t *testing.T) {
	cases := []struct {
		name          string
		outputStarted bool
		elapsed       time.Duration
		want          bool
	}{
		{name: "no output long elapsed", outputStarted: false, elapsed: 10 * time.Minute, want: true},
		{name: "no output short elapsed", outputStarted: false, elapsed: time.Millisecond, want: true},
		{name: "output within window", outputStarted: true, elapsed: 4 * time.Second, want: true},
		{name: "output at window", outputStarted: true, elapsed: InterruptAutoRevertWindow, want: true},
		{name: "output after window", outputStarted: true, elapsed: InterruptAutoRevertWindow + time.Millisecond, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ShouldAutoRevertInterrupt(tc.outputStarted, tc.elapsed); got != tc.want {
				t.Fatalf("ShouldAutoRevertInterrupt(%v, %v) = %v, want %v", tc.outputStarted, tc.elapsed, got, tc.want)
			}
		})
	}
}

func TestManagerUserMessageAfterAndLastSeq(t *testing.T) {
	mgr, _ := newTestManager(t)
	s, err := mgr.Create(CreateOptions{Title: "t", Provider: "p", Model: "m", ProjectDir: "/x"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := mgr.AppendMessage(s.ID, llm.UserMessage("first"))
	if err != nil {
		t.Fatal(err)
	}
	assistant, err := mgr.AppendMessage(s.ID, llm.AssistantMessage("reply"))
	if err != nil {
		t.Fatal(err)
	}
	if got := mgr.LastMessageSeq(s.ID); got != assistant.Seq {
		t.Fatalf("LastMessageSeq = %d, want %d", got, assistant.Seq)
	}
	if _, ok := mgr.UserMessageAfter(s.ID, assistant.Seq); ok {
		t.Fatal("UserMessageAfter after last message should be false")
	}
	second, err := mgr.AppendMessage(s.ID, llm.UserMessage("second"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := mgr.UserMessageAfter(s.ID, assistant.Seq)
	if !ok || got.ID != second.ID {
		t.Fatalf("UserMessageAfter = %+v, %v, want %s", got, ok, second.ID)
	}
	if got, ok := mgr.UserMessageAfter(s.ID, first.Seq); !ok || got.ID != second.ID {
		t.Fatalf("UserMessageAfter = %+v, %v, want %s", got, ok, second.ID)
	}
}
