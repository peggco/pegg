package event

import "testing"

type benchEvent struct {
	ID   string
	Name string
}

func BenchmarkEventBusPublish(b *testing.B) {
	for _, tc := range []struct {
		name     string
		handlers int
	}{
		{name: "no_subscribers", handlers: 0},
		{name: "one_subscriber", handlers: 1},
		{name: "five_subscribers", handlers: 5},
	} {
		b.Run(tc.name, func(b *testing.B) {
			bus := New()
			topic := "bench.topic"
			for i := 0; i < tc.handlers; i++ {
				if err := bus.Subscribe(topic, func(benchEvent) {}); err != nil {
					b.Fatal(err)
				}
			}

			ev := benchEvent{ID: "evt-1", Name: "bench"}
			for b.Loop() {
				bus.Publish(topic, ev)
			}
		})
	}
}

func BenchmarkEventBusSubscribe(b *testing.B) {
	handler := func(benchEvent) {}
	for b.Loop() {
		b.StopTimer()
		bus := New()
		b.StartTimer()
		if err := bus.Subscribe("bench.topic", handler); err != nil {
			b.Fatal(err)
		}
	}
}
