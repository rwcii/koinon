package core

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"math"
	"net/http"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/rwcii/koinon/internal/link"
)

// The dashboard (sprint chunk 08) is served on the daemon's loopback listeners under
// /dashboard/. Pages are rendered on the server; html/template escapes every value, so
// message bodies and other agent-supplied text stay data. The /v1/ API keeps its bearer
// check and its refusal of browser origins; neither credential authorizes the other path.

//go:embed web
var webFiles embed.FS

// authedSessionKey holds the login that authedLimit accepted for a request.
type authedSessionKey struct{}

// requestSession returns the request's accepted login, or authenticates it once.
func (d *Daemon) requestSession(r *http.Request) (string, bool) {
	if id, ok := r.Context().Value(authedSessionKey{}).(string); ok {
		return id, true
	}
	return d.auth.session(r)
}

var dashboardViews = []string{"attention", "teams", "sessions", "messages", "rooms", "decisions", "memory", "work", "health", "settings", "audit"}

// settingsData is the settings view: the values in force, the defaults and the time of
// the last change.
type settingsData struct {
	Current, Default Settings
	UpdatedAt        int64
	// Context is each family's context policy (#196); Modes are the selectable modes.
	Context      []ContextFamilyPolicy
	ModelContext []ContextModelPolicy
	Modes        []string
	Remote       *dashboardRemoteData
	// Link is the Computers section (#670).
	Link *LinkStatus
}

// loginData is the login page's reason, and whether it shows the secret form.
// viewFault reports whether a view's read failed in the daemon (storage, Git, a stored
// record that cannot be read or another server error) rather than on the request's query: an
// invalid query and every other refusal are the request's (#507).
func viewFault(err error) bool {
	var work WorkRefusal
	var refusal Refusal
	switch {
	case errors.As(err, &work):
		return daemonFaultCodes[work.Code]
	case errors.As(err, &refusal):
		return daemonFaultCodes[refusal.Code]
	}
	status, _ := plainError(err)
	return status >= http.StatusInternalServerError
}

// daemonFaultCodes are the refusal codes of a failure in the daemon's own storage or stored
// records, which no change to the request avoids.
var daemonFaultCodes = map[string]bool{"storage_error": true, "storage_blocked": true, "incompatible_store": true,
	"decision_unavailable": true, "identity_unavailable": true}

type loginData struct {
	Reason  string
	Form    bool
	Network bool
	Return  string
}

// loginFormLimit bounds a login form: a secret of MaintainerSecretMaxBytes, form-encoded.
const loginFormLimit = 4096

type dashboardPage struct {
	View         string
	Title        string
	CSRF         string
	Views        []string
	Data         any
	Now          time.Time
	Notice       string
	UpdateNotice *LocalUpdateNotice
	Back         string // the view's order and filters, which its action forms return to
	// Reload makes the refresh load the whole page once its list reads again: the fault page
	// has none of the view's actions or filters to keep (#507).
	Reload bool
	Host   string
	// Computer names this computer as its paired computers name it: the link name, or the
	// host name without a link (#800).
	Computer        string
	Remote          bool
	RemoteSessionID string
	SessionExpires  int64
	// AuthReason is why a remote page was refused, so the browser clears drafts after a
	// revocation that it sees only through a full page load (#673 review M8).
	AuthReason string
}

func dashboardTemplates() (map[string]*template.Template, error) {
	funcs := template.FuncMap{
		"namingReason":   NamingReason,
		"markdown":       renderMarkdown,
		"sprintMarkdown": renderSprintMarkdown,
		"ms": func(v int64) string {
			if v == 0 {
				return "—"
			}
			return time.UnixMilli(v).UTC().Format("2006-01-02 15:04:05Z")
		},
		"secs": func(v any) string {
			var f float64
			switch x := v.(type) {
			case float64:
				f = x
			case *float64:
				if x == nil {
					return "—"
				}
				f = *x
			default:
				return "—"
			}
			return time.Unix(0, int64(f*1e9)).UTC().Format("2006-01-02 15:04:05Z")
		},
		"unix": func(v int64) string {
			if v == 0 {
				return "—"
			}
			return time.Unix(v, 0).UTC().Format("2006-01-02 15:04:05Z")
		},
		"list": func(values ...string) []string { return values },
		"decisionCard": func(page dashboardPage, item DecisionItem, lookup bool) decisionCard {
			return decisionCard{page, item, lookup}
		},
		// anyWork reports whether a page of stores lists at least one work item.
		"anyWork": func(stores []StoreSummary) bool {
			for _, s := range stores {
				if len(s.Work) > 0 {
					return true
				}
			}
			return false
		},
		"pct": func(used, limit int64) string {
			if limit <= 0 {
				return "—"
			}
			return strconv.FormatFloat(100*float64(used)/float64(limit), 'f', 1, 64) + "%"
		},
		"tokens": func(v *ObservedValue) string {
			if v.UsedPercent != nil {
				// Truncate to tenths (trimming ".0") so 39.6% never rounds up to 40%
				// against a 40% trigger threshold (#920).
				floored := math.Floor(*v.UsedPercent*10) / 10
				label := strings.TrimSuffix(strconv.FormatFloat(floored, 'f', 1, 64), ".0") + "% used"
				if v.UsedTokens != nil && v.LimitTokens != nil {
					label += fmt.Sprintf(" (input tokens: %d, reported window: %d tokens)", *v.UsedTokens, *v.LimitTokens)
				}
				return label
			}
			if v.UsedTokens == nil || v.LimitTokens == nil {
				return "no token usage"
			}
			text := strconv.FormatInt(*v.UsedTokens, 10) + " of " + strconv.FormatInt(*v.LimitTokens, 10) + " tokens"
			if *v.LimitTokens > 0 {
				text += " (" + strconv.FormatFloat(100*float64(*v.UsedTokens)/float64(*v.LimitTokens), 'f', 0, 64) + "%)"
			}
			return text
		},
	}
	layout, err := template.New("layout.html").Funcs(funcs).ParseFS(webFiles, "web/layout.html", "web/remote.html")
	if err != nil {
		return nil, err
	}
	result := map[string]*template.Template{}
	for _, view := range append([]string{"login", "fault", "pair"}, dashboardViews...) {
		t, err := template.Must(layout.Clone()).ParseFS(webFiles, "web/"+view+".html")
		if err != nil {
			return nil, err
		}
		result[view] = t
	}
	return result, nil
}

func (d *Daemon) dashboardHandler() (http.Handler, error) {
	pages, err := dashboardTemplates()
	if err != nil {
		return nil, err
	}
	static, err := fs.Sub(webFiles, "web/static")
	if err != nil {
		return nil, err
	}
	render := func(w http.ResponseWriter, r *http.Request, status int, page dashboardPage) {
		var out bytes.Buffer
		name := "page"
		if r.URL.Query().Get("fragment") == "1" {
			name = "list"
		}
		page.Views, page.Now = dashboardViews, d.store.now()
		page.Host, _ = os.Hostname()
		if page.View == "decisions" {
			page.Computer = d.computerName(page.Host)
			// The board names its computer, so that a verdict is given on this computer's
			// card and not on a card that another computer's board shows (#800).
			page.Title = "Decisions on " + page.Computer
		}
		page.Remote = remoteOrigin(r) != ""
		if page.Remote {
			if token, ok := d.requestSession(r); ok {
				info := d.auth.sessionInfo(token)
				page.RemoteSessionID = info.ID
				page.SessionExpires = info.ExpiresAt
			}
		}
		page.Back = backField(page.View, r.URL.Query())
		if page.CSRF != "" {
			code := r.URL.Query().Get("notice")
			page.Notice = notice(code)
			if code == "bulk_partial" {
				items := r.URL.Query()["refused"]
				if d.auth.validRefusal(items, r.URL.Query().Get("refused_sig")) {
					if text := bulkPartialNotice(items); text != "" {
						page.Notice = text
					}
				}
			}
			page.UpdateNotice = d.localUpdateNotice(r.Context())
		}
		// A decision action's notice shows inline on the card it changed, when the page shows it.
		if board, ok := page.Data.(decisionsData); ok && board.cardShown() {
			code := r.URL.Query().Get("notice")
			board.CardNotice, page.Notice = page.Notice, ""
			board.CardRefused = !decisionAccepted(code)
			page.Data = board
		}
		if err := pages[page.View].ExecuteTemplate(&out, name, page); err != nil {
			http.Error(w, "dashboard render failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		w.Write(out.Bytes())
	}
	// refuse shows the login page with its reason, and the secret form when a maintainer
	// secret is set (PDR 009, Decision 2).
	refuse := func(w http.ResponseWriter, r *http.Request, status int, reason string) {
		target := dashboardReturn(r.URL.RequestURI())
		if r.URL.Path == "/dashboard/login" {
			target = dashboardReturn(r.URL.Query().Get("return"))
		}
		if target == "" {
			target = dashboardReturn(r.PostForm.Get("return"))
		}
		form, _ := d.store.maintainerSecretSet(r.Context())
		render(w, r, status, dashboardPage{View: "login", Title: "Not signed in", AuthReason: w.Header().Get("X-Koinon-Auth-Reason"),
			Data: loginData{Reason: reason, Form: form, Network: networkDashboard(r) || remoteOrigin(r) != "", Return: target}})
	}
	// authedLimit requires a live login session and, for a state-changing request, its
	// CSRF token; it reads a form body of at most limit bytes.
	authedLimit := func(limit int64, next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			id, ok := d.auth.session(r)
			if !ok {
				w.Header().Set("X-Koinon-Auth-Reason", d.auth.remoteRejectionReason(r))
				refuse(w, r, http.StatusUnauthorized, "login")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				// Form encoding can triple the back field that each action form carries.
				r.Body = http.MaxBytesReader(w, r.Body, limit+int64(len("&back="))+3*backLimit)
				parsed := r.ParseForm() == nil
				token := r.Header.Get(dashboardCSRF)
				if token == "" && parsed {
					token = r.PostForm.Get("csrf")
				}
				if !d.auth.validCSRF(id, token) {
					refuse(w, r, http.StatusForbidden, "csrf")
					return
				}
				if !parsed {
					refuse(w, r, http.StatusBadRequest, "request")
					return
				}
			}
			// Each action's audit record names the dashboard as its origin (PDR 009, Decision 4).
			// The request keeps its login, so the handler does not authenticate again (#673 review M4).
			next(w, r.WithContext(context.WithValue(withOrigin(r.Context(), "dashboard"), authedSessionKey{}, id)), id)
		}
	}
	authed := func(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
		return authedLimit(actionFormLimit, next)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /dashboard/static/", http.StripPrefix("/dashboard/static/", http.FileServerFS(static)))
	// signedIn sets the login cookie and opens the board. The cookie lasts as long as the
	// login can, so a browser restart keeps it (#435).
	signedIn := func(w http.ResponseWriter, r *http.Request, id string) {
		lifetime := sessionAbsolute
		if remoteOrigin(r) != "" {
			info := d.auth.sessionInfo(id)
			lifetime = time.Duration(max(int64(1000), info.ExpiresAt-d.auth.now().UnixMilli())) * time.Millisecond
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName(r), Value: id, Path: "/dashboard/", MaxAge: int(lifetime.Seconds()),
			HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: networkDashboard(r) || remoteOrigin(r) != ""})
		target := dashboardReturn(r.PostForm.Get("return"))
		if target == "" {
			target = "/dashboard/sessions"
			if remoteOrigin(r) != "" {
				target = "/dashboard/attention"
			}
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
	d.dashboardPairRoutes(mux, authed, signedIn, render)
	d.dashboardDeviceRoutes(mux, authed)
	mux.HandleFunc("GET /dashboard/session", authed(func(w http.ResponseWriter, r *http.Request, id string) {
		info := d.auth.sessionInfo(id)
		respond(w, 200, map[string]any{"csrf": d.auth.csrf(id), "session_id": info.ID, "expires_at": info.ExpiresAt, "server_time": d.store.now().UnixMilli()})
	}))
	mux.HandleFunc("GET /dashboard/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			// A HEAD request, such as a link preview, never uses the token.
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !r.URL.Query().Has("token") {
			refuse(w, r, http.StatusOK, "")
			return
		}
		id, ok, err := d.auth.login(r.URL.Query().Get("token"))
		if err != nil {
			http.Error(w, "login failed", http.StatusInternalServerError)
			return
		}
		if !ok {
			refuse(w, r, http.StatusUnauthorized, "link")
			return
		}
		signedIn(w, r, id)
	})
	// A login with the maintainer secret (PDR 009, Decision 2). The outer checks require a
	// literal loopback Host and this origin; no login exists yet to derive a CSRF token from.
	mux.HandleFunc("POST /dashboard/login", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, loginFormLimit)
		if r.ParseForm() != nil {
			refuse(w, r, http.StatusBadRequest, "request")
			return
		}
		id, err := d.passwordLogin(r.Context(), r.PostForm.Get("secret"), dashboardClient(r))
		var backoff SecretBackoff
		switch {
		case err == nil:
			signedIn(w, r, id)
		case errors.As(err, &backoff):
			w.Header().Set("Retry-After", retryAfter(backoff, d.auth.now()))
			refuse(w, r, http.StatusTooManyRequests, "backoff")
		case errors.Is(err, ErrSecretInvalid):
			refuse(w, r, http.StatusUnauthorized, "secret")
		case errors.Is(err, ErrRemoteCapacity):
			http.Error(w, "Signed-in device limit reached. Open Settings → Signed-in remote devices on the host or in a signed-in browser and forget a device, then try again.", http.StatusConflict)
		case errors.Is(err, ErrSecretUnset):
			refuse(w, r, http.StatusUnauthorized, "unset")
		default:
			http.Error(w, "login failed", http.StatusInternalServerError)
		}
	})
	mux.HandleFunc("POST /dashboard/logout", authed(func(w http.ResponseWriter, r *http.Request, id string) {
		if err := d.auth.logout(id); err != nil {
			http.Error(w, err.Error(), 503)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName(r), Value: "", Path: "/dashboard/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: networkDashboard(r) || remoteOrigin(r) != ""})
		refuse(w, r, http.StatusOK, "logout")
	}))
	d.dashboardActions(mux, authedLimit)
	d.dashboardRemoteRoutes(mux, authed, pages)
	d.dashboardAccessRoutes(mux, authed)

	d.dashboardAttentionRoutes(mux, authed)
	d.dashboardLinkRoutes(mux, authed)
	mux.HandleFunc("GET /dashboard/{$}", authed(func(w http.ResponseWriter, r *http.Request, _ string) {
		target := "/dashboard/sessions"
		if remoteOrigin(r) != "" {
			target = "/dashboard/attention"
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}))
	// The spoken alert's read of the waiting items (#553).
	mux.HandleFunc("GET /dashboard/waiting", authed(func(w http.ResponseWriter, r *http.Request, _ string) {
		d.dashboardWaiting(w, r)
	}))
	for _, view := range dashboardViews {
		mux.HandleFunc("GET /dashboard/"+view, authed(func(w http.ResponseWriter, r *http.Request, id string) {
			data, err := d.dashboardData(r, view)
			if err != nil && viewFault(err) {
				// A daemon fault is not the request's: the page says so with 500, and the
				// daemon log names the cause (#507). The page keeps the navigation and its
				// refresh, which loads the whole view again once the read works.
				if d.logEvent != nil && r.Context().Err() == nil {
					d.logEvent("dashboard_view_failed", map[string]any{"view": view, "error": err.Error()})
				}
				render(w, r, http.StatusInternalServerError, dashboardPage{View: "fault", Title: strings.ToUpper(view[:1]) + view[1:],
					CSRF: d.auth.csrf(id), Reload: true})
				return
			}
			if err != nil {
				refuse(w, r, http.StatusBadRequest, "request")
				return
			}
			if settings, ok := data.(settingsData); ok && r.URL.Query().Get("fragment") != "1" && (r.URL.Query().Get("remote_status") == "1" || r.URL.Query().Get("remote_setup") == "1") {
				remoteData := d.dashboardRemoteState(r.Context(), r.URL.Query().Get("remote_setup") == "1", d.auth.csrf(id))
				remoteData.OnRemote = remoteOrigin(r) != ""
				settings.Remote = &remoteData
				data = settings
			}
			render(w, r, http.StatusOK, dashboardPage{View: view, Title: strings.ToUpper(view[:1]) + view[1:], CSRF: d.auth.csrf(id), Data: data})
		}))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dashboardHeaders(w)
		origin := r.Header.Get("Origin")
		scheme := "http://"
		expectedHost := r.Host
		if networkDashboard(r) || remoteOrigin(r) != "" {
			scheme = "https://"
			expectedHost = dashboardHTTPSAuthority(expectedHost)
			if strings.HasPrefix(origin, "https://") {
				origin = "https://" + dashboardHTTPSAuthority(strings.TrimPrefix(origin, "https://"))
			}
		}
		switch {
		case !networkDashboard(r) && remoteOrigin(r) == "" && !dashboardHost(r):
			http.Error(w, "foreign host", http.StatusForbidden)
		case origin != "" && origin != scheme+expectedHost:
			http.Error(w, "foreign origin", http.StatusForbidden)
		case r.Method != http.MethodGet && r.Method != http.MethodHead && origin == "":
			http.Error(w, "missing origin", http.StatusForbidden)
		default:
			mux.ServeHTTP(w, r)
		}
	}), nil
}

type sessionRow struct {
	Session
	Work        []SessionWork
	Observed    map[string]SessionView
	Participant *Participant
	Cycle       contextRow
	// Fence is the address, host and pane the page shows, so a later plain renewal does
	// not make Enable refuse (#907). It is a hash; the host and pane stay in the store.
	Fence string
}

// contextRow is a session's context-cycle state as the dashboard shows it (#196): its
// Enable, its family mode and threshold, and the trigger's reason, with the ages of the
// context source and of its confirmation. It holds no native epoch, host or pane.
type contextRow struct {
	Enable                ContextEnable
	CarryPending          bool // active managed cycle is carrying Enable to this successor (#926)
	Mode                  string
	Threshold             int64
	ThresholdSource       string
	Model                 string
	ProbeTimedOut         bool
	Available             bool   // the family's adapter can run this session's cycle (its Probe)
	Unavailable           string // Probe's fixed reason when it cannot
	UnavailableStep       string // the action that removes that reason, such as the install command, or ""
	Pickup                string // the pickup skill that the cycle enters (koinon-pickup)
	Eligible              bool
	Reason                string
	SourceAge, ConfirmAge int64 // seconds; -1 when unknown
	// Managed is the session's current or newest managed cycle (#196, chunk 02), as its
	// requester or successor: stage, deadline, reason and event history, no private value.
	Managed *CycleView
	// Dialog is the native dialog that the managed cycle waits on and that the adapter does
	// not answer itself: the maintainer's response applies only to this dialog.
	Dialog         *CycleDialog
	DialogTimedOut bool
	// DraftBlocks is draftBlockedText while the requester's handoff cycle waits on text in
	// its input box, else "" (#711).
	DraftBlocks string
	// Subagents is, for a Claude requester at waiting_ready, the count of its background
	// subagents running since the request, "unknown" when they cannot all be read, else ""
	// (#467).
	Subagents string
	// CreatedSession is, for a host-less cycle (DeepSeek, #514), the session that its reset
	// created, and HarnessOrigin the harness's loopback web origin, where the person can open
	// it: the harness has no record of the session that a browser shows.
	CreatedSession, HarnessOrigin string
}

// contextRowOf selects a session's trigger state from the stored policy and evidence. It
// writes nothing and marks no latch.
func (s *Store) contextRowOf(session Session, enable ContextEnable, now int64) contextRow {
	return s.contextRowWithCycles(context.Background(), session, enable, now, nil, contextCycleProbe)
}

func (s *Store) contextRowWithCycles(ctx context.Context, session Session, enable ContextEnable, now int64, page *dashboardCycles, probeSession func(*Store, context.Context, Key) CycleProbe) contextRow {
	k := Key{session.Family, session.ID}
	policy, thresholdSource, observedModel := s.sessionContextPolicyWithSource(k, enable, now)
	evidence := s.contextEvidence(k)
	// Take the read-time clock after reading evidence so a status-line refresh arriving
	// between listing start and contextEvidence does not look future-dated (#910).
	rowNow := max(now, s.now().UnixMilli())
	s.observed.mu.Lock()
	latched := s.latches.latched(k, evidence, policy.Threshold)
	s.observed.mu.Unlock()
	probeTimedOut := probeSession == nil
	probe := CycleProbe{Reason: "probe_timeout"}
	if !probeTimedOut {
		probe = probeSession(s, withDashboardCycles(ctx, page), k)
	}
	available := probe.Reason == ""
	var conflict, awaiting bool
	if page != nil {
		conflict = page.conflict
		retry, ok := page.kept[k]
		awaiting = ok && retry.revision == enable.Revision && (evidence.Epoch == "" || evidence.Epoch == retry.epoch)
	} else {
		conflict, _ = overwatchNameHeld(ctx, s.db)
		awaiting, _ = awaitingRead(ctx, s.db, k, enable.Revision, evidence.Epoch)
	}
	eligible, reason := SelectContextTrigger(ContextTriggerInput{Active: session.State == "active", Enabled: enable.Enabled, Policy: policy,
		CycleAvailable: available, OverwatchConflict: conflict, Evidence: evidence, Now: rowNow, LatchedEpoch: latched, AwaitingRead: awaiting})
	row := contextRow{Enable: enable, Mode: policy.Mode, Threshold: policy.Threshold, ThresholdSource: thresholdSource, Model: observedModel,
		ProbeTimedOut: probeTimedOut, Available: available, Unavailable: probe.Reason,
		UnavailableStep: probe.Step, Pickup: probe.Entry, Eligible: eligible, Reason: reason, SourceAge: -1, ConfirmAge: -1}
	if evidence.Found {
		row.SourceAge, row.ConfirmAge = max(0, rowNow-evidence.SourceAt)/1000, max(0, rowNow-evidence.ConfirmedAt)/1000
	}
	var selected dashboardCycleRow
	if page != nil {
		selected = page.rows[k]
	} else if cycles, err := cyclesWhere(ctx, s.db, `family=? AND (session_id=? OR successor_id=?) ORDER BY created_at DESC LIMIT 1`,
		session.Family, session.ID, session.ID); err == nil && len(cycles) > 0 {
		selected.cycle = cycles[0]
	} else if session.State == "active" && !enable.Enabled {
		if pending, err := s.pendingCarryCycle(ctx, s.db, k, now); err == nil && pending != nil {
			selected = dashboardCycleRow{cycle: *pending, pending: true}
		}
	}

	cycle := selected.cycle
	if cycle.ID == "" {
		return row
	}
	row.CarryPending = selected.pending
	role := "requester"
	if cycle.SessionID != session.ID {
		role = "successor"
	}
	var view CycleView
	if page != nil {
		view = page.view(cycle, role)
	} else {
		var err error
		view, err = cycle.view(ctx, s.db, role)
		if err != nil {
			return row
		}
	}
	row.Managed = &view
	if role == "requester" {
		blocked := ""
		if page != nil {
			blocked = page.blocked[k]
		} else if waiting, err := draftBlockedCycles(ctx, s.db); err == nil {
			blocked = waiting[k]
		}
		if blocked == view.ID {
			row.DraftBlocks = draftBlockedText
		}
		if view.State == cycleWaitingReady && cycle.Family == "claude" {
			row.Subagents = "unknown"
			if probeTimedOut {
				return row
			}
			requested := cycle.CreatedAt
			known := true
			if page != nil {
				found := false
				for _, e := range view.Events {
					if e.Stage == cycleWaitingReady && strings.HasPrefix(e.Reason, "not_idle.") {
						if !found || e.At > requested {
							requested = e.At
							found = true
						}
					}
				}
			} else {
				var err error
				requested, err = cycleRequestedAt(ctx, s.db, cycle)
				known = err == nil
			}
			if known {
				var target CycleTarget
				if page != nil {
					target = s.cycleTargetFromPage(ctx, cycle, page)
				} else {
					target = s.cycleTarget(ctx, cycle)
				}
				if n, err := claudeRunningSubagents(target, requested); err == nil {
					row.Subagents = strconv.Itoa(n)
				}
			}
		}
	}
	if _, hostless := cycleAdapterOf(cycle.Family).(HostlessAdapter); !selected.pending && hostless && cycle.SuccessorEpoch != "" {
		row.CreatedSession = cycle.SuccessorEpoch
		if probeTimedOut {
			return row
		}
		// Only a valid loopback origin is shown, as the wake would use it.
		var target CycleTarget
		if page != nil {
			target = s.cycleTargetFromPage(ctx, cycle, page)
		} else {
			target = s.cycleTarget(ctx, cycle)
		}
		if t := target; t.deepSeek != nil {
			if u, _, err := deepSeekDestination(ctx, t.deepSeek.DSHURL); err == nil {
				row.HarnessOrigin = u.Scheme + "://" + u.Host
			}
		}
	}
	if view.State == cycleWaitingPrompt && !probeTimedOut {
		// A pickup's prompt wait can show no dialog between two (#520).
		var (
			dialog CycleDialog
			err    error
		)
		if page != nil {
			dialog, err = s.cycleDialogFromPage(ctx, cycle, page)
		} else {
			dialog, err = s.CycleDialogOf(ctx, view.ID)
		}
		if err == nil && dialog.Digest != "" {
			row.Dialog = &dialog
		}
	}
	return row
}

type sessionsData struct {
	Rows          []sessionRow
	WindowShrinks []WindowShrink
	Search        string
	// Status is the status filter shown ("" is all); the counts stay totals under it.
	Status string
	Counts map[string]int64
	// Family is the family filter shown ("" is all families), and Families each family's
	// count in the whole store (#718).
	Family   string
	Families []FamilyCount
	Sort     dashboardSort
	Next     string
	// Computers are the receivers of paired computers, one group each (#670).
	Computers []remoteGroup
}

// remoteGroup is one paired computer's receivers from its last directory.
type remoteGroup struct {
	Computer  string
	SeenAt    int64
	Stale     bool
	Truncated bool
	Rows      []Peer
}

// remoteGroups groups the remote rows by computer, in pair order.
func remoteGroups(rows []Peer) []remoteGroup {
	var groups []remoteGroup
	for _, r := range rows {
		if n := len(groups); n == 0 || groups[n-1].Computer != r.Computer {
			groups = append(groups, remoteGroup{Computer: r.Computer, SeenAt: r.SeenAt, Stale: r.Stale, Truncated: r.DirectoryTruncated})
		}
		groups[len(groups)-1].Rows = append(groups[len(groups)-1].Rows, r)
	}
	return groups
}

type messagesData struct {
	Recipient    string
	RecipientKey *Key
	Peers        []peerOption
	AllPeers     bool
	Messages     []MessageRecord
	Sort         dashboardSort
	Next         string
}

type auditData struct {
	Records []AuditRecord
	Sort    dashboardSort
	Next    string
}

type storesData struct {
	Stores []StoreSummary
	Sort   dashboardSort
	Next   string
}

type healthData struct {
	Started       time.Time
	Revision      string
	Schema        int
	Listeners     []string
	Sessions      map[string]int64
	WindowShrinks []WindowShrink
	Storage       StorageStatus
	Sweep         map[string]any
	Wake          map[string]any
	Retention     RetentionStatus
	Update        *LocalUpdateNotice
}

// dashboardData reads one view's state. Every query is bounded and read-only.
func (d *Daemon) dashboardData(r *http.Request, view string) (any, error) {
	ctx, q, path := r.Context(), r.URL.Query(), "/dashboard/"+view
	switch view {
	case "attention":
		id, _ := d.requestSession(r)
		return d.store.attentionWithTarget(ctx, d.attentionBrowser(id), remoteOrigin(r), q.Get("fix_loop_repo"), q.Get("fix_loop_key"))
	case "teams":
		return d.store.dashboardTeams(ctx, q)
	case "sessions":
		order, err := parseSort(&sessionSort, path, q, viewFilters["sessions"]...)
		if err != nil {
			return nil, err
		}
		sessions, next, err := d.store.dashboardSessions(ctx, order, q.Get("q"), q.Get("status"), q.Get("family"))
		if err != nil {
			return nil, err
		}
		claims, err := d.store.sessionClaims(ctx)
		if err != nil {
			return nil, err
		}
		participants, _, err := d.store.Participants(ctx)
		if err != nil {
			return nil, err
		}
		byAddress := make(map[string]*Participant, len(participants))
		for i := range participants {
			byAddress[participants[i].Address] = &participants[i]
		}
		// Observations of ended sessions are dropped here too, whatever page is shown.
		active, err := d.store.activeKeys(ctx)
		if err != nil {
			return nil, err
		}
		d.store.forget(active)
		// Pulled observations share one short budget, so unreachable agents cannot stall the page.
		pull, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		counts, err := d.store.Counts(ctx)
		if err != nil {
			return nil, err
		}
		families, err := d.store.familyCounts(ctx)
		if err != nil {
			return nil, err
		}
		enables, err := d.store.contextEnables(ctx)
		if err != nil {
			return nil, err
		}
		pins, err := d.store.sessionHostPins(ctx)
		if err != nil {
			return nil, err
		}
		cycles, err := d.store.dashboardCycles(ctx, sessions, enables, pins)
		if err != nil {
			return nil, err
		}
		now := d.store.now().UnixMilli()
		result := sessionsData{Rows: make([]sessionRow, 0, len(sessions)), WindowShrinks: d.store.WindowShrinks(), Search: q.Get("q"), Status: q.Get("status"), Counts: counts,
			Family: q.Get("family"), Families: families, Sort: order, Next: next,
			Computers: remoteGroups(d.remoteRows())}
		for _, s := range sessions {
			result.Rows = append(result.Rows, sessionRow{Session: s, Work: claims[s.Family+":"+s.ID], Observed: d.store.sessionObservations(pull, s), Participant: byAddress[s.Address],
				Fence: sessionFence(s.Address, pins[Key{s.Family, s.ID}])})
		}
		for i, row := range d.store.dashboardContextRows(ctx, sessions, enables, now, &cycles) {
			result.Rows[i].Cycle = row
		}
		return result, nil
	case "rooms":
		return d.roomsView(ctx, q)
	case "messages":
		order, err := parseSort(&messageSort, path, q, viewFilters["messages"]...)
		if err != nil {
			return nil, err
		}
		result := messagesData{Recipient: q.Get("to"), AllPeers: q.Get("peers") == "all", Sort: order}
		if result.Peers, err = d.store.dashboardPeerOptions(ctx, result.AllPeers); err != nil {
			return nil, err
		}
		var recipient *Key
		if result.Recipient != "" {
			if recipient, err = d.store.sessionByName(ctx, result.Recipient); err != nil {
				return result, nil
			}
			result.RecipientKey = recipient
		}
		result.Messages, result.Next, err = d.store.dashboardMessages(ctx, recipient, order)
		return result, err
	case "settings":
		at, err := d.store.settingsUpdatedAt(ctx)
		var linkState *LinkStatus
		if q.Get("fragment") != "1" {
			linkState = d.dashboardLinkState(ctx)
		}
		return settingsData{Current: d.store.Settings(), Default: DefaultSettings, UpdatedAt: at, Context: d.store.ContextPolicy(),
			ModelContext: d.store.ContextModelPolicies(),
			Modes:        []string{ContextObserve, ContextNativeCompaction, ContextHandoffCycle}, Link: linkState}, err
	case "decisions":
		return d.store.dashboardDecisions(ctx, q)
	case "audit":
		order, err := parseSort(&auditSort, path, q)
		if err != nil {
			return nil, err
		}
		records, next, err := d.store.dashboardAudit(ctx, order)
		return auditData{Records: records, Sort: order, Next: next}, err
	case "memory":
		// Sort links keep the selected store and its filters.
		order, err := parseSort(&storeSort, path, q, viewFilters["memory"]...)
		if err != nil {
			return nil, err
		}
		stores, next, err := d.store.dashboardMemory(ctx, order)
		if err != nil {
			return nil, err
		}
		selected, err := d.selectedEntries(ctx, q)
		return memoryData{storesData: storesData{Stores: stores, Sort: order, Next: next}, Selected: selected}, err
	case "work":
		// Stores page by repository; the sort orders the work rows in each store.
		after := q.Get("after")
		q.Del("after")
		// Sort links keep the lifecycle filter and the open item.
		order, err := parseSort(&workSort, path, q, viewFilters["work"]...)
		if err != nil {
			return nil, err
		}
		lifecycle := q.Get("lifecycle")
		if !workLifecycles[lifecycle] {
			return nil, ErrInvalid
		}
		stores, next, err := d.store.dashboardWork(ctx, after, lifecycle, order)
		if err != nil {
			return nil, err
		}
		data := workData{storesData: storesData{Stores: stores, Sort: order, Next: next}, Lifecycle: lifecycle}
		if data.Open, err = d.openItem(ctx, q); err != nil {
			return nil, err
		}
		if data.Key, err = formKey(); err != nil {
			return nil, err
		}
		// The deadline leaves a minute of the idempotency horizon for the submission.
		data.Deadline = int64(d.store.clock() + d.store.limits().idemTTL - 60)
		all, err := d.store.storeList(ctx, "", -1)
		for _, item := range all {
			data.Repositories = append(data.Repositories, item.Repository)
		}
		return data, err
	default:
		counts, err := d.store.Counts(ctx)
		if err != nil {
			return nil, err
		}
		storage, err := d.store.StorageStatus(ctx)
		if err != nil {
			return nil, err
		}
		sweep, err := d.store.workMaintenanceStatus(ctx, "")
		if err != nil {
			return nil, err
		}
		wake, err := d.store.WakeHealth(ctx)
		if err != nil {
			return nil, err
		}
		retention, err := d.store.RetentionStatus(ctx)
		if err != nil {
			return nil, err
		}
		return healthData{Started: d.started, Revision: buildRevision(), Schema: schemaVersion, Listeners: d.Addresses(),
			Sessions: counts, WindowShrinks: d.store.WindowShrinks(), Storage: storage, Sweep: sweep, Wake: wake, Retention: retention,
			Update: d.localUpdateNotice(ctx)}, nil
	}
}

// buildRevision is the VCS revision the binary was built from, when the build recorded it.
func buildRevision() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				return setting.Value
			}
		}
	}
	return "unknown"
}

// computerName is this computer's link name, or host when it has none or the link state
// cannot be read (#800).
func (d *Daemon) computerName(host string) string {
	d.link.mu.Lock()
	s, err := link.ReadState(d.root)
	d.link.mu.Unlock()
	if err == nil && s.Name != "" {
		return s.Name
	}
	return host
}
