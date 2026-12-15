package core

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rwcii/koinon/internal/library"
	"github.com/rwcii/koinon/internal/platform"
	"github.com/rwcii/koinon/internal/remote"
	"github.com/rwcii/koinon/internal/signed"
)

type Config struct {
	StateDir string
	Listen   []string
	Release  string
	// LogEvent receives fixed, content-free daemon diagnostics.
	LogEvent func(string, map[string]any)
	// SecretCost is the PBKDF2 iteration count of a new maintainer secret key; 0 is the
	// production count. Tests of other packages lower it.
	SecretCost int
	// Tailscale is injectable; nil uses the installed CLI only when remote access is configured.
	Tailscale remote.Adapter
	// LocalUpdate overrides the local binary update detector in tests; nil uses the
	// default local-only binary probe (#782).
	LocalUpdate func(context.Context) *LocalUpdateNotice
	// linkHooks sets a test's link hooks, such as its dial and clock, before any goroutine of
	// the daemon starts, so a restored Remote reads them without a race (#773). Production
	// callers leave it nil.
	// ManagedCycleGuide returns the focused managed-cycle guide section for a family (#923).
	ManagedCycleGuide func(family string) string
	linkHooks         func(*linkRuntime)
	// monitorRestorePrepare runs after the catalog check and before push-monitor restore.
	// A test installs a temporary write-failure trigger on this connection. A stored
	// trigger changes the schema catalog, and the next open refuses it. Production
	// callers leave it nil.
	monitorRestorePrepare func(*Store) error
}

type Daemon struct {
	// computers is the node's computers topic of signed changes waits (#693).
	computers computersTopic
	// signedCalls counts the actions in flight of each signed session (#693 chunk 3).
	signedCalls       signedCalls
	remote            remoteRuntime
	link              linkRuntime
	release           string
	update            localUpdateCache
	store             *Store
	secret            string
	catalog           library.Catalog
	auth              *dashboardAuth
	dashboard         http.Handler
	started           time.Time
	lock              *os.File
	listeners         []net.Listener
	networkAddress    *DashboardAddress
	networkMu         sync.RWMutex
	networkInterfaces func() ([]net.Addr, error)
	networkServer     *http.Server
	networkStatus     *DashboardNetworkStatus
	networkListener   net.Listener
	servers           []*http.Server
	wg                sync.WaitGroup
	closeOnce         sync.Once
	closeErr          error
	errors            chan error
	stop              chan struct{}
	// root is the private state directory; launch runs the launcher for a dashboard start
	// (sprint chunk 09), replaced in tests.
	root   string
	launch func(ctx context.Context, args []string) ([]byte, error)
	// unfinished holds launch results whose audit update failed, by record ID; the
	// maintenance loop writes them when storage allows. A launch never runs again.
	launchMu          sync.Mutex
	unfinished        map[int64][2]string
	workNoticeSignal  chan struct{}
	logEvent          func(string, map[string]any)
	managedCycleGuide func(family string) string
	wakePass          func(context.Context) error // the real pass, injectable in loop tests
	// sweepMu keeps the maintenance sweep and koinon maintenance sweep from overlapping.
	sweepMu sync.Mutex

	// notices wakes the decision notice dispatcher (#746 chunk 02); a send never blocks.
	notices chan struct{}
}

func validAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	// Require literal loopback, so DNS, wildcard binds and URL authorities never
	// cause a connection to a different host.
	return ip != nil && ip.IsLoopback()
}

// gitResolveTimeout bounds the daemon's one lookup of its Git at start, inside the 20 seconds
// that install waits for the daemon to answer. A lookup that ends without a Git leaves the
// daemon on Git from PATH.
var gitResolveTimeout = 10 * time.Second

// resolveGit is the daemon's lookup of its Git; a test replaces it to see when Start runs it.
var resolveGit = platform.ResolveGit

func Start(c Config) (*Daemon, error) {
	catalog, err := library.Embedded(c.Release)
	if err != nil {
		return nil, err
	}
	if len(c.Listen) == 0 {
		c.Listen = Listeners(DefaultPort)
	}
	if len(c.Listen) > 2 {
		return nil, errors.New("at most two loopback listeners")
	}
	for _, address := range c.Listen {
		if !validAddress(address) {
			return nil, errors.New("listener must be a literal loopback address")
		}
	}
	root, err := platform.PrivateDir(c.StateDir)
	if err != nil {
		return nil, err
	}
	lock, err := platform.Lock(filepath.Join(root, "daemon.lock"))
	if err != nil {
		return nil, err
	}
	// The daemon finds its Git beside the rest of the start, and listens only after that, so
	// no request pays for the first lookup of the macOS Git shim (#811).
	// The lookup is read here, so a lookup that outlives a failed start reads no package state.
	resolved, lookup := make(chan struct{}), resolveGit
	go func() {
		defer close(resolved)
		ctx, cancel := context.WithTimeout(context.Background(), gitResolveTimeout)
		defer cancel()
		lookup(ctx)
	}()
	d := &Daemon{release: c.Release, update: localUpdateCache{self: recordSelfBinaryIdentity(c.Release), probe: c.LocalUpdate}, lock: lock, errors: make(chan error, 3), stop: make(chan struct{}), root: root, launch: runLauncher, catalog: catalog, workNoticeSignal: make(chan struct{}, 1), notices: make(chan struct{}, 1)}
	d.logEvent = c.LogEvent
	d.managedCycleGuide = c.ManagedCycleGuide
	d.remote.manager = remote.Manager{Adapter: c.Tailscale}
	if c.linkHooks != nil {
		c.linkHooks(&d.link)
	}
	defer func() {
		if err != nil {
			d.Close()
		}
	}()
	d.secret, err = loadSecret(root)
	if err != nil {
		return nil, err
	}
	d.store, err = openStore(root)
	if err != nil {
		return nil, err
	}
	d.started = d.store.now()
	d.store.library.catalog = catalog
	d.store.logEvent = c.LogEvent
	d.store.linkFence = d.boardFence
	d.store.noticeKick = d.noticeSignal
	d.store.secretCost = c.SecretCost
	// No tool call before this start is known, so the succession guard counts the start as one.
	d.store.calls.since = d.started.UnixMilli()
	d.store.observed.extras = d.store.openCodeActivity
	d.unfinished = map[int64][2]string{}
	// Record an unknown result for actions that a previous daemon did not finish recording.
	d.store.closeStartedAuditRuns(context.Background())
	if c.monitorRestorePrepare != nil {
		if err = c.monitorRestorePrepare(d.store); err != nil {
			return nil, err
		}
	}
	// Push-monitor restore is best effort and startup continues when it fails.
	// A readable row is reconciled into memory even if the prune write fails,
	// and that write leaves the settings row unchanged. An unreadable row stays
	// empty in memory and is not replaced by a later subscription write.
	if restoreErr := d.store.restoreMonitorSubscriptions(context.Background()); restoreErr != nil {
		if d.logEvent != nil {
			d.logEvent("monitor_restore_failed", map[string]any{"error": restoreErr.Error()})
		}
	}
	if cleanupErr := removeStaleVerdictPushDirs(root); cleanupErr != nil && d.logEvent != nil {
		d.logEvent("verdict_push_cleanup_failed", map[string]any{"error": cleanupErr.Error()})
	}
	d.store.wake.send = d.store.providerWake
	d.wakePass = d.store.wakeStep
	d.store.OnMemoryChange(func(string) { d.signalWorkNotices() })
	if d.auth, err = newDashboardAuth(func() time.Time { return d.store.now() }); err != nil {
		return nil, err
	}
	d.auth.store = d.store
	if d.dashboard, err = d.dashboardHandler(); err != nil {
		return nil, err
	}
	<-resolved
	for _, address := range c.Listen {
		network := "tcp4"
		host, _, _ := net.SplitHostPort(address)
		if net.ParseIP(host).To4() == nil {
			network = "tcp6"
		}
		var listener net.Listener
		listener, err = net.Listen(network, address)
		if err != nil {
			return nil, err
		}
		d.listeners = append(d.listeners, listener)
	}
	d.wg.Add(1)
	go d.maintainWork()
	d.wg.Add(1)
	go d.maintainWake()
	d.wg.Add(1)
	go d.maintainCycles()
	d.wg.Add(1)
	go d.maintainPaneWatch()
	d.wg.Add(1)
	go d.maintainGitHubMonitors()
	d.wg.Add(1)
	go d.maintainWorkNotices()
	d.wg.Add(1)
	go d.maintainOpenCodeContext()
	d.wg.Add(1)
	go d.maintainDeepSeekContext()
	d.startDashboardNetwork(net.InterfaceAddrs, net.Listen)
	d.wg.Add(1)
	go d.maintainRemote()
	for _, listener := range d.listeners {
		server := &http.Server{Handler: d.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
		d.servers = append(d.servers, server)
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				d.errors <- serveErr
			}
		}()
	}
	return d, nil
}

func (d *Daemon) Addresses() []string {
	result := []string{}
	for _, l := range d.listeners {
		result = append(result, l.Addr().String())
	}
	return result
}

func (d *Daemon) Errors() <-chan error { return d.errors }

func (d *Daemon) Close() error {
	d.closeOnce.Do(func() {
		close(d.stop)
		remoteCtx, remoteCancel := context.WithTimeout(context.Background(), 8*time.Second)
		d.closeErr = errors.Join(d.closeErr, d.shutdownRemote(remoteCtx))
		remoteCancel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, s := range d.servers {
			if err := s.Shutdown(ctx); err != nil {
				d.closeErr = errors.Join(d.closeErr, err, s.Close())
			}
		}
		for _, l := range d.listeners {
			l.Close()
		}
		if d.networkListener != nil {
			d.networkListener.Close()
		}
		d.wg.Wait()
		if d.store != nil {
			d.store.cycleWork.stop()
			d.store.closeWake()
			d.closeErr = errors.Join(d.closeErr, d.store.db.Close())
		}
		if d.lock != nil {
			d.closeErr = errors.Join(d.closeErr, platform.Unlock(d.lock))
		}
	})
	return d.closeErr
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(value)
}

func failure(w http.ResponseWriter, err error) {
	var work WorkRefusal
	if errors.As(err, &work) {
		status := http.StatusConflict
		if work.Code == "invalid_request" {
			status = http.StatusBadRequest
		}
		body := map[string]any{"ok": false, "code": work.Code, "error": work.Message}
		if work.Details != nil {
			body["details"] = work.Details
		}
		respond(w, status, body)
		return
	}
	var backoff SecretBackoff
	if errors.As(err, &backoff) {
		// The wait after failed checks of the maintainer secret (PDR 009, Decision 1).
		seconds := max(1, int64((backoff.Wait+time.Second-1)/time.Second))
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		respond(w, http.StatusTooManyRequests, map[string]any{"ok": false, "code": "maintainer_secret_backoff",
			"error":   "the daemon waits after repeated failed checks of the maintainer secret; try again after retry_after_seconds",
			"details": map[string]any{"retry_after_seconds": seconds, "retry_after": backoff.RetryAfter.UTC().Format(time.RFC3339)}})
		return
	}
	var conflict SessionConflict
	if errors.As(err, &conflict) {
		respond(w, http.StatusConflict, map[string]any{"ok": false, "code": "session_conflict", "details": map[string]any{"state": conflict.State, "fenced": conflict.Fenced}})
		return
	}
	var inactive InactiveRecipient
	if errors.As(err, &inactive) {
		respond(w, http.StatusConflict, map[string]any{"ok": false, "code": "recipient_inactive",
			"error": "the recipient session is expired or retired", "details": map[string]string{"reason": inactive.Reason}})
		return
	}
	var wait HolderWait
	if errors.As(err, &wait) {
		respond(w, http.StatusConflict, map[string]any{"ok": false, "code": ErrStaleHolder.Code,
			"error":   "this session does not hold that participant yet: its succession waits (details.succession); call again after details.retry_after_ms",
			"details": map[string]any{"succession": wait.Reason, "holder": wait.Holder, "retry_after_ms": wait.RetryAfterMS}})
		return
	}
	var refusal Refusal
	if errors.As(err, &refusal) {
		status := http.StatusConflict
		if refusal.Code == "invalid_request" {
			status = http.StatusBadRequest
		}
		respond(w, status, map[string]any{"ok": false, "code": refusal.Code, "error": refusal.Message})
		return
	}
	// A Tailscale diagnostic names its own code and next step, such as a Serve port that is
	// already in use (#788). It comes after the refusals, in the order of errorCode.
	var diagnostic *remote.Diagnostic
	if errors.As(err, &diagnostic) {
		respond(w, http.StatusConflict, map[string]any{"ok": false, "code": diagnostic.Code, "error": diagnostic.Next})
		return
	}
	var timeout RepositoryGitTimeout
	if errors.As(err, &timeout) {
		calls := []int64{}
		for _, call := range timeout.Calls {
			calls = append(calls, call.Milliseconds())
		}
		respond(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "code": "repository_git_timeout",
			"details": map[string]any{"calls_ms": calls, "limit_ms": repositoryGitTimeout.Milliseconds()}})
		return
	}
	status, code := plainError(err)
	// Do not return database paths, credentials or submitted session content.
	respond(w, status, map[string]any{"ok": false, "code": code})
}

// errorCode is the stable code of any store error, as failure reports it.
func errorCode(err error) string {
	var work WorkRefusal
	if errors.As(err, &work) {
		return work.Code
	}
	if errors.As(err, new(HolderWait)) {
		return ErrStaleHolder.Code
	}
	var refusal Refusal
	if errors.As(err, &refusal) {
		return refusal.Code
	}
	var diagnostic *remote.Diagnostic
	if errors.As(err, &diagnostic) {
		return diagnostic.Code
	}
	_, code := plainError(err)
	return code
}

func plainError(err error) (int, string) {
	status, code := http.StatusInternalServerError, "storage_error"
	switch {
	case errors.Is(err, ErrInvalid), errors.Is(err, library.ErrInvalidQuery):
		status, code = http.StatusBadRequest, "invalid_request"
	case errors.Is(err, library.ErrItemNotFound):
		status, code = http.StatusNotFound, "library_item_not_found"
	case errors.Is(err, ErrRepositoryGitUnavailable):
		status, code = http.StatusServiceUnavailable, "repository_git_unavailable"
	case errors.Is(err, ErrRepositoryGitTimeout):
		status, code = http.StatusServiceUnavailable, "repository_git_timeout"
	case errors.Is(err, ErrMissing):
		status, code = http.StatusNotFound, "session_not_found"
	case errors.Is(err, ErrConflict):
		status, code = http.StatusConflict, "session_conflict"
	case errors.Is(err, ErrPeerNotFound):
		status, code = http.StatusNotFound, "peer_not_found"
	case errors.Is(err, ErrAliasUnheld):
		status, code = http.StatusConflict, "alias_unheld"
	case errors.Is(err, ErrRecipientInactive):
		status, code = http.StatusConflict, "recipient_inactive"
	case errors.Is(err, ErrCallerInactive):
		status, code = http.StatusForbidden, "caller_inactive"
	case errors.Is(err, ErrAckBeyondLast):
		status, code = http.StatusConflict, "ack_beyond_last"
	case errors.Is(err, ErrMessageNotFound):
		status, code = http.StatusNotFound, "message_not_found"
	case errors.Is(err, ErrFixLoopFull):
		status, code = http.StatusConflict, "fix_loop_full"
	}
	return status, code
}

func decode(w http.ResponseWriter, r *http.Request, value any) error {
	return decodeLimit(w, r, value, 16384)
}

// decodeLimit bounds one route's request. A send carries a body of up to maxBody bytes,
// which JSON escaping can grow to six times its size.
func decodeLimit(w http.ResponseWriter, r *http.Request, value any, limit int64) error {
	if r.Header.Get("Content-Type") != "application/json" {
		return ErrInvalid
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(value); err != nil {
		return ErrInvalid
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return ErrInvalid
	}
	return nil
}

func (d *Daemon) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", func(w http.ResponseWriter, r *http.Request) {
		counts, err := d.store.Counts(r.Context())
		if err != nil {
			failure(w, err)
			return
		}
		storage, err := d.store.StorageStatus(r.Context())
		if err != nil {
			failure(w, err)
			return
		}
		wake, err := d.store.WakeHealth(r.Context())
		if err != nil {
			failure(w, err)
			return
		}
		retention, err := d.store.RetentionStatus(r.Context())
		if err != nil {
			failure(w, err)
			return
		}
		// koinon install --plan reads whether the maintainer secret is set (#551).
		secretSet, err := d.store.maintainerSecretSet(r.Context())
		if err != nil {
			failure(w, err)
			return
		}
		reply := map[string]any{"ok": true, "daemon": "running", "version": d.release, "pid": os.Getpid(), "listeners": d.Addresses(), "sessions": counts,
			"schema": schemaVersion, "storage": storage, "wake": wake, "retention": retention, "maintainer_secret_set": secretSet, "dashboard_network": d.dashboardNetworkStatus(r.Context())}
		if shrinks := d.store.WindowShrinks(); len(shrinks) > 0 {
			reply["window_shrinks"] = shrinks
		}
		respond(w, 200, reply)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		items, truncated, err := d.store.List(r.Context())
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "sessions": items, "truncated": truncated})
	})
	mux.HandleFunc("POST /v1/launches", func(w http.ResponseWriter, r *http.Request) {
		var target LaunchTarget
		// The nested list (MaxNested paths, each at most six times longer when escaped) may
		// exceed the ordinary limit.
		if err := decodeLimit(w, r, &target, 131072); err != nil {
			failure(w, err)
			return
		}
		id, err := d.store.CreateLaunch(r.Context(), target)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "launch_id": id})
	})
	mux.HandleFunc("POST /v1/launches/job", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			LaunchID string `json:"launch_id"`
			JobID    string `json:"job_id"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		if err := d.store.SetLaunchJob(r.Context(), request.LaunchID, request.JobID); err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /v1/launches/retire", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			LaunchID string `json:"launch_id"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		if err := d.store.RetireLaunch(r.Context(), request.LaunchID); err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /v1/sessions/register", func(w http.ResponseWriter, r *http.Request) {
		var request Registration
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		result, err := d.store.Register(r.Context(), request)
		if err != nil {
			failure(w, err)
			return
		}
		d.signalWorkNotices()
		respond(w, 200, map[string]any{"ok": true, "session": result, "renewal_seconds": d.store.Settings().RenewalSeconds})
	})
	for _, action := range []string{"renew", "retire"} {
		mux.HandleFunc("POST /v1/sessions/"+action, func(w http.ResponseWriter, r *http.Request) {
			var request Mutation
			if err := decode(w, r, &request); err != nil {
				failure(w, err)
				return
			}
			result, err := d.store.Mutate(r.Context(), request, action == "retire")
			if err != nil {
				failure(w, err)
				return
			}
			d.signalWorkNotices()
			respond(w, 200, map[string]any{"ok": true, "session": result, "renewal_seconds": d.store.Settings().RenewalSeconds})
		})
	}
	d.remoteRoutes(mux)
	d.linkRoutes(mux)
	d.messageRoutes(mux)
	d.memoryRoutes(mux)
	d.workRoutes(mux)
	d.observationRoutes(mux)
	d.cycleRoutes(mux)
	d.agyWitnessRoutes(mux)
	d.contextRoutes(mux)
	d.participantRoutes(mux)
	d.cleanupRoutes(mux)
	d.libraryRoutes(mux)
	d.roomRoutes(mux)
	d.decisionRoutes(mux)
	d.maintainerRoutes(mux)
	d.maintainerKeyRoutes(mux)
	d.signedRoutes(mux)
	d.maintainerSessionRoutes(mux)
	d.linkMaintainerRoutes(mux)
	mux.HandleFunc("POST /v1/dashboard/links", func(w http.ResponseWriter, r *http.Request) {
		if err := decode(w, r, &struct{}{}); err != nil {
			failure(w, err)
			return
		}
		token, err := d.auth.link()
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "path": "/dashboard/login?token=" + token, "expires_in": int(linkLifetime.Seconds()), "dashboard_network": d.dashboardNetworkStatus(r.Context())})
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The dashboard has its own login, host, origin and CSRF checks; a dashboard cookie
		// never reaches this API, which uses only bearer authentication and refuses browsers.
		if r.URL.Path == "/dashboard" || strings.HasPrefix(r.URL.Path, "/dashboard/") {
			d.dashboard.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Origin") != "" || !validAddress(r.Host) {
			respond(w, 403, map[string]any{"ok": false, "code": "foreign_origin"})
			return
		}
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") || subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(header, "Bearer ")), []byte(d.secret)) != 1 {
			respond(w, 401, map[string]any{"ok": false, "code": "unauthorized"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// GetStatus reads the daemon status.
func GetStatus(ctx context.Context, address, secret string) (json.RawMessage, error) {
	return Call(ctx, address, secret, "/v1/status", nil)
}

// ErrUnavailable reports that no daemon answered at the address.
var ErrUnavailable = errors.New("daemon unavailable")

// RefusedError carries the daemon's typed code for a refused request, and the bounded
// details of a work refusal, such as the holder of a conflicting claim.
type RefusedError struct {
	Code    string
	Details json.RawMessage
	// Message is the daemon's own text for the refusal, such as the field and rule that
	// an invalid request broke; empty when the daemon sent none.
	Message string
}

func (e RefusedError) Error() string {
	if e.Code == "repository_git_timeout" && len(e.Details) > 0 {
		return "daemon could not complete repository discovery: " + e.Code + " " + string(e.Details)
	}
	if e.Code == "repository_git_unavailable" || e.Code == "repository_git_timeout" {
		return "daemon could not complete repository discovery: " + e.Code
	}
	if e.Message != "" {
		return "daemon refused request: " + e.Code + ": " + e.Message
	}
	return "daemon refused request: " + e.Code
}

// Call sends one authenticated request: GET without a body, POST with one. It never uses
// environment proxies or follows a redirect with the secret. A request has 10 seconds, as the
// daemon's server gives it.
func Call(ctx context.Context, address, secret, path string, body any) (json.RawMessage, error) {
	return CallTimeout(ctx, address, secret, path, body, 10*time.Second)
}

// CallTimeout is Call with its own time limit, for a request that the daemon answers later,
// such as the long poll of the maintainer's change notices.
func CallTimeout(ctx context.Context, address, secret, path string, body any, timeout time.Duration) (json.RawMessage, error) {
	if body == nil {
		return callRaw(ctx, address, secret, path, nil, nil, timeout)
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return callRaw(ctx, address, secret, path, data, nil, timeout)
}

// CallEnvelope posts one signed envelope as it is, with a signed session's token when token is
// not empty (#693): the daemon checks the bytes that the client signed.
func CallEnvelope(ctx context.Context, address, secret, path string, envelope []byte, token string, timeout time.Duration) (json.RawMessage, error) {
	var header map[string]string
	if token != "" {
		header = map[string]string{MaintainerTokenHeader: token}
	}
	return callRaw(ctx, address, secret, path, envelope, header, timeout)
}

// callRaw makes one daemon request: a GET without a body, else a POST of the JSON body.
func callRaw(ctx context.Context, address, secret, path string, body []byte, header map[string]string, timeout time.Duration) (json.RawMessage, error) {
	if !validAddress(address) {
		return nil, ErrInvalid
	}
	method, reader := http.MethodGet, io.Reader(nil)
	if body != nil {
		method, reader = http.MethodPost, bytes.NewReader(body)
	}
	transport := &http.Transport{Proxy: nil}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := http.NewRequestWithContext(ctx, method, "http://"+address+path, reader)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+secret)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for name, value := range header {
		r.Header.Set(name, value)
	}
	response, err := client.Do(r)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer response.Body.Close()
	// An inbox page holds about one MiB of bodies, which JSON escaping can grow sixfold.
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxResponse || !json.Valid(data) {
		return nil, errors.New("invalid daemon response")
	}
	// A signed answer is the answer for its client in each status (#696): the signed tool passes
	// it on whole.
	if response.StatusCode != 200 && !signed.IsAnswer(data) {
		var refusal struct {
			Code    string          `json:"code"`
			Details json.RawMessage `json:"details"`
			Message string          `json:"error"`
		}
		if json.Unmarshal(data, &refusal) != nil || refusal.Code == "" || len(refusal.Code) > 64 {
			return nil, errors.New("daemon refused request")
		}
		if len(refusal.Message) > MaxRefusalMessage || !utf8.ValidString(refusal.Message) {
			refusal.Message = ""
		}
		return nil, RefusedError{Code: refusal.Code, Details: refusal.Details, Message: refusal.Message}
	}
	return data, nil
}

const maxResponse = 8 << 20

// MaxRefusalMessage bounds the refusal text that a client passes on.
const MaxRefusalMessage = 1024
