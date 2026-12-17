package deps

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

func TestPublishSubscribe(t *testing.T) {
	d := &Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var wg sync.WaitGroup
	wg.Add(2)
	got := make(chan string, 2)
	d.Subscribe(func(_ context.Context, ev string, _ any) { defer wg.Done(); panic("abonné défaillant") })
	d.Subscribe(func(_ context.Context, ev string, p any) { defer wg.Done(); got <- ev + ":" + p.(string) })
	d.Publish(context.Background(), "ticket.created", "INC-1")
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("abonnés non appelés")
	}
	if v := <-got; v != "ticket.created:INC-1" {
		t.Fatalf("reçu %q", v)
	}
}
