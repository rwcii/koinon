package core

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Dashboard login (sprint chunk 08). A one-time link from the bearer API, or the maintainer
// secret (PDR 009), starts a browser session. Local/API sessions remain in memory;
// remote bearer hashes and their fixed deadlines persist in private SQLite.
// The CSRF token is derived from the session bearer with a per-start key,
// so it needs no storage of its own.

const (
	dashboardCookie = "koinon_dashboard"
	dashboardCSRF   = "X-Koinon-CSRF"
	linkLifetime    = 60 * time.Second
	// Local browser and maintainer-token logins allow a day idle (#435).
	// Remote browser logins have a fixed 48-hour window; local/API limits stay unchanged.
	sessionIdle       = 24 * time.Hour
	remoteSessionIdle = 48 * time.Hour
	sessionAbsolute   = 7 * 24 * time.Hour
	maxLoginLinks     = 8
	maxDashboardLogin = 16
)

// dashboardSession is one login. client is "dashboard" for a browser login and "mcp:NAME"
// for a maintainer token (PDR 009, Decision 3): a cookie opens only a browser login, a token
// only its own client's, and each maintainer action takes its via from client.
type dashboardSession struct {
	created, used time.Time
	client        string
	// key is the authorization of a signed session (#693): its client is key:CLIENT, and it
	// ends when the key's authorization ends.
	key *MaintainerKey
}

type dashboardAuth struct {
	store              *Store
	denied             map[[32]byte]string
	denyAllRemote      bool
	pendingRevocations map[string]string
	// invalidRemote names the stored remote session rows that failed their checks.
	invalidRemote []string
	authReason    string
	storeHealth   string
	lastPhone     int64
	mu            sync.Mutex
	now           func() time.Time
	csrfKey       []byte
	links         map[[32]byte]time.Time
	tickets       map[[32]byte]remoteTicket
	sessions      map[[32]byte]*dashboardSession
	// gate orders the maintainer secret's checks and changes (PDR 009).
	gate secretGate
}

func newDashboardAuth(now func() time.Time) (*dashboardAuth, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return &dashboardAuth{denied: map[[32]byte]string{}, storeHealth: "healthy", now: now, csrfKey: key, links: map[[32]byte]time.Time{}, tickets: map[[32]byte]remoteTicket{}, sessions: map[[32]byte]*dashboardSession{},
		gate: secretGate{mu: make(chanMutex, 1)}}, nil
}

func randomToken() (string, error) {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

// tokenHash accepts only the 64-hex form that randomToken produces.
func tokenHash(token string) ([32]byte, bool) {
	if len(token) != 64 {
		return [32]byte{}, false
	}
	if _, err := hex.DecodeString(token); err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(token)), true
}

// link issues a one-time login token. At most maxLoginLinks stay outstanding; a new link
// drops the one that expires first.
func (a *dashboardAuth) link() (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", err
	}
	hash, _ := tokenHash(token)
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for h, expires := range a.links {
		if !now.Before(expires) {
			delete(a.links, h)
		}
	}
	for len(a.links) >= maxLoginLinks {
		var oldest [32]byte
		var first time.Time
		for h, expires := range a.links {
			if first.IsZero() || expires.Before(first) {
				oldest, first = h, expires
			}
		}
		delete(a.links, oldest)
	}
	a.links[hash] = now.Add(linkLifetime)
	return token, nil
}

// login consumes a link token and starts a session. A used, expired or unknown token
// starts nothing.
func (a *dashboardAuth) login(token string) (string, bool, error) {
	hash, ok := tokenHash(token)
	if !ok {
		return "", false, nil
	}
	a.mu.Lock()
	expires, found := a.links[hash]
	delete(a.links, hash)
	now := a.now()
	a.mu.Unlock()
	if !found || !now.Before(expires) {
		return "", false, nil
	}
	id, err := a.start("dashboard")
	return id, err == nil, err
}

// start begins a login session for client, after a link or the maintainer secret, and
// returns its ID. Browser logins and maintainer tokens share the limits: at most
// maxDashboardLogin stay, and a new one drops the oldest.
func (a *dashboardAuth) start(client string) (string, error) {
	id, err := randomToken()
	if err != nil {
		return "", err
	}
	sessionHash, _ := tokenHash(id)
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.HasPrefix(client, "remote:") {
		if err := a.startRemoteLocked(sessionHash, strings.TrimPrefix(client, "remote:")); err != nil {
			return "", err
		}
	} else {
		a.startLocked(sessionHash, client)
	}
	return id, nil
}

// startLocked inserts a freshly generated session while the caller holds mu. QR
// redemption uses it in the same critical section as consuming its ticket.
func (a *dashboardAuth) startLocked(sessionHash [32]byte, client string) {
	now := a.now()
	a.prune(now)
	for len(a.sessions) >= maxDashboardLogin {
		var oldest [32]byte
		var first time.Time
		for h, s := range a.sessions {
			if first.IsZero() || s.created.Before(first) {
				oldest, first = h, s.created
			}
		}
		delete(a.sessions, oldest)
	}
	a.sessions[sessionHash] = &dashboardSession{created: now, used: now, client: client}
}

// endAll ends every login and maintainer token, when the maintainer secret changes. A signed
// session does not depend on the secret; it ends with its key's authorization (endKey).
func (a *dashboardAuth) endAll() {
	a.mu.Lock()
	for h, s := range a.sessions {
		if s.key == nil {
			delete(a.sessions, h)
		}
	}
	clear(a.tickets)
	_ = a.revokeRemoteLocked("", "password_changed")
	a.mu.Unlock()
}

func (a *dashboardAuth) prune(now time.Time) {
	for h, s := range a.sessions {
		idle := sessionIdle
		if strings.HasPrefix(s.client, "remote:") {
			idle = remoteSessionIdle
		}
		absolute := sessionAbsolute
		if strings.HasPrefix(s.client, "remote:") {
			absolute = remoteSessionLifetime
		}
		if !now.Before(s.used.Add(idle)) || !now.Before(s.created.Add(absolute)) {
			delete(a.sessions, h)
		}
	}
}

// cookieName is the login cookie of the port in the request's Host. Browsers do not separate
// cookies by port, so each board opened under one loopback IP, such as a local daemon and a
// tunnel to another computer's daemon, keeps its own login (#454). A remote login is named
// after the HTTPS port of its origin for the same reason: two daemons served on one tailnet
// name, such as an installed Koinon on 443 and a second one on 8444, keep their own logins.
func cookieName(r *http.Request) string {
	if origin := remoteOrigin(r); origin != "" {
		return remoteCookieName(origin)
	}
	_, port, _ := net.SplitHostPort(r.Host)
	if networkDashboard(r) {
		if port == "" {
			port = "443"
		} else if n, err := strconv.Atoi(port); err == nil {
			port = strconv.Itoa(n)
		}
	}
	return dashboardCookie + "_" + port
}

// remoteCookieName is koinon_remote_dashboard_PORT for an https origin; the default port is 443.
func remoteCookieName(origin string) string {
	port := "443"
	if u, err := url.Parse(origin); err == nil && u.Port() != "" {
		port = u.Port()
	}
	return "koinon_remote_dashboard_" + port
}

// session checks the request's cookie and records its use. It returns the session ID.
func (a *dashboardAuth) session(r *http.Request) (string, bool) {
	cookie, err := r.Cookie(cookieName(r))
	if err != nil {
		return "", false
	}
	hash, ok := tokenHash(cookie.Value)
	if !ok {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if origin := remoteOrigin(r); origin != "" && a.store != nil {
		return cookie.Value, a.remoteSessionLocked(hash, origin)
	}
	a.prune(now)
	s, found := a.sessions[hash]
	if !found || s.client != dashboardClient(r) {
		return "", false
	}
	s.used = now
	return cookie.Value, true
}

// token checks a maintainer token and records its use. It returns the client that the token
// was issued to, "mcp:NAME"; a browser login's ID is no token.
func (a *dashboardAuth) token(id string) (string, bool) {
	hash, ok := tokenHash(id)
	if !ok {
		return "", false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	a.prune(now)
	s, found := a.sessions[hash]
	if !found || !strings.HasPrefix(s.client, "mcp:") {
		return "", false
	}
	s.used = now
	return s.client, true
}

// live reports whether a maintainer token is still in force, without recording a use: a
// waiting changes request checks it while it waits.
func (a *dashboardAuth) live(id string) bool {
	hash, ok := tokenHash(id)
	if !ok {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(a.now())
	s, found := a.sessions[hash]
	return found && strings.HasPrefix(s.client, "mcp:")
}

func (a *dashboardAuth) logout(id string) error {
	hash, ok := tokenHash(id)
	if !ok {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sessions[hash]; s != nil && !strings.HasPrefix(s.client, "remote:") {
		delete(a.sessions, hash)
		return nil
	}
	a.denied[hash] = "device_revoked"
	if a.store == nil {
		delete(a.sessions, hash)
		return nil
	}
	sessions, err := a.readRemoteLocked()
	if err != nil {
		a.storeHealth = "unavailable"
		if a.pendingRevocations == nil {
			a.pendingRevocations = map[string]string{}
		}
		a.pendingRevocations["hash:"+hex.EncodeToString(hash[:])] = "device_revoked"
		return ErrRevocationIncomplete
	}
	for _, s := range sessions {
		if s.Hash == hex.EncodeToString(hash[:]) {
			return a.revokeRemoteLocked(s.ID, "device_revoked")
		}
	}
	return nil
}

func (a *dashboardAuth) csrf(id string) string {
	mac := hmac.New(sha256.New, a.csrfKey)
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}

// refusalMACPurpose derives the refusal MAC key from the dashboard key. The refusal
// list does not use the CSRF key, so a session token cannot authenticate a notice.
const refusalMACPurpose = "koinon-dashboard-refusal"

func (a *dashboardAuth) refusalKey() []byte {
	mac := hmac.New(sha256.New, a.csrfKey)
	mac.Write([]byte(refusalMACPurpose))
	return mac.Sum(nil)
}

// signRefusal covers the whole refusal list. Each item is length-prefixed, so the
// boundary between items does not depend on the item text.
func (a *dashboardAuth) signRefusal(items []string) string {
	mac := hmac.New(sha256.New, a.refusalKey())
	var n [8]byte
	binary.BigEndian.PutUint64(n[:], uint64(len(items)))
	mac.Write(n[:])
	for _, item := range items {
		binary.BigEndian.PutUint64(n[:], uint64(len(item)))
		mac.Write(n[:])
		mac.Write([]byte(item))
	}
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *dashboardAuth) validRefusal(items []string, sig string) bool {
	if sig == "" || len(items) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a.signRefusal(items)), []byte(sig)) == 1
}

func (a *dashboardAuth) validCSRF(id, token string) bool {
	return subtle.ConstantTimeCompare([]byte(a.csrf(id)), []byte(token)) == 1
}

// dashboardHost reports whether the request names a literal loopback IP with a port, such as
// 127.0.0.1:47671 or [::1]:47671. A name such as localhost is refused, which defeats DNS
// rebinding (ADR 001, Decision 4). The port need not be the listener's, so an SSH tunnel on
// another local port works (#407); a rebinding page arrives under a name, never a literal IP.
func dashboardHost(r *http.Request) bool {
	_, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		return false
	}
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0 && validAddress(r.Host)
}

// dashboardHeaders apply to every dashboard response, refusals included.
func dashboardHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' blob:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Set("X-Content-Type-Options", "nosniff")
	// same-origin, not no-referrer: under no-referrer a browser sends "Origin: null" with every
	// POST, also to this origin, and the origin check refuses every action form.
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
}

// A remote login is bound to the configured external origin, even if a cookie value is
// copied into another surface's cookie. The origin comes only from listener configuration.
func dashboardClient(r *http.Request) string {
	if origin := remoteOrigin(r); origin != "" {
		return "remote:" + origin
	}
	return "dashboard"
}

func (a *dashboardAuth) endRemote() { _ = a.revokeRemote("", "remote_disabled") }

// startSigned begins a signed maintainer session for an authorization (#693; Decision 5.1 of
// the signed maintainer contract), with the limits of a maintainer token.
func (a *dashboardAuth) startSigned(key MaintainerKey) (string, error) {
	id, err := randomToken()
	if err != nil {
		return "", err
	}
	hash, _ := tokenHash(id)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.startLocked(hash, "key:"+key.Client)
	a.sessions[hash].key = &key
	return id, nil
}

// signedToken checks a signed session's token and records its use. It returns the session's
// authorization.
func (a *dashboardAuth) signedToken(id string) (MaintainerKey, bool) {
	hash, ok := tokenHash(id)
	if !ok {
		return MaintainerKey{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	a.prune(now)
	s, found := a.sessions[hash]
	if !found || s.key == nil {
		return MaintainerKey{}, false
	}
	s.used = now
	return *s.key, true
}

// endKey ends the signed sessions of a key, when its authorization is removed or replaced.
func (a *dashboardAuth) endKey(keyID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for h, s := range a.sessions {
		if s.key != nil && s.key.KeyID == keyID {
			delete(a.sessions, h)
		}
	}
}
