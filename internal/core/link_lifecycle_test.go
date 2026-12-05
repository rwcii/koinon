package core

// Regression tests for the #674 review (F2 to F4): the link generation fences outbound
// work, invitations and joins across Remote disable, and setup keeps the saved port.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rwcii/koinon/internal/link"
	"github.com/rwcii/koinon/internal/remote"
)

func pairedLinkHosts(t *testing.T) (*linkNet, *linkHost, *linkHost) {
	t.Helper()
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	b := newLinkHost(t, n, "beta", "100.64.0.2")
	text, err := b.d.linkInvite(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.d.linkJoin(context.Background(), text); err != nil {
		t.Fatal(err)
	}
	return n, a, b
}

func TestLinkUnpairWhileOwnRemoteOffStaysLocal(t *testing.T) {
	parallelTest(t)
	_, a, b := pairedLinkHosts(t)
	ctx := context.Background()
	if err := a.d.remoteDisable(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.d.linkUnpair(ctx, "beta"); err != nil {
		t.Fatal(err)
	}
	if len(b.state(t).Pairs) == 0 {
		t.Fatal("unpair sent authenticated link traffic and deleted the peer's pair while own Remote was off")
	}
}

func TestLinkMonitorDialEndsAtDisable(t *testing.T) {
	parallelTest(t)
	n, a, b := pairedLinkHosts(t)
	// The join left both computers observing the pair as connected. Beta's generation does
	// not change, so an authenticated ping after alpha's disable would show there again.
	id := b.state(t).Pairs[0].ID
	b.d.link.mu.Lock()
	delete(b.d.link.observed, id)
	b.d.link.mu.Unlock()
	entered, release := make(chan struct{}), make(chan struct{})
	var enterOnce, releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	a.d.link.mu.Lock()
	a.d.link.dial = func(ctx context.Context, address string) (net.Conn, error) {
		var wait bool
		enterOnce.Do(func() {
			close(entered)
			wait = true
		})
		if wait {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return n.dial(ctx, address)
	}
	a.d.link.mu.Unlock()
	finished := make(chan struct{})
	go func() { a.d.passNow(); close(finished) }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("monitor dial did not enter barrier")
	}
	if err := a.d.remoteDisable(context.Background()); err != nil {
		t.Fatal(err)
	}
	unblock()
	select {
	case <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("monitor pass did not finish")
	}
	b.d.link.mu.Lock()
	observation := b.d.link.observed[id]
	b.d.link.mu.Unlock()
	if observation.State == "connected" {
		t.Fatal("monitor completed a new authenticated TLS ping after Remote disable returned")
	}
}

func TestLinkDisableWithFailedCleanupRevokesInvitations(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	b := newLinkHost(t, n, "beta", "100.64.0.2")
	ctx := context.Background()
	text, err := b.d.linkInvite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b.fake.mu.Lock()
	b.fake.fail = true
	b.fake.mu.Unlock()
	if err := b.d.remoteDisable(ctx); err == nil {
		t.Fatal("expected synthetic mapping cleanup failure")
	}
	b.fake.mu.Lock()
	b.fake.fail = false
	b.fake.mu.Unlock()
	if err := b.d.remoteEnable(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := a.d.linkJoin(ctx, text); err == nil {
		t.Fatal("invitation from before disable still pairs after enable when dashboard cleanup had failed")
	}
}

type statusBarrierKey struct{}

type statusBarrier struct {
	inner            remote.Adapter
	entered, release chan struct{}
	used             atomic.Bool
	releaseOnce      sync.Once
}

func (a *statusBarrier) unblock() {
	a.releaseOnce.Do(func() { close(a.release) })
}

func (a *statusBarrier) Run(ctx context.Context, args ...string) ([]byte, error) {
	if ctx.Value(statusBarrierKey{}) == a && len(args) == 2 && args[0] == "status" && a.used.CompareAndSwap(false, true) {
		close(a.entered)
		select {
		case <-a.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return a.inner.Run(ctx, args...)
}

func TestLinkInviteInFlightAtDisableIsNotValid(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	b := newLinkHost(t, n, "beta", "100.64.0.2")
	barrier := &statusBarrier{inner: b.fake, entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(barrier.unblock)
	b.d.remote.mu.Lock()
	b.d.remote.manager = remote.Manager{Adapter: barrier}
	b.d.remote.mu.Unlock()
	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	inviteCtx := context.WithValue(context.Background(), statusBarrierKey{}, barrier)
	go func() { text, err := b.d.linkInvite(inviteCtx); done <- result{text, err} }()
	select {
	case <-barrier.entered:
	case r := <-done:
		t.Fatalf("linkInvite finished before entering status barrier: err=%v", r.err)
	case <-time.After(10 * time.Second):
		t.Fatal("linkInvite did not enter status barrier")
	}
	if err := b.d.remoteDisable(context.Background()); err != nil {
		t.Fatal(err)
	}
	barrier.unblock()
	var r result
	select {
	case r = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("linkInvite did not finish after barrier release")
	}
	if r.err != nil && !errors.Is(r.err, ErrLinkRemoteOff) {
		t.Fatal(r.err)
	}
	if err := b.d.remoteEnable(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	if r.err == nil {
		if _, err := a.d.linkJoin(context.Background(), r.text); err == nil {
			t.Fatal("in-flight invitation committed after disable and paired after re-enable")
		}
	}
}

func TestLinkNameOnlySetupKeepsSavedPort(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	if err := a.d.linkSetup(context.Background(), "alpha", 47673); err != nil {
		t.Fatal(err)
	}
	if err := a.d.linkSetup(context.Background(), "new-alpha", 0); err != nil {
		t.Fatal(err)
	}
	if got := a.state(t).Port; got != 47673 {
		t.Fatalf("name-only setup reset saved port 47673 to %d", got)
	}
	if link.DefaultPort != 47672 {
		t.Fatal("fixture assumption")
	}
}

// An invitation hash that link.json still holds after the link closed, as after a failed
// cleanup write or a restart, is not valid in the next generation.
func TestLinkInvitationInFileOnlyIsRefused(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	b := newLinkHost(t, n, "beta", "100.64.0.2")
	ctx := context.Background()
	text, err := b.d.linkInvite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	invitation, err := link.ParseInvitation(text)
	if err != nil {
		t.Fatal(err)
	}
	saved := b.state(t).Invites
	b.d.remote.mu.Lock()
	b.d.closeLinkLocked()
	err = b.d.openLinkLocked(nil)
	b.d.remote.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// The new generation's first monitor pass removes the file's stale hash; then the hash is
	// written back, as a failed cleanup or a restart leaves it.
	deadline := time.Now().Add(5 * time.Second)
	for len(b.state(t).Invites) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the monitor kept a revoked invitation in link.json")
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.d.link.mu.Lock()
	s, err := link.ReadState(b.root)
	if err == nil {
		s.Invites = saved
		err = link.WriteState(b.root, s)
	}
	b.d.link.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	unknown := strings.Repeat("ab", 32)
	if b.d.linkAdmits(unknown) {
		t.Fatal("a revoked invitation admits an unknown key")
	}
	if st := b.d.linkStatus(ctx); st.Invitations != 0 {
		t.Fatalf("status counts a revoked invitation: %d", st.Invitations)
	}
	hello := linkHello{Secret: invitation.Secret, Name: "alpha", DNS: "alpha.example-tailnet.ts.net", IPs: []string{"100.64.0.1"}, Port: 47672}
	if _, err := b.d.acceptInvitation(unknown, hello, b.d.openGen()); !errors.Is(err, ErrLinkInvitation) {
		t.Fatalf("a revoked invitation was accepted: %v", err)
	}
	if len(b.state(t).Pairs) != 0 {
		t.Fatal("a revoked invitation made a pair")
	}
}

// A connection of an earlier generation never attaches to a later one.
func TestLinkOldGenerationDoesNotAttach(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	_, old, err := a.d.linkLife()
	if err != nil {
		t.Fatal(err)
	}
	a.d.remote.mu.Lock()
	a.d.closeLinkLocked()
	err = a.d.openLinkLocked(nil)
	a.d.remote.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	if a.d.trackLink(c1, "", old) {
		t.Fatal("a connection of the closed generation attached")
	}
	if _, now, _ := a.d.linkLife(); !a.d.trackLink(c1, "", now) {
		t.Fatal("a connection of the open generation did not attach")
	}
}

// openGen is the open link's generation.
func (d *Daemon) openGen() uint64 {
	_, gen, _ := d.linkLife()
	return gen
}

// passNow runs one monitor pass in the open generation.
func (d *Daemon) passNow() {
	_, gen, _ := d.linkLife()
	d.linkPass(make(chan struct{}), gen)
}

// A join begun in one lifecycle must not perform its network exchange
// under a new lifecycle after a provider read crosses disable and enable.
func TestLinkOldJoinDoesNotSendInNewGeneration(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	b := newLinkHost(t, n, "beta", "100.64.0.2")
	ctx := context.Background()
	text, err := b.d.linkInvite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	barrier := &statusBarrier{inner: a.fake, entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(barrier.unblock)
	a.d.remote.mu.Lock()
	a.d.remote.manager = remote.Manager{Adapter: barrier}
	a.d.remote.mu.Unlock()
	finished := make(chan error, 1)
	joinCtx := context.WithValue(ctx, statusBarrierKey{}, barrier)
	go func() { _, err := a.d.linkJoin(joinCtx, text); finished <- err }()
	select {
	case <-barrier.entered:
	case err := <-finished:
		t.Fatalf("linkJoin finished before entering status barrier: err=%v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("linkJoin did not enter status barrier")
	}
	if err := a.d.remoteDisable(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.d.remoteEnable(ctx, 0); err != nil {
		t.Fatal(err)
	}
	barrier.unblock()
	var result error
	select {
	case result = <-finished:
	case <-time.After(10 * time.Second):
		t.Fatal("linkJoin did not finish after barrier release")
	}
	state := b.state(t)
	if len(state.Pairs) != 0 || len(state.Invites) != 1 {
		t.Fatalf("old join sent pair-hello in new generation: local error=%v, peer pairs=%d, peer invitations=%d", result, len(state.Pairs), len(state.Invites))
	}
}

// A link port that Tailscale Serve already uses is refused with the Serve diagnostic, and the
// saved name, port, link mapping and journal stay as they were (#788).
func TestLinkSetupServeConflictKeepsSavedLink(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	before, _ := ReadRemoteConfig(a.root)
	a.fake.mu.Lock()
	a.fake.config.TCP["47680"] = remote.TCPConfig{TCPForward: "127.0.0.1:1"}
	a.fake.mu.Unlock()
	err := a.d.linkSetup(context.Background(), "renamed", 47680)
	var diagnostic *remote.Diagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Code != "tailscale_serve_conflict" || errorCode(err) != "tailscale_serve_conflict" {
		t.Fatalf("setup on a used port: %v", err)
	}
	if s := a.state(t); s.Name != "alpha" || s.Port != link.DefaultPort {
		t.Fatalf("a refused port changed the saved link: name %q port %d", s.Name, s.Port)
	}
	after, _ := ReadRemoteConfig(a.root)
	if after.Link == nil || before.Link == nil || *after.Link != *before.Link || !after.LinkOwned {
		t.Fatalf("a refused port changed the link journal: %+v, was %+v", after.Link, before.Link)
	}
	a.fake.mu.Lock()
	_, kept := a.fake.config.TCP["47672"]
	a.fake.mu.Unlock()
	if !kept {
		t.Fatal("a refused port removed the old Serve mapping")
	}
	if err := a.d.linkSetup(context.Background(), "renamed", 47681); err != nil {
		t.Fatalf("a free port after the refusal: %v", err)
	}
	if s := a.state(t); s.Name != "renamed" || s.Port != 47681 {
		t.Fatalf("setup on a free port: name %q port %d", s.Name, s.Port)
	}
}

// The first `link name` without a port uses the default. An existing Serve forward must
// produce the diagnostic and leave both the unnamed daemon and that forward alone (#788).
func TestLinkNameRouteRefusesUsedDefaultPortBeforeSaving(t *testing.T) {
	parallelTest(t)
	d, root, fake := remoteFixture(t)
	if err := d.remoteEnable(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(link.DefaultPort)
	foreign := remote.TCPConfig{TCPForward: "127.0.0.1:1"}
	fake.mu.Lock()
	fake.config.TCP[port] = foreign
	fake.mu.Unlock()

	h := &linkHost{d: d, root: root}
	bearer := linkBearer(t, h)
	token := newMaintainerToken(t, d, bearer, "link-conflict-test")
	status, reply := maintainerCall(t, d, bearer, token, "link-name", map[string]any{"name": "alpha"})
	next, _ := reply["error"].(string)
	if status != http.StatusConflict || reply["code"] != "tailscale_serve_conflict" ||
		!strings.Contains(next, "TCP port "+port) || !strings.Contains(next, "choose another link port") {
		t.Errorf("diagnostic answer: %d %v", status, reply)
	}
	if s := h.state(t); s.Name != "" || s.Port != 0 {
		t.Errorf("a refused first setup saved name %q and port %d", s.Name, s.Port)
	}
	c, err := ReadRemoteConfig(root)
	if err != nil || c == nil || c.Link != nil || c.LinkOwned {
		t.Errorf("a refused first setup changed the link journal: %+v, %v", c, err)
	}
	fake.mu.Lock()
	got := fake.config.TCP[port]
	fake.mu.Unlock()
	if got != foreign {
		t.Errorf("a refused first setup changed the foreign forward: %+v", got)
	}
}

// A rename on the saved port whose Serve mapping now forwards to another target is refused at
// the Serve check, before the name is saved (#788).
func TestLinkSetupSamePortConflictKeepsName(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	a.fake.mu.Lock()
	owned := a.fake.config.TCP["47672"]
	a.fake.config.TCP["47672"] = remote.TCPConfig{TCPForward: "127.0.0.1:9999"}
	a.fake.mu.Unlock()
	// The daemon's close removes its own mapping; give it back for the cleanup.
	t.Cleanup(func() {
		a.fake.mu.Lock()
		a.fake.config.TCP["47672"] = owned
		a.fake.mu.Unlock()
	})
	err := a.d.linkSetup(context.Background(), "beta", 0)
	if errorCode(err) != "tailscale_serve_conflict" {
		t.Fatalf("rename on a retargeted port: %v", err)
	}
	if s := a.state(t); s.Name != "alpha" || s.Port != link.DefaultPort {
		t.Fatalf("a refused rename changed the saved link: name %q port %d", s.Name, s.Port)
	}
}

// A changed port whose old mapping cannot be removed puts the saved name and port back and
// opens the old link again (#788).
func TestLinkSetupFailedRemoveRestoresSavedLink(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	before, _ := ReadRemoteConfig(a.root)
	a.fake.mu.Lock()
	a.fake.fail = true
	a.fake.mu.Unlock()
	err := a.d.linkSetup(context.Background(), "renamed", 47681)
	a.fake.mu.Lock()
	a.fake.fail = false
	a.fake.mu.Unlock()
	if err == nil {
		t.Fatal("setup with a failed Serve removal succeeded")
	}
	if s := a.state(t); s.Name != "alpha" || s.Port != link.DefaultPort {
		t.Fatalf("a failed removal changed the saved link: name %q port %d", s.Name, s.Port)
	}
	after, _ := ReadRemoteConfig(a.root)
	if after.Link == nil || *after.Link != *before.Link || !after.LinkOwned {
		t.Fatalf("a failed removal changed the link journal: %+v, was %+v", after.Link, before.Link)
	}
	a.d.link.mu.Lock()
	open := a.d.link.listener != nil
	a.d.link.mu.Unlock()
	if !open {
		t.Fatal("a failed removal left the old link closed")
	}
}

// A port change whose old Serve mapping someone else changed is refused with its own code,
// not the advice to choose another port, and the saved link stays as it was (#788).
func TestLinkSetupChangedOldMappingRefused(t *testing.T) {
	parallelTest(t)
	n := &linkNet{}
	a := newLinkHost(t, n, "alpha", "100.64.0.1")
	a.fake.mu.Lock()
	owned := a.fake.config.TCP["47672"]
	a.fake.config.TCP["47672"] = remote.TCPConfig{TCPForward: "127.0.0.1:9999"}
	a.fake.mu.Unlock()
	t.Cleanup(func() {
		a.fake.mu.Lock()
		a.fake.config.TCP["47672"] = owned
		a.fake.mu.Unlock()
	})
	err := a.d.linkSetup(context.Background(), "renamed", 47681)
	if errorCode(err) != ErrLinkOldMapping.Code {
		t.Fatalf("port change with a changed old mapping: %v", err)
	}
	if s := a.state(t); s.Name != "alpha" || s.Port != link.DefaultPort {
		t.Fatalf("a refused port change changed the saved link: name %q port %d", s.Name, s.Port)
	}
	a.fake.mu.Lock()
	_, added := a.fake.config.TCP["47681"]
	a.fake.mu.Unlock()
	if added {
		t.Fatal("a refused port change added the new mapping")
	}
}
