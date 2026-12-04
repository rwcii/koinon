package core

// Regression tests for the #675 review: a disconnected pair's directory is stale (F2), and a
// name-update read in a closed generation does not commit (F1).

import (
	"context"
	"crypto/tls"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/link"
)

func TestLinkDisconnectedDirectoryIsStale(t *testing.T) {
	parallelTest(t)
	n, a, b := pairedLinkHosts(t)
	_ = n
	joinAs(t, b.d.store, "codex", "synthetic-review-b", linkRepo(t, "proj"), "")
	a.d.passNow()
	if rows := a.d.remoteRows(); len(rows) != 1 || rows[0].Stale {
		t.Fatalf("initial: %+v", rows)
	}
	if err := b.d.remoteDisable(context.Background()); err != nil {
		t.Fatal(err)
	}
	a.d.passNow()
	p := a.state(t).Pairs[0]
	a.d.link.mu.Lock()
	o := a.d.link.observed[p.ID]
	a.d.link.mu.Unlock()
	rows := a.d.remoteRows()
	if o.State != "offline" {
		t.Fatalf("expected offline: %+v", o)
	}
	if len(rows) != 1 || !rows[0].Stale {
		t.Fatalf("offline pair still has current receivers: observation=%+v rows=%+v", o, rows)
	}
}

type linkReadGate struct {
	net.Conn
	armed            atomic.Bool
	entered, release chan struct{}
}

func (c *linkReadGate) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 && c.armed.CompareAndSwap(true, false) {
		close(c.entered)
		<-c.release
	}
	return n, err
}

func TestLinkOldInboundNameUpdateCannotCommit(t *testing.T) {
	parallelTest(t)
	_, a, b := pairedLinkHosts(t)
	ctx := context.Background()
	aid, _ := a.d.linkIdentity()
	bid, _ := b.d.linkIdentity()
	p := a.state(t).Pairs[0]
	old := a.d.openGen()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	gateReady := make(chan *linkReadGate, 1)
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		raw, err := l.Accept()
		if err != nil {
			return
		}
		gate := &linkReadGate{Conn: raw, entered: make(chan struct{}), release: make(chan struct{})}
		gateReady <- gate
		a.d.serveLink(tls.Server(gate, a.d.linkServerConfig(aid)), old)
	}()
	raw, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	client := tls.Client(raw, linkClientConfig(bid, aid.Pin))
	defer client.Close()
	if err := client.Handshake(); err != nil {
		t.Fatal(err)
	}
	gate := <-gateReady
	waitFor(t, "server handshake tracked", func() bool {
		a.d.link.mu.Lock()
		defer a.d.link.mu.Unlock()
		for _, pin := range a.d.link.conns {
			if pin == bid.Pin {
				return true
			}
		}
		return false
	})
	gate.armed.Store(true)
	f, _ := link.NewFrame("name-update", linkNameUpdate{ID: p.ID, Name: "late-name"})
	if err := link.WriteFrame(client, f); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("name-update not paused")
	}
	if err := a.d.remoteDisable(ctx); err != nil {
		close(gate.release)
		t.Fatal(err)
	}
	if err := a.d.remoteEnable(ctx, 0); err != nil {
		close(gate.release)
		t.Fatal(err)
	}
	close(gate.release)
	select {
	case <-serverDone:
	case <-time.After(5 * time.Second):
		t.Fatal("old server did not finish")
	}
	if p := a.state(t).Pairs[0]; p.Advertised == "late-name" {
		t.Fatalf("old generation %d name-update committed in new generation %d: %+v", old, a.d.openGen(), p)
	}
}

// blockLinkDials holds every new link dial of h until its context ends.
func blockLinkDials(h *linkHost) {
	h.d.link.mu.Lock()
	h.d.link.dial = func(ctx context.Context, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	h.d.link.mu.Unlock()
}

// A directory read before disable stays stale after enable until the new generation has
// connected: a connection of the old generation is not a connection now (#675 F2).
func TestLinkReopenDoesNotReviveCurrentDirectory(t *testing.T) {
	parallelTest(t)
	_, a, b := pairedLinkHosts(t)
	joinAs(t, b.d.store, "codex", "synthetic-review-reopen", linkRepo(t, "reopen"), "")
	a.d.passNow()
	before := a.d.remoteRows()
	if len(before) != 1 || before[0].Stale {
		t.Fatalf("initial: %+v", before)
	}
	// No dial of either computer can connect, so nothing in the new generation explains
	// a current receiver after the enable.
	blockLinkDials(a)
	blockLinkDials(b)
	old := a.d.openGen()
	ctx := context.Background()
	if err := a.d.remoteDisable(ctx); err != nil {
		t.Fatal(err)
	}
	if rows := a.d.remoteRows(); len(rows) != 1 || !rows[0].Stale {
		t.Fatalf("off: %+v", rows)
	}
	if err := a.d.remoteEnable(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if rows := a.d.remoteRows(); len(rows) != 1 || !rows[0].Stale {
		t.Fatalf("directory of generation %d is current in generation %d without a new connection: before=%+v rows=%+v", old, a.d.openGen(), before, rows)
	}
	for _, p := range a.d.linkStatus(ctx).Pairs {
		if p.Observed.State == "connected" {
			t.Fatalf("pair shows connected in generation %d from a connection of generation %d: %+v", a.d.openGen(), old, p)
		}
	}
}

// An observation that arrives after its generation closed does not count in the next one: a
// late "connected" of the old generation leaves an offline pair offline (#675 F2).
func TestLinkLateObservationOfOldGenerationIsDropped(t *testing.T) {
	parallelTest(t)
	_, a, b := pairedLinkHosts(t)
	joinAs(t, b.d.store, "codex", "synthetic-review-late", linkRepo(t, "late"), "")
	a.d.passNow()
	ctx := context.Background()
	if err := b.d.remoteDisable(ctx); err != nil {
		t.Fatal(err)
	}
	old := a.d.openGen()
	if err := a.d.remoteDisable(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.d.remoteEnable(ctx, 0); err != nil {
		t.Fatal(err)
	}
	a.d.passNow()
	p := a.state(t).Pairs[0]
	a.d.observe(old, p.ID, "connected", "")
	a.d.link.mu.Lock()
	o := a.d.link.observed[p.ID]
	a.d.link.mu.Unlock()
	if o.State != "offline" {
		t.Fatalf("a late observation of generation %d changed the pair in generation %d: %+v", old, a.d.openGen(), o)
	}
	if rows := a.d.remoteRows(); len(rows) != 1 || !rows[0].Stale {
		t.Fatalf("offline pair has current receivers after a late observation: %+v", rows)
	}
}
