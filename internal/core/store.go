package core

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rwcii/koinon/internal/link"
	"github.com/rwcii/koinon/internal/platform"
	"modernc.org/sqlite"
)

var ErrInvalid = errors.New("invalid request")
var ErrMissing = errors.New("session not found")
var ErrConflict = errors.New("session revision or lifecycle conflict")
var ErrRepositoryGitUnavailable = errors.New("repository discovery cannot execute Git")
var ErrRepositoryGitTimeout = errors.New("repository discovery Git command timed out")

// RepositoryGitTimeout is ErrRepositoryGitTimeout with the time that each Git call of the
// request took, in order, so that a refusal shows which call was slow (#410).
type RepositoryGitTimeout struct{ Calls []time.Duration }

func (e RepositoryGitTimeout) Error() string { return ErrRepositoryGitTimeout.Error() }
func (e RepositoryGitTimeout) Unwrap() error { return ErrRepositoryGitTimeout }

// repositoryTimeoutAfter puts the times of the earlier successful calls before those of a timeout.
func repositoryTimeoutAfter(err error, earlier ...time.Duration) error {
	var timeout RepositoryGitTimeout
	if !errors.As(err, &timeout) {
		return err
	}
	return RepositoryGitTimeout{append(earlier, timeout.Calls...)}
}

// SessionConflict is ErrConflict for a renewal of a session that is no longer active, with
// its state (expired or retired) and whether a holder change fenced it, so that a client can
// tell an expiry during an outage from a retirement or a fence (#283), whatever revision the
// renewal named.
type SessionConflict struct {
	State  string
	Fenced bool
}

func (e SessionConflict) Error() string        { return ErrConflict.Error() + ": the session is " + e.State }
func (e SessionConflict) Is(target error) bool { return target == ErrConflict }

type Session struct {
	Family       string          `json:"family"`
	ID           string          `json:"id"`
	Repository   string          `json:"repository"`
	Directory    string          `json:"directory"`
	WakeTarget   json.RawMessage `json:"wake_target"`
	RegisteredAt int64           `json:"registered_at"`
	RenewedAt    int64           `json:"renewed_at"`
	ExpiresAt    int64           `json:"expires_at"`
	RetiredAt    int64           `json:"retired_at"`
	// PurgeAt is the time of the maintainer's purge mark (#216), or 0.
	PurgeAt  int64  `json:"purge_at,omitempty"`
	Revision int64  `json:"revision"`
	State    string `json:"state"`
	Name     string `json:"name"`
	// Alias is the participant address that the session holds while it is active.
	Alias string `json:"alias,omitempty"`
	// Subagent marks a sub-agent session, which never holds an alias.
	Subagent bool `json:"subagent,omitempty"`
	// Role, from the session's launch, selects its participant: its family, repository
	// and role. Address is that participant's address, held or not; HoldsAddress says
	// whether this session holds it. Conflict lists the qualifying sessions' peer names
	// while the participant has no holder because more than one qualifies.
	Role         string   `json:"role,omitempty"`
	Address      string   `json:"address,omitempty"`
	HoldsAddress bool     `json:"holds_address,omitempty"`
	Conflict     []string `json:"conflict,omitempty"`
	// Fenced says that the session was replaced as its participant's holder: it registers
	// with its peer name only and never takes the participant again unless the maintainer
	// chooses it (chunk 03).
	Fenced bool `json:"fenced,omitempty"`
	// Succession is the session's last succession result (chunk 04).
	Succession *Succession `json:"succession,omitempty"`
	// HostHolder says that another active session of this session's host process holds a
	// participant address, such as the current thread of a Codex host after /clear. That
	// session names the host's terminal. Only registration and renewal replies set it.
	HostHolder bool `json:"host_holder,omitempty"`
	// Liveness is the evidence that keeps the session while its agent runs: "host" for a
	// launched session with a host record, or "none". HostVerifiedAt is when the daemon
	// last read that host as running, in daemon Unix milliseconds (#249).
	Liveness       string `json:"liveness,omitempty"`
	HostVerifiedAt int64  `json:"host_verified_at,omitempty"`
}

type Registration struct {
	Family     string          `json:"family"`
	ID         string          `json:"id"`
	Repository string          `json:"repository"`
	Directory  string          `json:"directory"`
	WakeTarget json.RawMessage `json:"wake_target,omitempty"`
	TTLSeconds int64           `json:"ttl_seconds"`
	LaunchID   string          `json:"launch_id,omitempty"`
	// Ancestors are the caller's process and its ancestors, nearest first; a foreground
	// launch admits the caller only when its host process is among them.
	Ancestors []int `json:"ancestors,omitempty"`
	Subagent  bool  `json:"subagent,omitempty"`
	// Tmux is the tmux socket and pane that hold the session's host process, when koinon
	// mcp found them. ToolCall says that the session's own tool call caused this
	// registration; only such a registration can take the participant from its holder.
	Tmux     *TmuxPane `json:"tmux,omitempty"`
	ToolCall bool      `json:"tool_call,omitempty"`
	// Clear says that the Codex host's SessionStart hook reported this thread as the one it
	// shows after /clear, at the thread's first turn (#275). It needs ToolCall.
	Clear bool `json:"clear,omitempty"`
}

type Mutation struct {
	Family     string `json:"family"`
	ID         string `json:"id"`
	IfRevision int64  `json:"if_revision"`
	TTLSeconds int64  `json:"ttl_seconds"`
}

type Store struct {
	db *sql.DB
	// logEvent writes a daemon log event, or is nil outside a daemon.
	logEvent func(string, map[string]any)
	// linkFence returns the paired computers for one decision board write and the release
	// of its fence (#746); nil outside a daemon. See boardFence.
	linkFence func(context.Context) (boardPairs, func())
	// noticeKick wakes the daemon's notice dispatcher after a commit that queued a notice; it
	// never blocks and takes no lock. nil outside a daemon.
	noticeKick func()
	// root is the state directory; the decision deep archive writes its log files there.
	root      string
	decisions decisionState
	now       func() time.Time
	storage   storage
	memory    memoryState
	work      workState
	// observed and openCode hold session observations, memory-only (sprint chunk 08).
	observed            observations
	openCode            openCodeCache
	wake                wakeState
	paneWatch           paneWatchState
	monitor             monitorState
	wakeSignal          chan struct{}
	cycleSignal         chan struct{}
	pendingWakes        atomic.Bool
	activeCycles        atomic.Bool
	wakeActiveInterval  time.Duration
	wakeIdleInterval    time.Duration
	cycleActiveInterval time.Duration
	cycleIdleInterval   time.Duration
	paneWatchInterval   time.Duration

	// Sessions page caches and slots bound dashboard-only live reads (#1089).
	dashboardRollouts    dashboardRolloutCache
	dashboardProbeSlots  chan struct{}
	dashboardDialogSlots chan struct{}

	// agyWitness holds the agy cycles' host-linked conversation reports, memory-only (#512).
	agyWitness agyWitnessState
	// openCodeContext holds the last OpenCode context reading recorded per session (#513).
	openCodeContext openCodeContextState
	// cycleWork runs the asynchronous cycle pickups (#513).
	cycleWork cycleWorkers
	// deepSeekContext holds the last DeepSeek context reading recorded per session (#514).
	deepSeekContext openCodeContextState
	// retention holds the last retention sweep's results (#216).
	retention retentionState
	// calls holds each session's last tool call; processStart reads a host process's start
	// time (chunk 04).
	calls        toolCalls
	processStart func(int) (int64, error)
	// processParents reads the whole process table; processParent reads one process's
	// parent, for an ancestry walk that reads only its own steps (#758).
	processParents func() (map[int]int, error)
	processParent  func(int) (int, error)
	processCommand func(int) (string, []string, error)
	// processEnvironment reads one variable of a host process (a Claude host's config root).
	processEnvironment func(pid int, name string) (string, error)
	// tmux runs one command on the tmux server at a socket (the Grok wake, #254) with the
	// session's recorded tmux executable, or tmux on PATH when it has none (#418).
	tmux func(ctx context.Context, executable, socket string, args ...string) (string, error)
	// processGroups reads each process's group and terminal; codexPane enables the Codex
	// pane wake, on Linux and macOS (#275).
	processGroups func() (map[int]platform.ProcessGroup, error)
	// secretCost is the PBKDF2 iteration count of a new maintainer secret key; 0 uses
	// secretIterations. Tests lower it.
	secretCost int
	codexPane  bool
	// processStartTime reads when a process started on the wall clock: a Codex host's MCP
	// servers (#275).
	processStartTime func(int) (time.Time, error)
	// pickupWrite runs between a pickup report's read and its write: a test records a
	// concurrent stage change there (#389).
	pickupWrite func()
	// alive holds when the liveness sweep last read each session's host as running (#249).
	alive liveness
	// settings holds the session timing values in force (#249).
	settings settingsState
	library  libraryState
	// contextPolicy holds the family context policy in force (#196); latches remembers
	// selected crossings per native epoch; shrinks tracks Claude effective-window shrinks (#911).
	contextPolicy contextPolicyState
	latches       contextLatches
	shrinks       windowShrinkTracker
	// paneSeen holds what each unfinished cycle's last pane inspection saw, for the reason of
	// a stage timeout (#417).
	paneSeen paneSeen
	// compactChoices holds the caught-up mark that each waiting compaction chose its input on
	// (#564).
	compactChoices compactChoices
}

func openStore(root string) (*Store, error) { return openStoreFile(root, "state.sqlite3") }

// orderedConnector runs its pragmas in their listed order on each new connection of the
// registered driver. The driver's _pragma parameter sorts its values, which runs
// journal_mode and auto_vacuum before locking_mode: an existing database then gets a
// shared-memory file (#355).
type orderedConnector struct {
	driver.Connector
	pragmas []string
}

func (c orderedConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	for _, pragma := range c.pragmas {
		if _, err := conn.(driver.ExecerContext).ExecContext(ctx, "PRAGMA "+pragma, nil); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

// openStoreFile opens the state database file name in root; an import stages its
// database under another name and renames it into place (sprint chunk 11).
func openStoreFile(root, name string) (*Store, error) {
	path := filepath.Join(root, name)
	f, err := platform.OpenPrivate(path, os.O_RDWR|os.O_CREATE)
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		f, err := platform.OpenPrivate(path+suffix, os.O_RDONLY)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	}
	// Exclusive locking keeps the log index in process memory, so no shared-memory file
	// exists, also when an existing database opens again; page size and incremental
	// auto-vacuum must precede the first table.
	connector, err := sqlite.NewConnector((&url.URL{Scheme: "file", Path: path}).String())
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(orderedConnector{Connector: connector, pragmas: []string{
		"locking_mode(EXCLUSIVE)", "page_size(4096)", "auto_vacuum(INCREMENTAL)", "busy_timeout(5000)",
		"journal_mode(WAL)", "synchronous(FULL)", "cache_spill(0)", "temp_store(MEMORY)",
		fmt.Sprintf("max_page_count(%d)", defaultMaxPages)}})
	db.SetMaxOpenConns(1)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return nil, err
	}
	if version < 0 || version > schemaVersion {
		db.Close()
		return nil, errors.New("unsupported Go state schema")
	}
	// Check the catalog as found. An upgrade also validates the catalog it writes.
	if err := checkCatalog(db, version); err != nil {
		db.Close()
		return nil, err
	}
	if version < schemaVersion {
		var links []migrationLink
		if version > 0 && version < 40 {
			// The reconciliation of schema 40 reads the paired computers. A missing link file is
			// no pair; an unreadable one stops the open before the migration, so the one-time
			// reconciliation is never skipped.
			st, err := link.ReadState(root)
			if err != nil {
				db.Close()
				return nil, err
			}
			links = append(links, migrationLink{pairs: pairRefs(st), now: time.Now().UnixMilli()})
		}
		if err := migrate(db, version, schemaVersion, links...); err != nil {
			db.Close()
			return nil, err
		}
		// A table rebuild frees the old table's pages; return them before the first
		// write, so the page count that every ceiling reads holds only live pages.
		if _, err := db.Exec("PRAGMA incremental_vacuum"); err != nil {
			db.Close()
			return nil, err
		}
		if err := checkCatalog(db, schemaVersion); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := configure(db); err != nil {
		db.Close()
		return nil, err
	}
	if err := checkFormat(db, path); err != nil {
		db.Close()
		return nil, err
	}
	if err := platform.SyncDir(root); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, root: root, now: time.Now, storage: storage{path: path, maxPages: defaultMaxPages}, processStart: platform.ProcessStart,
		processParents: platform.ProcessParents, processParent: platform.ProcessParent, processCommand: platform.ProcessCommand,
		processEnvironment: platform.ProcessEnvironment, tmux: runTmux,
		processGroups: platform.ProcessGroups,
		codexPane:     runtime.GOOS == "linux" || runtime.GOOS == "darwin", processStartTime: platform.ProcessStartTime,
		dashboardProbeSlots: make(chan struct{}, 16), dashboardDialogSlots: make(chan struct{}, 8),
		wakeSignal:  make(chan struct{}, 1),
		cycleSignal: make(chan struct{}, 1)}
	if err := s.loadContextPolicy(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err := s.loadSettings(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// configure reads back every setting the storage bound depends on. A database created
// before incremental auto-vacuum is converted once; any other mismatch refuses it.
func configure(db *sql.DB) error {
	var vacuum int
	if err := db.QueryRow("PRAGMA auto_vacuum").Scan(&vacuum); err != nil {
		return err
	}
	if vacuum != 2 {
		if _, err := db.Exec("PRAGMA auto_vacuum=INCREMENTAL"); err != nil {
			return err
		}
		if _, err := db.Exec("VACUUM"); err != nil {
			return err
		}
	}
	for _, c := range []struct{ pragma, want string }{
		{"locking_mode", "exclusive"}, {"journal_mode", "wal"}, {"page_size", "4096"}, {"auto_vacuum", "2"},
		{"cache_spill", "0"}, {"temp_store", "2"}, {"synchronous", "2"}, {"max_page_count", fmt.Sprint(defaultMaxPages)},
	} {
		var got string
		if err := db.QueryRow("PRAGMA " + c.pragma).Scan(&got); err != nil {
			return err
		}
		if got != c.want {
			return fmt.Errorf("unsupported_runtime: %s is %s, not %s", c.pragma, got, c.want)
		}
	}
	return nil
}

// checkFormat refuses a database whose header schema format is not 4. Claim controls
// overwrite 0/1 flags in place, and only format 4 stores those integers in equal-size
// records that need no new page (docs/WORK-ITEMS-GO-STORAGE.md).
func checkFormat(db *sql.DB, path string) error {
	// The header is read from the file, so the log is checkpointed into it first.
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	header := make([]byte, 48)
	if _, err := io.ReadFull(f, header); err != nil {
		return err
	}
	if format := binary.BigEndian.Uint32(header[44:48]); format != 4 {
		return fmt.Errorf("unsupported_runtime: database schema format is %d, not 4", format)
	}
	return nil
}

const schemaVersion = 44

// workItemsV16Columns are the work item columns before schema 17, which its rebuild copies.
const workItemsV16Columns = `store,work_id,revision,lifecycle,title,criteria,non_goals,proposed_assignee,created_at,created_consumer,
	first_start_revision,scope_revision,progress_epoch,last_progress_at,progress_deadline,progress,checkpoint,next_artifact,blocker,
	last_writer,last_generation,last_lease_expires,lease_expired,outcome,reason,references_json,finished_at,expires_at,latest_seq,proposed_role`

// workItemsTable is the schema 17 work item table. A reported item holds the 0/1 credit
// that funds its verdict (docs/WORK-ITEMS-GO-STORAGE.md); report_actor is the reporting
// native session's digest.
const workItemsTable = `CREATE TABLE work_items (store TEXT NOT NULL, work_id TEXT NOT NULL CHECK (length(work_id)=32),
	revision INTEGER NOT NULL CHECK (revision>0),
	lifecycle TEXT NOT NULL CHECK (lifecycle IN ('open','active','blocked','reported','finished')),
	verdict_credit INTEGER NOT NULL DEFAULT 0 CHECK (verdict_credit IN (0,1)),
	report_seq INTEGER, verdict_seq INTEGER, verdict TEXT CHECK (verdict IN ('accepted','rejected')),
	report_consumer TEXT NOT NULL DEFAULT '', report_actor TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL, criteria TEXT NOT NULL, non_goals TEXT NOT NULL, proposed_assignee TEXT,
	created_at REAL NOT NULL, created_consumer TEXT NOT NULL, first_start_revision INTEGER,
	scope_revision INTEGER NOT NULL CHECK (scope_revision>0),
	progress_epoch INTEGER NOT NULL DEFAULT 0 CHECK (progress_epoch>=0), last_progress_at REAL,
	progress_deadline REAL, progress TEXT NOT NULL DEFAULT '', checkpoint TEXT NOT NULL DEFAULT '',
	next_artifact TEXT NOT NULL DEFAULT '', blocker TEXT NOT NULL DEFAULT '', last_writer TEXT,
	last_generation INTEGER, last_lease_expires REAL,
	lease_expired INTEGER NOT NULL DEFAULT 0 CHECK (lease_expired IN (0,1)),
	outcome TEXT CHECK (outcome IN ('completed','withdrawn')), reason TEXT NOT NULL DEFAULT '',
	references_json TEXT NOT NULL DEFAULT '[]', finished_at REAL, expires_at REAL,
	latest_seq INTEGER NOT NULL CHECK (latest_seq>0), proposed_role TEXT NOT NULL DEFAULT '',
	CHECK ((lifecycle='finished' AND outcome IS NOT NULL AND finished_at IS NOT NULL AND expires_at IS NOT NULL)
		OR (lifecycle<>'finished' AND outcome IS NULL AND finished_at IS NULL AND expires_at IS NULL)),
	CHECK ((lifecycle='reported') = (verdict_credit=1)),
	CHECK (lifecycle<>'reported' OR report_seq IS NOT NULL),
	PRIMARY KEY (store, work_id))`

// workEventsTable is the schema 17 work event table, with the report and verdict kinds.
const workEventsTable = `CREATE TABLE work_events (store TEXT NOT NULL, seq INTEGER NOT NULL CHECK (seq>0), work_id TEXT NOT NULL,
	revision INTEGER NOT NULL CHECK (revision>0),
	kind TEXT NOT NULL CHECK (kind IN ('created','proposed','edited','started','updated','released',
		'finished','progress-overdue','lease-expired','reported','accepted','rejected')),
	payload TEXT NOT NULL, actor TEXT NOT NULL DEFAULT '', PRIMARY KEY (store, seq))`

// migrationLink is what the 39 to 40 step reads besides the database: the computers paired
// when the store opens, and the time. A reference catalog migrates with none.
type migrationLink struct {
	pairs []linkPairRef
	now   int64
}

// migrate brings the state schema from version to target in one transaction, so a crash
// leaves either the old or the new schema. Each step starts from the version before it.
func migrate(db *sql.DB, version, target int, links ...migrationLink) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if version < 1 && target >= 1 {
		if _, err := tx.Exec(`CREATE TABLE sessions (
			family TEXT NOT NULL, id TEXT NOT NULL, repository TEXT NOT NULL,
			directory TEXT NOT NULL, wake_target TEXT NOT NULL,
			registered_at INTEGER NOT NULL, renewed_at INTEGER NOT NULL,
			expires_at INTEGER NOT NULL, retired_at INTEGER NOT NULL DEFAULT 0,
			revision INTEGER NOT NULL, PRIMARY KEY (family,id)
		)`); err != nil {
			return err
		}
	}
	if version < 2 && target >= 2 {
		// Version 2: daemon-held names, inboxes and delivery state (sprint chunk 03).
		// Peer names and aliases share one namespace, so a peer name never equals an alias.
		if _, err := tx.Exec(`
			ALTER TABLE sessions ADD COLUMN last_seq INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE sessions ADD COLUMN acked_through INTEGER NOT NULL DEFAULT 0;
			CREATE TABLE names (
				name TEXT PRIMARY KEY, kind TEXT NOT NULL CHECK (kind IN ('peer','alias')),
				family TEXT NOT NULL, session_id TEXT NOT NULL DEFAULT '',
				repository TEXT NOT NULL DEFAULT '', holder_id TEXT NOT NULL DEFAULT ''
			);
			CREATE UNIQUE INDEX names_peer ON names(family, session_id) WHERE kind='peer';
			CREATE UNIQUE INDEX names_alias ON names(family, repository) WHERE kind='alias';
			CREATE TABLE messages (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				recipient_family TEXT NOT NULL, recipient_id TEXT NOT NULL, seq INTEGER NOT NULL,
				sender_family TEXT NOT NULL, sender_id TEXT NOT NULL, sender_name TEXT NOT NULL,
				body TEXT NOT NULL, created_at INTEGER NOT NULL,
				delivery_state TEXT NOT NULL DEFAULT 'waiting'
					CHECK (delivery_state IN ('waiting','notified','uncertain','failed')),
				delivery_reason TEXT NOT NULL DEFAULT '', delivery_updated_at INTEGER NOT NULL,
				UNIQUE (recipient_family, recipient_id, seq)
			);
			CREATE INDEX messages_sender ON messages(sender_family, sender_id, id);
		`); err != nil {
			return err
		}
		// Sessions recorded by schema 1 get their names now.
		rows, err := tx.Query(`SELECT family,id,repository,directory FROM sessions ORDER BY registered_at,family,id`)
		if err != nil {
			return err
		}
		type key struct{ family, id, repository, directory string }
		var existing []key
		for rows.Next() {
			var k key
			if err := rows.Scan(&k.family, &k.id, &k.repository, &k.directory); err != nil {
				rows.Close()
				return err
			}
			existing = append(existing, k)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		now := time.Now().UnixMilli()
		for _, k := range existing {
			if err := assignNamesSchema2(context.Background(), tx, now, k.family, k.id, k.repository, k.directory); err != nil {
				return err
			}
		}
	}
	if version < 3 && target >= 3 {
		// Version 3: private launch targets (sprint chunk 10).
		if _, err := tx.Exec(`CREATE TABLE launches (
			id TEXT PRIMARY KEY, family TEXT NOT NULL, directory TEXT NOT NULL,
			target TEXT NOT NULL, created_at INTEGER NOT NULL
		)`); err != nil {
			return err
		}
	}
	if version < 4 && target >= 4 {
		// Version 4: one memory store per Git common directory (sprint chunk 06). Every table
		// is keyed by the repository the daemon records for a session.
		if _, err := tx.Exec(`
			CREATE TABLE memory_stores (repository TEXT PRIMARY KEY, store_id TEXT NOT NULL,
				head INTEGER NOT NULL DEFAULT 0, floor INTEGER NOT NULL DEFAULT 0);
			CREATE TABLE memory_entries (repository TEXT NOT NULL, seq INTEGER NOT NULL, ts REAL NOT NULL,
				type TEXT NOT NULL, scope TEXT NOT NULL, scope_target TEXT, path TEXT, body TEXT NOT NULL,
				author TEXT, writer_family TEXT NOT NULL, writer_name TEXT NOT NULL, consumer TEXT NOT NULL,
				revision INTEGER NOT NULL, supersedes INTEGER, revokes INTEGER, superseded_by INTEGER,
				revoked_by INTEGER, conflicts_with INTEGER, expires REAL, PRIMARY KEY (repository, seq));
			CREATE INDEX memory_entries_live ON memory_entries(repository, superseded_by, revoked_by, expires);
			CREATE TABLE memory_idem (repository TEXT NOT NULL, consumer TEXT NOT NULL, key TEXT NOT NULL,
				scheme TEXT NOT NULL, fingerprint TEXT NOT NULL, seq INTEGER NOT NULL, ts REAL NOT NULL,
				deadline REAL NOT NULL, PRIMARY KEY (repository, consumer, key));
			CREATE TABLE memory_cursors (repository TEXT NOT NULL, consumer TEXT NOT NULL, seq INTEGER NOT NULL,
				issued INTEGER NOT NULL, snapshot TEXT, bootstrapped INTEGER NOT NULL, resnapshot INTEGER NOT NULL,
				updated REAL NOT NULL, PRIMARY KEY (repository, consumer));
			CREATE TABLE memory_retired (repository TEXT NOT NULL, consumer TEXT NOT NULL, seq INTEGER NOT NULL,
				at REAL NOT NULL, PRIMARY KEY (repository, consumer));
			CREATE TABLE memory_snapshots (id TEXT PRIMARY KEY, repository TEXT NOT NULL, consumer TEXT NOT NULL,
				head INTEGER NOT NULL, created REAL NOT NULL, items INTEGER NOT NULL, issued INTEGER NOT NULL,
				acked INTEGER NOT NULL DEFAULT 0, acked_at REAL);
			CREATE INDEX memory_snapshots_owner ON memory_snapshots(repository, consumer);
			CREATE TABLE memory_snapshot_items (id TEXT NOT NULL, position INTEGER NOT NULL, seq INTEGER NOT NULL,
				payload TEXT NOT NULL, bytes INTEGER NOT NULL, PRIMARY KEY (id, position));
		`); err != nil {
			return err
		}
	}
	if version < 5 && target >= 5 {
		// Version 5: work items, advisory claims and work events (sprint chunk 07), keyed by
		// the store's 32-character store_id so that row and index sizes stay bounded
		// (docs/WORK-ITEMS-GO-STORAGE.md). The counters never decrease.
		if _, err := tx.Exec(`
			ALTER TABLE memory_stores ADD COLUMN work_counter INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE memory_stores ADD COLUMN claim_counter INTEGER NOT NULL DEFAULT 0;
			CREATE TABLE work_items (store TEXT NOT NULL, work_id TEXT NOT NULL CHECK (length(work_id)=32),
				revision INTEGER NOT NULL CHECK (revision>0),
				lifecycle TEXT NOT NULL CHECK (lifecycle IN ('open','active','blocked','finished')),
				title TEXT NOT NULL, criteria TEXT NOT NULL, non_goals TEXT NOT NULL, proposed_assignee TEXT,
				created_at REAL NOT NULL, created_consumer TEXT NOT NULL, first_start_revision INTEGER,
				scope_revision INTEGER NOT NULL CHECK (scope_revision>0),
				progress_epoch INTEGER NOT NULL DEFAULT 0 CHECK (progress_epoch>=0), last_progress_at REAL,
				progress_deadline REAL, progress TEXT NOT NULL DEFAULT '', checkpoint TEXT NOT NULL DEFAULT '',
				next_artifact TEXT NOT NULL DEFAULT '', blocker TEXT NOT NULL DEFAULT '', last_writer TEXT,
				last_generation INTEGER, last_lease_expires REAL,
				lease_expired INTEGER NOT NULL DEFAULT 0 CHECK (lease_expired IN (0,1)),
				outcome TEXT CHECK (outcome IN ('completed','withdrawn')), reason TEXT NOT NULL DEFAULT '',
				references_json TEXT NOT NULL DEFAULT '[]', finished_at REAL, expires_at REAL,
				latest_seq INTEGER NOT NULL CHECK (latest_seq>0),
				CHECK ((lifecycle='finished' AND outcome IS NOT NULL AND finished_at IS NOT NULL AND expires_at IS NOT NULL)
					OR (lifecycle<>'finished' AND outcome IS NULL AND finished_at IS NULL AND expires_at IS NULL)),
				PRIMARY KEY (store, work_id));
			CREATE TABLE work_scope_revisions (store TEXT NOT NULL, work_id TEXT NOT NULL,
				revision INTEGER NOT NULL CHECK (revision>0), ts REAL NOT NULL, consumer TEXT NOT NULL, author TEXT,
				title TEXT NOT NULL, criteria TEXT NOT NULL, non_goals TEXT NOT NULL,
				PRIMARY KEY (store, work_id, revision));
			CREATE TABLE claim_bundles (store TEXT NOT NULL, generation INTEGER NOT NULL CHECK (generation>0),
				work_id TEXT NOT NULL, consumer TEXT NOT NULL, revision INTEGER NOT NULL CHECK (revision>0),
				issued_at REAL NOT NULL, renewed_at REAL NOT NULL, expires_at REAL NOT NULL,
				progress_epoch INTEGER NOT NULL CHECK (progress_epoch>0),
				overdue_recorded INTEGER NOT NULL DEFAULT 0 CHECK (overdue_recorded IN (0,1)),
				active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1)),
				overdue_credit INTEGER NOT NULL DEFAULT 1 CHECK (overdue_credit IN (0,1)),
				end_credit INTEGER NOT NULL DEFAULT 1 CHECK (end_credit IN (0,1)),
				PRIMARY KEY (store, generation), UNIQUE (store, work_id));
			CREATE TABLE claim_resources (store TEXT NOT NULL, generation INTEGER NOT NULL,
				ordinal INTEGER NOT NULL CHECK (ordinal BETWEEN 0 AND 8),
				kind TEXT NOT NULL CHECK (kind IN ('writer','path','exact')), resource TEXT NOT NULL,
				PRIMARY KEY (store, generation, ordinal));
			CREATE TABLE work_events (store TEXT NOT NULL, seq INTEGER NOT NULL CHECK (seq>0), work_id TEXT NOT NULL,
				revision INTEGER NOT NULL CHECK (revision>0),
				kind TEXT NOT NULL CHECK (kind IN ('created','proposed','edited','started','updated','released',
					'finished','progress-overdue','lease-expired')),
				payload TEXT NOT NULL, PRIMARY KEY (store, seq));
			CREATE INDEX work_events_item ON work_events(store, work_id, seq);
			CREATE TABLE work_replays (store TEXT NOT NULL, consumer TEXT NOT NULL, key TEXT NOT NULL,
				operation TEXT NOT NULL, scheme TEXT NOT NULL, fingerprint TEXT NOT NULL, seq INTEGER, ts REAL NOT NULL,
				deadline REAL NOT NULL, result TEXT NOT NULL, PRIMARY KEY (store, consumer, key));
		`); err != nil {
			return err
		}
	}
	if version < 6 && target >= 6 {
		// Version 6: bounded durable wake retries. Attempts are persisted before any
		// provider call, so a crash after acceptance cannot lose a wake.
		if _, err := tx.Exec(`ALTER TABLE messages ADD COLUMN wake_attempts INTEGER NOT NULL DEFAULT 0;
            ALTER TABLE messages ADD COLUMN wake_next_at INTEGER NOT NULL DEFAULT 0;
            ALTER TABLE messages ADD COLUMN wake_reason TEXT NOT NULL DEFAULT '';
            CREATE INDEX messages_wake ON messages(delivery_state, wake_next_at, recipient_family, recipient_id);`); err != nil {
			return err
		}
	}
	if version < 7 && target >= 7 {
		// Version 7: dashboard actions (sprint chunk 09). The audit log; a 0/1 flag for a
		// message that the maintainer acknowledged, which format 4 rewrites in place; and
		// the built-in maintainer session, which has an inbox and never expires.
		if _, err := tx.Exec(`ALTER TABLE messages ADD COLUMN maintainer_ack INTEGER NOT NULL DEFAULT 0;
			CREATE TABLE audit (
				id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, action TEXT NOT NULL,
				target TEXT NOT NULL, result TEXT NOT NULL, reason TEXT NOT NULL DEFAULT ''
			);
			CREATE INDEX audit_at ON audit(at);
			INSERT INTO sessions(family,id,repository,directory,wake_target,registered_at,renewed_at,expires_at,retired_at,revision)
				VALUES ('maintainer','maintainer','','','{}',0,0,9007199254740991,0,1);
			INSERT INTO names(name,kind,family,session_id) VALUES ('maintainer','peer','maintainer','maintainer');`); err != nil {
			return err
		}
	}
	if version < 8 && target >= 8 {
		// Version 8: the record of each Python-era source imported into this database
		// (sprint chunk 11). A source imports once; its digest detects a changed source.
		if _, err := tx.Exec(`CREATE TABLE imports (
			source TEXT PRIMARY KEY, kind TEXT NOT NULL CHECK (kind IN ('inbox','memory')),
			digest TEXT NOT NULL, cutoff TEXT NOT NULL, counts TEXT NOT NULL, at INTEGER NOT NULL
		)`); err != nil {
			return err
		}
	}
	if version < 9 && target >= 9 {
		// Version 9: retention (#216). The sweep's acknowledgement mark: every message of a
		// session with a sequence at or below ack_mark was acknowledged by ack_mark_at, which
		// is 0 while no mark waits. purge_at is the time of the maintainer's purge mark, or 0.
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN ack_mark INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE sessions ADD COLUMN ack_mark_at INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE sessions ADD COLUMN purge_at INTEGER NOT NULL DEFAULT 0;`); err != nil {
			return err
		}
	}
	if version < 10 && target >= 10 {
		// Version 10: a Codex sub-agent thread registers as its own session but never
		// holds an alias (participants sprint, chunk 01).
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN subagent INTEGER NOT NULL DEFAULT 0;`); err != nil {
			return err
		}
	}
	if version < 11 && target >= 11 {
		// Version 11: participants (participants sprint, chunk 02). A participant is a family,
		// repository and role; its address is an alias row with that role. The alias rows of
		// version 10 become participants without a role, with their names and holders. A
		// participant without an active holder and with more than one qualifier records the
		// qualifiers' peer names as its conflict. participant_events records each change.
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN role TEXT NOT NULL DEFAULT '';
			ALTER TABLE names ADD COLUMN role TEXT NOT NULL DEFAULT '';
			ALTER TABLE names ADD COLUMN conflict TEXT NOT NULL DEFAULT '';
			DROP INDEX names_alias;
			CREATE UNIQUE INDEX names_participant ON names(family, repository, role) WHERE kind='alias';
			CREATE TABLE participant_events (
				id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, address TEXT NOT NULL,
				former TEXT NOT NULL, holder TEXT NOT NULL, reason TEXT NOT NULL,
				actor TEXT NOT NULL CHECK (actor IN ('session','maintainer','daemon')),
				details TEXT NOT NULL DEFAULT ''
			);
			CREATE INDEX participant_events_at ON participant_events(at);
			CREATE INDEX participant_events_address ON participant_events(address, id);`); err != nil {
			return err
		}
	}
	if version < 12 && target >= 12 {
		// Version 12: participant state and fencing (participants sprint, chunk 03). A
		// participant's inbox is an internal session row participant:<address> that never
		// expires; acked_by names the native session (FAMILY:ID) that acknowledged it last.
		// A fence keeps a former holder from acting for, or taking, the participant again
		// until the maintainer chooses it.
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN acked_by TEXT NOT NULL DEFAULT '';
			ALTER TABLE memory_cursors ADD COLUMN actor TEXT NOT NULL DEFAULT '';
			ALTER TABLE work_events ADD COLUMN actor TEXT NOT NULL DEFAULT '';
			CREATE TABLE participant_fences (
				address TEXT NOT NULL, family TEXT NOT NULL, session_id TEXT NOT NULL,
				at INTEGER NOT NULL, reason TEXT NOT NULL, PRIMARY KEY (address, family, session_id)
			);`); err != nil {
			return err
		}
	}
	if version < 13 && target >= 13 {
		// Version 13: succession (participants sprint, chunk 04). The host record of each
		// session: its host process ID and start time, and the tmux socket and pane when the
		// pane holds the host. succession is the session's last succession result (JSON).
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN host_pid INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE sessions ADD COLUMN host_start INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE sessions ADD COLUMN tmux_socket TEXT NOT NULL DEFAULT '';
			ALTER TABLE sessions ADD COLUMN tmux_pane TEXT NOT NULL DEFAULT '';
			ALTER TABLE sessions ADD COLUMN succession TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 14 && target >= 14 {
		// Version 14: the session timing settings that the maintainer sets in the dashboard
		// (#249). A setting without a row has its default.
		if _, err := tx.Exec(`CREATE TABLE settings (
			name TEXT PRIMARY KEY, value INTEGER NOT NULL, updated_at INTEGER NOT NULL
		);`); err != nil {
			return err
		}
	}
	if version < 15 && target >= 15 {
		// Version 15: handled wakes (#250). read_through is the highest sequence that an
		// inbox call returned; wake_notices counts the notices that may have reached the
		// agent; ack_session and ack_via name the session and the operation that
		// acknowledged a message.
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN read_through INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE messages ADD COLUMN wake_notices INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE messages ADD COLUMN ack_session TEXT NOT NULL DEFAULT '';
			ALTER TABLE messages ADD COLUMN ack_via TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 16 && target >= 16 {
		// Role proposals route through participants; new role claims and their replay
		// records bind the native actor. Existing claims keep their empty legacy binding.
		if _, err := tx.Exec(`ALTER TABLE work_items ADD COLUMN proposed_role TEXT NOT NULL DEFAULT '';
			ALTER TABLE claim_bundles ADD COLUMN native_actor TEXT NOT NULL DEFAULT '';
			ALTER TABLE work_replays ADD COLUMN native_actor TEXT NOT NULL DEFAULT '';
			UPDATE claim_bundles SET native_actor='';`); err != nil {
			return err
		}
		// Materialize the added column on retained bundles now. A later funded
		// flag-only update must not grow an old row's record header on first use.
	}
	if version < 17 && target >= 17 {
		// Version 17: reported results and funded verdicts (#140 chunk 02). SQLite cannot
		// widen a CHECK in place, so the two work tables are rebuilt under their own names
		// with the same index; every row is copied unchanged. The verdict credit and the
		// report pointers come first in the row, so the debt scan reads no overflow page.
		if _, err := tx.Exec(`ALTER TABLE work_items RENAME TO work_items_v16;
			` + workItemsTable + `;
			INSERT INTO work_items(` + workItemsV16Columns + `) SELECT ` + workItemsV16Columns + ` FROM work_items_v16;
			DROP TABLE work_items_v16;
			ALTER TABLE work_events RENAME TO work_events_v16;
			DROP INDEX work_events_item;
			` + workEventsTable + `;
			INSERT INTO work_events(store,seq,work_id,revision,kind,payload,actor)
				SELECT store,seq,work_id,revision,kind,payload,actor FROM work_events_v16;
			DROP TABLE work_events_v16;
			CREATE INDEX work_events_item ON work_events(store, work_id, seq);`); err != nil {
			return err
		}
	}
	if version < 18 && target >= 18 {
		if _, err := tx.Exec(`CREATE TABLE work_audiences (
			store TEXT NOT NULL, audience TEXT NOT NULL CHECK(length(audience)=64),
			data TEXT NOT NULL, head INTEGER NOT NULL CHECK(head>0),
			notice_head INTEGER NOT NULL DEFAULT 0, message_id INTEGER,
			reason TEXT NOT NULL DEFAULT '', PRIMARY KEY(store,audience))`); err != nil {
			return err
		}
	}
	if version < 19 && target >= 19 {
		// Version 19: dashboard rooms and membership (#217, chunk 01). A member is a
		// participant inbox key or an exact native session; removed rows stay for awareness.
		// refill, allowance, post_head and start_seq are kept for room posts (chunk 02).
		// create_key and create_refill are the create form's request, which a later refill
		// change does not alter, so a repeated create compares with what it first sent.
		// Membership notices carry typed room metadata on their message.
		if _, err := tx.Exec(`CREATE TABLE rooms (
			room_id TEXT PRIMARY KEY CHECK (length(room_id)=32),
			name TEXT NOT NULL CHECK (length(CAST(name AS BLOB)) BETWEEN 1 AND 128),
			revision INTEGER NOT NULL CHECK (revision>0),
			refill INTEGER NOT NULL CHECK (refill>=0),
			allowance INTEGER NOT NULL DEFAULT 0 CHECK (allowance>=0),
			post_head INTEGER NOT NULL DEFAULT 0 CHECK (post_head>=0),
			created_at INTEGER NOT NULL,
			create_key TEXT NOT NULL UNIQUE CHECK (length(create_key) BETWEEN 1 AND 64),
			create_refill INTEGER NOT NULL CHECK (create_refill>=0));
		CREATE TABLE room_members (
			room_id TEXT NOT NULL, ordinal INTEGER NOT NULL CHECK (ordinal>0),
			family TEXT NOT NULL, member_id TEXT NOT NULL, label TEXT NOT NULL,
			active INTEGER NOT NULL CHECK (active IN (0,1)),
			revision INTEGER NOT NULL CHECK (revision>0),
			start_seq INTEGER NOT NULL DEFAULT 0 CHECK (start_seq>=0),
			changed_at INTEGER NOT NULL,
			PRIMARY KEY (room_id, ordinal), UNIQUE (room_id, family, member_id));
		CREATE INDEX room_members_member ON room_members(family, member_id);
		ALTER TABLE messages ADD COLUMN room_id TEXT NOT NULL DEFAULT '';
		ALTER TABLE messages ADD COLUMN room_revision INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE messages ADD COLUMN room_event TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 20 && target >= 20 {
		// Version 20: room posts (#217, chunk 02). One canonical post per room sequence, one
		// delivery row per member in the post's roster snapshot (queued with its inbox copy,
		// or skipped with a reason), and the posters' retry records. A post's inbox copies
		// carry its room sequence and typed origin.
		if _, err := tx.Exec(`CREATE TABLE room_posts (
			post_id INTEGER PRIMARY KEY AUTOINCREMENT,
			room_id TEXT NOT NULL, seq INTEGER NOT NULL CHECK (seq>0),
			sender_family TEXT NOT NULL, sender_id TEXT NOT NULL, sender_name TEXT NOT NULL,
			origin TEXT NOT NULL CHECK (origin IN ('maintainer','member')),
			body TEXT NOT NULL, created_at INTEGER NOT NULL,
			UNIQUE (room_id, seq));
		CREATE TABLE room_deliveries (
			post_id INTEGER NOT NULL, ordinal INTEGER NOT NULL, family TEXT NOT NULL,
			member_id TEXT NOT NULL, label TEXT NOT NULL,
			outcome TEXT NOT NULL CHECK (outcome IN ('queued','skipped')),
			reason TEXT NOT NULL DEFAULT '', message_id INTEGER,
			PRIMARY KEY (post_id, ordinal));
		CREATE TABLE room_replays (
			family TEXT NOT NULL, caller_id TEXT NOT NULL, key TEXT NOT NULL,
			fingerprint TEXT NOT NULL, deadline REAL NOT NULL, result TEXT NOT NULL,
			PRIMARY KEY (family, caller_id, key));
		ALTER TABLE messages ADD COLUMN room_seq INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE messages ADD COLUMN room_origin TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 21 && target >= 21 {
		if _, err := tx.Exec(`ALTER TABLE memory_stores ADD COLUMN library_floor INTEGER NOT NULL DEFAULT 0 CHECK(library_floor>=0)`); err != nil {
			return err
		}
		if _, err := tx.Exec(machineDecisionsTable); err != nil {
			return err
		}
	}
	if version < 22 && target >= 22 {
		// Version 22: each session's context-cycle Enable switch (#196, chunk 01), with the
		// session revision, participant address, host and tmux pane it was set for.
		if _, err := tx.Exec(`CREATE TABLE context_enables (
			family TEXT NOT NULL, session_id TEXT NOT NULL, enabled INTEGER NOT NULL CHECK (enabled IN (0,1)),
			revision INTEGER NOT NULL CHECK (revision>0), session_revision INTEGER NOT NULL,
			address TEXT NOT NULL, host_pid INTEGER NOT NULL, host_start INTEGER NOT NULL,
			tmux_socket TEXT NOT NULL, tmux_pane TEXT NOT NULL, updated_at INTEGER NOT NULL,
			PRIMARY KEY (family, session_id));`); err != nil {
			return err
		}
	}
	if version < 23 && target >= 23 {
		// Version 23: managed context cycles (#196, chunk 02), their bounded event history,
		// and the typed overwatch request metadata of a message. A cycle's credit is the page
		// count that funds its remaining stages and terminal outcome
		// (docs/CONTEXT-CYCLE-STORAGE.md).
		if _, err := tx.Exec(contextCyclesTableV23 + contextCycleEventsTable + `
			ALTER TABLE messages ADD COLUMN system_kind TEXT NOT NULL DEFAULT '';
			ALTER TABLE messages ADD COLUMN cycle_id TEXT NOT NULL DEFAULT '';
			ALTER TABLE messages ADD COLUMN cycle_enable_revision INTEGER NOT NULL DEFAULT 0;`); err != nil {
			return err
		}
	}
	if version < 24 && target >= 24 {
		// Version 24: the interactive pickup bootstrap states (#196, chunk 03). SQLite cannot
		// widen a CHECK in place, so the cycle table is rebuilt under its own name; every row
		// is copied unchanged.
		if _, err := tx.Exec(`ALTER TABLE context_cycles RENAME TO context_cycles_v23;
			` + contextCyclesTableV24 + `
			INSERT INTO context_cycles(` + cycleColumns + `) SELECT ` + cycleColumns + ` FROM context_cycles_v23;
			DROP TABLE context_cycles_v23;`); err != nil {
			return err
		}
	}
	if version < 25 && target >= 25 {
		// Version 25: decision items, their recipients and create replays (#206, chunk 01).
		if _, err := tx.Exec(decisionTables); err != nil {
			return err
		}
	}
	if version < 26 && target >= 26 {
		// Version 26: decision verdicts, deliveries, close and deep archive (#206, chunk 02).
		if _, err := tx.Exec(decisionVerdictTables); err != nil {
			return err
		}
	}
	if version < 27 && target >= 27 {
		// Version 27: a session's own context threshold (#391); 0 uses the family threshold.
		if _, err := tx.Exec(`ALTER TABLE context_enables ADD COLUMN threshold INTEGER NOT NULL DEFAULT 0 CHECK (threshold BETWEEN 0 AND 100)`); err != nil {
			return err
		}
	}
	if version < 28 && target >= 28 {
		// Version 28: the absolute tmux that a session's own terminal runs, which koinon mcp
		// reports with its pane (#418); '' runs tmux from the daemon's PATH.
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN tmux_path TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if version < 29 && target >= 29 {
		// Version 29: the maintainer secret (PDR 009, Decision 1): at most one PBKDF2-HMAC-SHA256
		// key with its salt and iteration count, never the secret itself.
		if _, err := tx.Exec(`CREATE TABLE maintainer_secret (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			algorithm TEXT NOT NULL CHECK (algorithm = 'pbkdf2-sha256'),
			salt BLOB NOT NULL CHECK (length(salt) = 16),
			iterations INTEGER NOT NULL CHECK (iterations > 0),
			derived_key BLOB NOT NULL CHECK (length(derived_key) = 32),
			updated_at INTEGER NOT NULL
		)`); err != nil {
			return err
		}
	}
	if version < 30 && target >= 30 {
		// Version 30: each refused ready report of a cycle, as diagnostic history beside its
		// stage events, and each cycle's fixed-width slot for its newest refusal, which an
		// unfinished cycle gets now and a new cycle at admission (#485).
		if _, err := tx.Exec(contextCycleRefusalsTable + `ALTER TABLE context_cycles ADD COLUMN ready_refusal TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE context_cycles SET ready_refusal=? WHERE finished_at=0`, refusalSlot(0, "")); err != nil {
			return err
		}
	}
	if version < 31 && target >= 31 {
		// Version 31: the maintainer client that gave each verdict (PDR 009, Decision 4):
		// dashboard or mcp:NAME, and '' for a verdict given before this version.
		if _, err := tx.Exec(`ALTER TABLE decision_verdicts ADD COLUMN via TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if version < 32 && target >= 32 {
		// Version 32: the change versions of the maintainer mode (PDR 009, Decision 3), one
		// row for the maintainer's inbox, one for the decision board and one for each room.
		if _, err := tx.Exec(changeVersionsTable + `INSERT INTO change_versions(topic,version) VALUES ('inbox',` + firstVersion + `),
			('decisions',` + firstVersion + `); INSERT INTO change_versions(topic,version) SELECT room_id,` + firstVersion + ` FROM rooms;`); err != nil {
			return err
		}
	}
	if version < 33 && target >= 33 {
		// Version 33: each agent withdrawal of a decision item, with its reason, and its reopen,
		// and each item's author participant, filled from the author's session where it is
		// still stored (#504).
		if _, err := tx.Exec(decisionWithdrawalsTable + `ALTER TABLE decision_items ADD COLUMN author_participant TEXT NOT NULL DEFAULT '';
			UPDATE decision_items SET author_participant=COALESCE((SELECT ` + participantIdentity + ` FROM names a JOIN sessions s
				ON s.family=a.family AND s.id=a.session_id WHERE a.kind='peer' AND a.name=decision_items.author_name
				AND a.family=decision_items.author_family AND ` + participantSession + `),'');`); err != nil {
			return err
		}
	}
	if version < 34 && target >= 34 {
		// Version 34: the native compaction states (#509). The cycle table is rebuilt under its
		// own name, as in version 24; every row is copied unchanged.
		if _, err := tx.Exec(`ALTER TABLE context_cycles RENAME TO context_cycles_v33;
			` + contextCyclesTable + `
			INSERT INTO context_cycles(` + cycleColumns + `,ready_refusal) SELECT ` + cycleColumns + `,ready_refusal FROM context_cycles_v33;
			DROP TABLE context_cycles_v33;`); err != nil {
			return err
		}
	}
	if version < 35 && target >= 35 {
		// Version 35: a host-less cycle's adapter pin (#514), at most cyclePinMax bytes.
		if _, err := tx.Exec(`ALTER TABLE context_cycles ADD COLUMN adapter_pin TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 36 && target >= 36 {
		// Version 36: task items, items returned to their author, and the feedback,
		// completed and acknowledged verdicts (#537).
		if _, err := tx.Exec(decisionBoardTablesV36); err != nil {
			return err
		}
	}
	if version < 37 && target >= 37 {
		// Version 37: the ready-timeout retry of a session's Enable (READY-TIMEOUT-ENABLE-487 in PDR 006, Decision 2):
		// the epoch and Enable revision whose retry a ready timeout used, and whether the session
		// has read its inbox since.
		if _, err := tx.Exec(`ALTER TABLE context_enables ADD COLUMN kept_epoch TEXT NOT NULL DEFAULT '';
			ALTER TABLE context_enables ADD COLUMN kept_revision INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE context_enables ADD COLUMN kept_read INTEGER NOT NULL DEFAULT 0 CHECK (kept_read IN (0,1));`); err != nil {
			return err
		}
	}
	if version < 38 && target >= 38 {
		// Version 38: the queue to paired computers, the ordered stream of each pair, and the
		// link origin of a received message (#670 chunk 03, LINK-670-OFFLINE).
		if _, err := tx.Exec(linkOutboxTablesV38); err != nil {
			return err
		}
	}
	if version < 39 && target >= 39 {
		// Version 39: authorized maintainer client keys, the receipts of signed writes and the
		// signer of a verdict (#693, LINK-693-SIGNED).
		if _, err := tx.Exec(maintainerKeyTablesV39); err != nil {
			return err
		}
	}
	if version < 40 && target >= 40 {
		// Version 40: remote recipients, verdict deliveries to them, their notices and the
		// notice stream of each pair (#746 chunk 01); cards that already name a recipient on
		// a paired computer are reconciled once.
		if _, err := tx.Exec(boardLinkTablesV40); err != nil {
			return err
		}
		for _, l := range links {
			if err := reconcileBoardV40(tx, l.now, l.pairs); err != nil {
				return err
			}
		}
	}
	if version < 41 && target >= 41 {
		// Version 41 stores the sender's peer name at send time (#883).
		if _, err := tx.Exec(`ALTER TABLE messages ADD COLUMN sender_session TEXT NOT NULL DEFAULT '';
			ALTER TABLE room_posts ADD COLUMN sender_session TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 42 && target >= 42 {
		// Version 42 stores a random per-lifetime token on sessions for push-monitor subscription fencing (#941).
		if _, err := tx.Exec(`ALTER TABLE sessions ADD COLUMN lifetime_token TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 43 && target >= 43 {
		// Version 43 stores the earlier decisions a card changes and the review of that card (#955).
		// Existing cards stay readable: the new columns start empty.
		if _, err := tx.Exec(`ALTER TABLE decision_items ADD COLUMN changes TEXT NOT NULL DEFAULT '';
			ALTER TABLE decision_items ADD COLUMN review_by TEXT NOT NULL DEFAULT '';
			ALTER TABLE decision_items ADD COLUMN review_revision INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE decision_items ADD COLUMN review_result TEXT NOT NULL DEFAULT '';`); err != nil {
			return err
		}
	}
	if version < 44 && target >= 44 {
		// Version 44 stores structured review outcomes and deterministic fix-loop state (#1043).
		if _, err := tx.Exec(`CREATE TABLE review_outcomes (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				repository TEXT NOT NULL,
				item_key TEXT NOT NULL,
				head_sha TEXT NOT NULL,
				source TEXT NOT NULL,
				verdict TEXT NOT NULL CHECK (verdict IN ('pass','reject','pending','infra_error')),
				severity TEXT NOT NULL DEFAULT '' CHECK (severity IN ('','high','medium','low','unknown')),
				summary TEXT NOT NULL DEFAULT '',
				touched_files_json TEXT NOT NULL DEFAULT '[]',
				created_at INTEGER NOT NULL
			);
			CREATE INDEX review_outcomes_item ON review_outcomes(repository, item_key, id);
			CREATE TABLE fix_loop_state (
				repository TEXT NOT NULL,
				item_key TEXT NOT NULL,
				streak INTEGER NOT NULL DEFAULT 0,
				last_blocked_head TEXT NOT NULL DEFAULT '',
				blocked_heads_json TEXT NOT NULL DEFAULT '[]',
				last_source TEXT NOT NULL DEFAULT '',
				last_summary TEXT NOT NULL DEFAULT '',
				last_touched_json TEXT NOT NULL DEFAULT '[]',
				repeated_files_json TEXT NOT NULL DEFAULT '[]',
				first_review_at INTEGER NOT NULL DEFAULT 0,
				updated_at INTEGER NOT NULL DEFAULT 0,
				state TEXT NOT NULL DEFAULT 'ok' CHECK (state IN ('ok','warn','paused')),
				warn_alerted_streak INTEGER NOT NULL DEFAULT 0,
				pause_alerted_streak INTEGER NOT NULL DEFAULT 0,
				prior_streak INTEGER NOT NULL DEFAULT 0,
				cleared_head TEXT NOT NULL DEFAULT '',
				resolved_by TEXT NOT NULL DEFAULT '',
				resolved_reason TEXT NOT NULL DEFAULT '',
				resolved_at INTEGER NOT NULL DEFAULT 0,
				PRIMARY KEY (repository, item_key)
			);`); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", target)); err != nil {
		return err
	}
	return tx.Commit()
}

var punctuationSpace = regexp.MustCompile(`\s*([(),;])\s*`)

// catalog lists a database's schema objects with their normalized definitions.
func catalog(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT type,name,tbl_name,COALESCE(sql,'') FROM sqlite_master ORDER BY type,name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var objects []string
	for rows.Next() {
		var kind, name, table, definition string
		if err := rows.Scan(&kind, &name, &table, &definition); err != nil {
			return nil, err
		}
		// Layout is not part of a definition: whitespace collapses, and none is kept next
		// to punctuation.
		definition = punctuationSpace.ReplaceAllString(strings.Join(strings.Fields(definition), " "), "$1")
		objects = append(objects, kind+" "+name+" "+table+" "+definition)
	}
	return objects, rows.Err()
}

// checkCatalog refuses a database whose schema objects differ from those this runtime
// creates for version: an extra index or trigger would break the storage proof, whose
// claim controls assume the published tables and indexes and nothing else.
func checkCatalog(db *sql.DB, version int) error {
	want, err := referenceCatalog(version)
	if err != nil {
		return err
	}
	got, err := catalog(db)
	if err != nil {
		return err
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		return fmt.Errorf("unsupported_runtime: the state database's schema objects differ from schema %d", version)
	}
	return nil
}

// referenceCatalogs holds the schema objects of each version, migrated once from nothing in
// memory. The migrations are fixed in the binary, so a version's catalog never changes.
var referenceCatalogs sync.Map

func referenceCatalog(version int) ([]string, error) {
	if want, ok := referenceCatalogs.Load(version); ok {
		return want.([]string), nil
	}
	reference, err := sql.Open("sqlite", "file::memory:")
	if err != nil {
		return nil, err
	}
	defer reference.Close()
	reference.SetMaxOpenConns(1)
	if err := migrate(reference, 0, version); err != nil {
		return nil, err
	}
	want, err := catalog(reference)
	if err != nil {
		return nil, err
	}
	referenceCatalogs.Store(version, want)
	return want, nil
}

// maintainerKey is the built-in session used by the authenticated dashboard and
// maintainer MCP dispatcher. validKey rejects it as a native agent identity.
var maintainerKey = Key{Family: "maintainer", ID: "maintainer"}

func validKey(family, id string) bool {
	supported := false
	for _, candidate := range SupportedFamilies() {
		if family == candidate {
			supported = true
			break
		}
	}
	if !supported {
		return false
	}
	// A participant's internal inbox row has the ID participant:<address>; no native
	// session can take that form.
	return id != "" && len(id) <= 256 && !strings.ContainsAny(id, "\x00\r\n") && !strings.HasPrefix(id, participantPrefix)
}

// ttl is a registration's lifetime in milliseconds: the requested seconds, or the
// lifetime setting when it names none.
func (s *Store) ttl(seconds int64) (int64, error) {
	if seconds == 0 {
		seconds = s.Settings().LifetimeSeconds
	}
	if seconds < 60 || seconds > 3600 {
		return 0, ErrInvalid
	}
	return seconds * 1000, nil
}

// repositoryGitTimeout bounds repository discovery for one request: both Git calls of a
// registration together, or a checkout lookup. The first Git call of a freshly started
// daemon can be slow on a loaded machine while the next is fast (#410), so the calls share
// one deadline instead of 3 seconds each. Six seconds keeps a hung Git's worst case at the
// earlier two times 3 seconds, inside the 10-second limits of the HTTP server and of Call.
// Tests scale it down.
var repositoryGitTimeout = 6 * time.Second

func repository(ctx context.Context, path string) (string, error) {
	if !filepath.IsAbs(path) || len(path) > 4096 || strings.ContainsAny(path, "\x00\r\n") {
		return "", ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, repositoryGitTimeout)
	defer cancel()
	cmd := gitCommand(ctx, "-C", path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	started := time.Now()
	data, err := cmd.Output()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", RepositoryGitTimeout{[]time.Duration{time.Since(started)}}
		}
		var lookup *exec.Error
		var execution *os.PathError
		if errors.As(err, &lookup) || errors.As(err, &execution) {
			return "", ErrRepositoryGitUnavailable
		}
		return "", ErrInvalid
	}
	common, err := filepath.EvalSymlinks(strings.TrimSpace(string(data)))
	if err != nil || !filepath.IsAbs(common) {
		return "", ErrInvalid
	}
	return common, nil
}

// gitCommand runs the daemon's Git with the clean environment: on macOS the developer tools'
// Git that the /usr/bin/git shim stands for, once Start resolved it (#811).
func gitCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, platform.GitExecutable(), args...)
	cmd.Env = CleanGitEnvironment()
	return cmd
}

// CleanGitEnvironment is this process's environment without GIT_ variables, so a caller's
// inherited Git overrides never retarget repository discovery.
func CleanGitEnvironment() []string {
	env := []string{}
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	return env
}

func (s *Store) Register(ctx context.Context, r Registration) (Session, error) {
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	if !validKey(r.Family, r.ID) || len(r.WakeTarget) > 8192 || !r.Tmux.valid() || r.Clear && (!r.ToolCall || r.Family != "codex") {
		return Session{}, ErrInvalid
	}
	duration, err := s.ttl(r.TTLSeconds)
	if err != nil {
		return Session{}, err
	}
	directory, err := filepath.EvalSymlinks(r.Directory)
	if err != nil || !filepath.IsAbs(r.Directory) {
		return Session{}, ErrInvalid
	}
	info, err := os.Stat(directory)
	if err != nil || !info.IsDir() || len(directory) > 4096 || strings.ContainsAny(directory, "\x00\r\n") {
		return Session{}, ErrInvalid
	}
	// A session need not select a repository. Plain scratch sessions can register
	// without Git; repository-dependent operations are added in later chunks.
	common := ""
	if r.Repository != "" {
		discovery, cancel := context.WithTimeout(ctx, repositoryGitTimeout)
		defer cancel()
		started := time.Now()
		common, err = repository(discovery, r.Repository)
		if err != nil {
			return Session{}, err
		}
		first := time.Since(started)
		dirCommon, err := repository(discovery, directory)
		if err != nil {
			return Session{}, repositoryTimeoutAfter(err, first)
		}
		if common != dirCommon {
			return Session{}, ErrInvalid
		}
	}
	if len(r.WakeTarget) == 0 {
		r.WakeTarget = json.RawMessage(`{}`)
	}
	if !json.Valid(r.WakeTarget) {
		return Session{}, ErrInvalid
	}
	// Validate the launch and check the exact participant and holder keys inside the
	// transaction; if a matching wake is in flight, roll back the transaction before
	// releasing wake.mu to wait, then re-check on the next iteration (#844).
	var (
		tx         *writeTx
		wakeTarget json.RawMessage
		role       string
		now        int64
	)
	for {
		now = s.now().UnixMilli()
		tx, err = s.begin(ctx, ordinary)
		if err != nil {
			return Session{}, err
		}
		wakeTarget = r.WakeTarget
		role = ""
		if r.Family == "deepseek" {
			if r.LaunchID != "" || r.Subagent {
				tx.Rollback()
				return Session{}, ErrInvalid
			}
		} else if wakeTarget, role, err = admitLaunch(ctx, tx.Tx, r, directory); err != nil {
			tx.Rollback()
			return Session{}, err
		}
		waitKeys := []Key{{r.Family, r.ID}}
		if common != "" && (r.Family == "deepseek" || r.LaunchID != "") {
			var address, holder string
			err := tx.QueryRowContext(ctx, `SELECT name,holder_id FROM names WHERE kind='alias' AND family=? AND repository=? AND role=?`,
				r.Family, common, role).Scan(&address, &holder)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				tx.Rollback()
				return Session{}, err
			}
			if err == nil {
				if address != "" {
					waitKeys = append(waitKeys, Key{r.Family, participantKey(address)})
				}
				if holder != "" {
					waitKeys = append(waitKeys, Key{r.Family, holder})
				}
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT name FROM names WHERE kind='alias' AND family=? AND holder_id=?`, r.Family, r.ID)
		if err != nil {
			tx.Rollback()
			return Session{}, err
		}
		for rows.Next() {
			var address string
			if err := rows.Scan(&address); err != nil {
				rows.Close()
				tx.Rollback()
				return Session{}, err
			}
			if address != "" {
				waitKeys = append(waitKeys, Key{r.Family, participantKey(address)})
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			tx.Rollback()
			return Session{}, err
		}
		rows.Close()
		inFlight := false
		for _, k := range waitKeys {
			if s.wake.inFlight[k] != nil {
				inFlight = true
				break
			}
		}
		if !inFlight {
			break
		}
		tx.Rollback()
		if _, err := s.waitWakeInFlightOnce(ctx, waitKeys...); err != nil {
			return Session{}, err
		}
	}
	defer tx.Rollback()
	r.WakeTarget = wakeTarget
	// Whether the session was active before this registration decides whether a holding
	// recorded for it still stands.
	var existed bool
	var wasActive bool
	var oldRepo string
	err = tx.QueryRowContext(ctx, `SELECT 1, retired_at=0 AND expires_at>?, repository FROM sessions WHERE family=? AND id=?`, now, r.Family, r.ID).Scan(&existed, &wasActive, &oldRepo)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Session{}, err
	}
	newToken, err := newMonitorLifetimeToken()
	if err != nil {
		return Session{}, err
	}
	if !existed || !wasActive {
		if err := pruneMonitorSubscriptionsTx(ctx, tx.Tx, Key{r.Family, r.ID}, "", true, now); err != nil {
			return Session{}, tx.fail(err)
		}
	} else if oldRepo != common {
		if err := pruneMonitorSubscriptionsTx(ctx, tx.Tx, Key{r.Family, r.ID}, common, false, now); err != nil {
			return Session{}, tx.fail(err)
		}
	}
	if r.ToolCall {
		s.ToolCall(Key{r.Family, r.ID})
	}
	// Plain peers and DeepSeek have no launch host record.
	h := host{}
	if r.LaunchID != "" {
		h = s.recordHost(hostPID(r.WakeTarget), r.Tmux)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sessions(`+sessionColumns+`) VALUES (?,?,?,?,?,?,?,?,0,1,?,?,?,?,?,?,?,?)
		ON CONFLICT(family,id) DO UPDATE SET repository=excluded.repository,
		directory=excluded.directory,wake_target=excluded.wake_target,renewed_at=excluded.renewed_at,
		expires_at=excluded.expires_at,retired_at=0,revision=sessions.revision+1,subagent=MAX(sessions.subagent,excluded.subagent),
		role=excluded.role,host_pid=excluded.host_pid,host_start=excluded.host_start,tmux_socket=excluded.tmux_socket,
		tmux_pane=excluded.tmux_pane,tmux_path=excluded.tmux_path,
		lifetime_token=CASE WHEN ? AND sessions.lifetime_token!='' THEN sessions.lifetime_token ELSE excluded.lifetime_token END`,
		r.Family, r.ID, common, directory, string(r.WakeTarget), now, now, now+duration, r.Subagent, role, h.pid, h.start, h.socket, h.pane,
		h.executable, newToken, wasActive)
	if err != nil {
		return Session{}, tx.fail(err)
	}
	// A thread stays a sub-agent once it is known to be one.
	var subagent bool
	if err := tx.QueryRowContext(ctx, `SELECT subagent FROM sessions WHERE family=? AND id=?`, r.Family, r.ID).Scan(&subagent); err != nil {
		return Session{}, tx.fail(err)
	}
	if err := assignNames(ctx, tx.Tx, now, participant{r.Family, r.ID, common, directory, role, subagent, wasActive}); err != nil {
		return Session{}, tx.fail(err)
	}
	// Only the session's own tool call can take the participant from an active holder; the
	// renewal timer never registers.
	if r.ToolCall && (r.Family == "deepseek" || r.LaunchID != "") {
		succession, err := s.succeed(ctx, tx.Tx, now, Key{r.Family, r.ID}, common, role, subagent, r.Clear)
		if err != nil {
			return Session{}, tx.fail(err)
		}
		if succession != nil {
			data, err := json.Marshal(succession)
			if err != nil {
				return Session{}, err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE sessions SET succession=? WHERE family=? AND id=?`, string(data), r.Family, r.ID); err != nil {
				return Session{}, tx.fail(err)
			}
		}
	} else if r.LaunchID == "" && r.Family != "deepseek" {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET succession='' WHERE family=? AND id=?`, r.Family, r.ID); err != nil {
			return Session{}, tx.fail(err)
		}
	}
	result, err := scanSession(tx.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, r.Family, r.ID), now)
	if err != nil {
		return Session{}, err
	}
	if result.HostHolder, err = hostHolder(ctx, tx.Tx, now, Key{r.Family, r.ID}); err != nil {
		return Session{}, err
	}
	if err := tx.Commit(); err != nil {
		return Session{}, err
	}
	s.signalWake()
	if !existed || !wasActive {
		s.pruneMonitorMemoryForSession(Key{r.Family, r.ID}, "", newToken, true)
	} else if oldRepo != common {
		s.pruneMonitorMemoryForSession(Key{r.Family, r.ID}, common, "", false)
	}
	return result, nil
}

const sessionColumns = `family,id,repository,directory,wake_target,registered_at,renewed_at,expires_at,retired_at,revision,subagent,role,
	host_pid,host_start,tmux_socket,tmux_pane,tmux_path,lifetime_token`

// sessionQuery reads a session with its peer name and its participant: the address, its
// recorded holder and conflict. scanSession shows the address as held only while the
// session is active. A sub-agent or a session without a repository has no participant.
const sessionQuery = `SELECT s.family,s.id,s.repository,s.directory,s.wake_target,s.registered_at,s.renewed_at,
	s.expires_at,s.retired_at,s.purge_at,s.revision,s.subagent,s.role,
	COALESCE((SELECT name FROM names WHERE kind='peer' AND family=s.family AND session_id=s.id),''),
	COALESCE(p.name,''),COALESCE(p.holder_id,''),COALESCE(p.conflict,''),
	EXISTS (SELECT 1 FROM participant_fences f WHERE f.address=p.name AND f.family=s.family AND f.session_id=s.id),s.succession,
	s.host_pid>0 AND s.host_start>0 AND s.subagent=0 FROM sessions s
	LEFT JOIN names p ON p.kind='alias' AND p.family=s.family AND p.repository=s.repository AND p.role=s.role
		AND s.repository!='' AND s.subagent=0 AND ` + participantQualifier

type scanner interface{ Scan(...any) error }

func scanSession(row scanner, now int64) (Session, error) {
	var result Session
	var target, holder, conflict, succession string
	var evidence bool
	err := row.Scan(&result.Family, &result.ID, &result.Repository, &result.Directory, &target, &result.RegisteredAt, &result.RenewedAt, &result.ExpiresAt, &result.RetiredAt, &result.PurgeAt, &result.Revision, &result.Subagent, &result.Role, &result.Name, &result.Address, &holder, &conflict, &result.Fenced, &succession, &evidence)
	if errors.Is(err, sql.ErrNoRows) {
		return result, ErrMissing
	}
	if err != nil {
		return result, err
	}
	result.WakeTarget = json.RawMessage(target)
	result.Liveness = "none"
	if evidence && launched(result) {
		result.Liveness = "host"
	}
	result.State = "active"
	if result.ExpiresAt <= now {
		result.State = "expired"
	}
	if result.RetiredAt != 0 {
		result.State = "retired"
	}
	if result.State == "active" && result.Address != "" && holder == result.ID {
		result.Alias, result.HoldsAddress = result.Address, true
	}
	if conflict != "" {
		if err := json.Unmarshal([]byte(conflict), &result.Conflict); err != nil {
			return result, err
		}
	}
	if succession != "" {
		result.Succession = &Succession{}
		if err := json.Unmarshal([]byte(succession), result.Succession); err != nil {
			return result, err
		}
	}
	return result, nil
}

func (s *Store) Mutate(ctx context.Context, r Mutation, retire bool) (Session, error) {
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	if !validKey(r.Family, r.ID) || r.IfRevision < 1 {
		return Session{}, ErrInvalid
	}
	if err := s.waitWakeInFlight(ctx, Key{r.Family, r.ID}); err != nil {
		return Session{}, err
	}
	duration, err := s.ttl(r.TTLSeconds)
	if err != nil {
		return Session{}, err
	}
	now := s.now().UnixMilli()
	// Renewal and retirement keep existing records current; they may use the reserve.
	tx, err := s.begin(ctx, control)
	if err != nil {
		return Session{}, err
	}
	defer tx.Rollback()
	tx.audited = true
	current, err := scanSession(tx.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, r.Family, r.ID), now)
	if err != nil {
		return Session{}, err
	}
	if current.State != "active" && !retire {
		// Also with a stale revision: a renewal whose reply was lost leaves the client one
		// revision behind, and the session must still be recognized as expired.
		return Session{}, SessionConflict{State: current.State, Fenced: current.Fenced}
	}
	if current.Revision != r.IfRevision || current.State != "active" {
		return Session{}, ErrConflict
	}
	if retire {
		_, err = tx.ExecContext(ctx, `UPDATE sessions SET retired_at=?,revision=revision+1 WHERE family=? AND id=?`, now, r.Family, r.ID)
		if err == nil {
			// A retired requester or successor ends its managed cycle (#196).
			err = s.fenceCyclesTx(ctx, tx, "retired", `family=? AND (session_id=? OR successor_id=?)`, r.Family, r.ID, r.ID)
		}
	} else {
		if current.Family != "deepseek" && !launched(current) {
			// Retained pre-launch records become plain peers without losing their inbox,
			// cursors, claims or any persistent participant fence.
			_, err = tx.ExecContext(ctx, `UPDATE sessions SET role='',host_pid=0,host_start=0,tmux_socket='',tmux_pane='',tmux_path='',succession=''
				WHERE family=? AND id=?`, r.Family, r.ID)
			if err != nil {
				return Session{}, tx.fail(err)
			}
			current.Role = ""
		}
		_, err = tx.ExecContext(ctx, `UPDATE sessions SET renewed_at=?,expires_at=?,revision=revision+1 WHERE family=? AND id=?`, now, now+duration, r.Family, r.ID)
		if err == nil {
			// A renewal takes the repository's alias when its holder expired or retired.
			err = assignNames(ctx, tx.Tx, now, participant{r.Family, r.ID, current.Repository, current.Directory, current.Role, current.Subagent, true})
		}
	}
	if err != nil {
		return Session{}, tx.fail(err)
	}
	result, err := scanSession(tx.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, r.Family, r.ID), now)
	if err != nil {
		return Session{}, err
	}
	if !retire {
		if result.HostHolder, err = hostHolder(ctx, tx.Tx, now, Key{r.Family, r.ID}); err != nil {
			return Session{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Session{}, err
	}
	if !retire && (!current.HoldsAddress && result.HoldsAddress || current.State != "active") {
		s.signalWake()
	}
	if retire {
		delete(s.wake.lastAgyNotice, Key{r.Family, r.ID})
	}
	return result, nil
}

func (s *Store) List(ctx context.Context) ([]Session, bool, error) {
	return s.listFiltered(ctx, s.now().UnixMilli(), "", nil)
}

func (s *Store) listFiltered(ctx context.Context, now int64, extraWhere string, args []any) ([]Session, bool, error) {
	// The built-in maintainer session is not an agent session; Peers adds it.
	query := sessionQuery + ` WHERE s.family!='maintainer' AND ` + notParticipantRow
	if extraWhere != "" {
		query += ` AND ` + extraWhere
	}
	query += ` ORDER BY s.family,s.id LIMIT 1001`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	result := []Session{}
	for rows.Next() {
		r, err := scanSession(rows, now)
		if err != nil {
			return nil, false, err
		}
		s.annotate(&r)
		result = append(result, r)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	truncated := len(result) > 1000
	if truncated {
		result = result[:1000]
	}
	return result, truncated, nil
}

// FamilyCount is the number of agent sessions of one family, for the Sessions page (#718).
type FamilyCount struct {
	Family string
	Count  int64
}

// familyCounts counts the agent sessions of each family in the whole store, in family order,
// as Counts counts them by state.
func (s *Store) familyCounts(ctx context.Context) ([]FamilyCount, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT family,COUNT(*) FROM sessions s WHERE family!='maintainer' AND `+notParticipantRow+` GROUP BY family ORDER BY family`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := []FamilyCount{}
	for rows.Next() {
		var c FamilyCount
		if err := rows.Scan(&c.Family, &c.Count); err != nil {
			return nil, err
		}
		counts = append(counts, c)
	}
	return counts, rows.Err()
}

func (s *Store) Counts(ctx context.Context) (map[string]int64, error) {
	counts := map[string]int64{"total": 0, "active": 0, "expired": 0, "retired": 0}
	rows, err := s.db.QueryContext(ctx, `SELECT CASE WHEN retired_at!=0 THEN 'retired'
		WHEN expires_at<=? THEN 'expired' ELSE 'active' END,COUNT(*) FROM sessions s WHERE family!='maintainer' AND `+notParticipantRow+` GROUP BY 1`, s.now().UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var state string
		var count int64
		if err := rows.Scan(&state, &count); err != nil {
			return nil, err
		}
		counts[state] = count
		counts["total"] += count
	}
	return counts, rows.Err()
}
