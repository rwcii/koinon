package core

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Typed message errors. Each maps to one stable API code in failure.
var (
	ErrPeerNotFound      = errors.New("no session has that name")
	ErrAliasUnheld       = errors.New("no active session holds that alias")
	ErrRecipientInactive = errors.New("recipient session is expired or retired")
	ErrCallerInactive    = errors.New("caller session is not active")
	ErrAckBeyondLast     = errors.New("acknowledgement beyond the last sequence")
	ErrMessageNotFound   = errors.New("no message sent by the caller has that id")
)

const maxBody = 65536

// Key names one session. Every message call names its caller with it.
type Key struct {
	Family string `json:"family"`
	ID     string `json:"id"`
}

type Message struct {
	ID             int64  `json:"id"`
	Seq            int64  `json:"seq"`
	SenderFamily   string `json:"sender_family"`
	SenderName     string `json:"sender_name"`
	SenderSession  string `json:"sender_session"`
	Body           string `json:"body"`
	CreatedAt      int64  `json:"created_at"`
	DeliveryState  string `json:"delivery_state"`
	DeliveryReason string `json:"delivery_reason,omitempty"`
	Acknowledged   bool   `json:"acknowledged"`
	// AcknowledgedBy is recipient or maintainer for an acknowledged message (chunk 09).
	AcknowledgedBy string `json:"acknowledged_by,omitempty"`
	// AcknowledgedSession and AcknowledgedVia name the session (its peer name, or
	// maintainer) and the operation that acknowledged the message: ack or participant_ack,
	// and for the maintainer dashboard or mcp:NAME, which an agent reads as maintainer
	// (agentAckVia). Acknowledgements from before schema 15 have none (#250).
	AcknowledgedSession string `json:"acknowledged_session,omitempty"`
	AcknowledgedVia     string `json:"acknowledged_via,omitempty"`
	// Room is the typed room metadata of a membership notice or a room post copy (#217).
	Room *RoomEvent `json:"room,omitempty"`
	// SystemKind, CycleID and CycleEnableRevision type a system request: overwatch's
	// managed-cycle request names its cycle and the Enable revision that admitted it (#196).
	SystemKind          string `json:"system_kind,omitempty"`
	CycleID             string `json:"cycle_id,omitempty"`
	CycleEnableRevision int64  `json:"cycle_enable_revision,omitempty"`
	// Inbox is session for the caller's own inbox and participant for the inbox of the
	// participant that the caller holds (chunk 03).
	Inbox string `json:"inbox"`
	// Origin is link for a message from a paired computer: SenderName is NAME@COMPUTER,
	// and send with reply_to set to its ID answers it on that pair (#670 chunk 03).
	Origin string `json:"origin,omitempty"`
	// DecisionNotice types a notice of a decision card on a paired computer (#746): system
	// kind decision_notice from decision-board@COMPUTER. It holds no card text.
	DecisionNotice *DecisionNotice `json:"decision_notice,omitempty"`
}

type Inbox struct {
	Messages     []Message `json:"messages"`
	LastSeq      int64     `json:"last_seq"`
	AckedThrough int64     `json:"acked_through"`
	More         bool      `json:"more"`
	// Participant is the inbox of the participant that the caller holds, if any; its
	// messages are in Messages with Inbox "participant".
	Participant *ParticipantInbox `json:"participant,omitempty"`
}

// ParticipantInbox is the sequence state of a participant's inbox.
type ParticipantInbox struct {
	Address      string `json:"address"`
	LastSeq      int64  `json:"last_seq"`
	AckedThrough int64  `json:"acked_through"`
	More         bool   `json:"more"`
}

type Outcome struct {
	ID             int64  `json:"id"`
	Recipient      string `json:"recipient"`
	Seq            int64  `json:"seq"`
	DeliveryState  string `json:"delivery_state"`
	DeliveryReason string `json:"delivery_reason,omitempty"`
	// WakeReason is the result code of the last wake attempt, and Notices the number of
	// notices that may have reached the agent (#250).
	WakeReason          string `json:"wake_reason,omitempty"`
	Notices             int64  `json:"notices,omitempty"`
	UpdatedAt           int64  `json:"updated_at"`
	Acknowledged        bool   `json:"acknowledged"`
	AcknowledgedBy      string `json:"acknowledged_by,omitempty"`
	AcknowledgedSession string `json:"acknowledged_session,omitempty"`
	AcknowledgedVia     string `json:"acknowledged_via,omitempty"`
	// LinkID is the cross-node ID of a message queued to another computer (#670 chunk 03).
	LinkID string `json:"link_id,omitempty"`
}

// acknowledgedBy names who acknowledged a message: the maintainer when the dashboard
// marked it, otherwise the recipient.
func acknowledgedBy(acknowledged, maintainer bool) string {
	switch {
	case !acknowledged:
		return ""
	case maintainer:
		return "maintainer"
	}
	return "recipient"
}

// active confirms in tx that the caller is an active session.
func active(ctx context.Context, tx *sql.Tx, now int64, caller Key) error {
	return activeCaller(ctx, tx, now, caller, false)
}

// activeCaller also accepts the built-in maintainer session when the dashboard calls.
func activeCaller(ctx context.Context, tx *sql.Tx, now int64, caller Key, dashboard bool) error {
	if !validKey(caller.Family, caller.ID) && !(dashboard && caller == maintainerKey) {
		return ErrInvalid
	}
	var found int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM sessions WHERE family=? AND id=? AND retired_at=0 AND expires_at>?`,
		caller.Family, caller.ID, now).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCallerInactive
	}
	return err
}

// Peer is the view of a session that other sessions see. It never carries a wake
// target, a working directory or a revision.
type Peer struct {
	Name       string `json:"name"`
	Alias      string `json:"alias,omitempty"`
	Family     string `json:"family"`
	State      string `json:"state"`
	Repository string `json:"repository"`
	// Subagent marks a Codex sub-agent thread; it never holds an alias.
	Subagent bool `json:"subagent,omitempty"`
	// Role, Address and HoldsAddress report the session's participant (chunk 02).
	Role         string `json:"role,omitempty"`
	Address      string `json:"address,omitempty"`
	HoldsAddress bool   `json:"holds_address,omitempty"`
	// Succession is the session's last succession result (chunk 04).
	Succession *Succession `json:"succession,omitempty"`
	// Naming is the session's last terminal naming result (chunk 05).
	Naming *PeerNaming `json:"naming,omitempty"`
	// Liveness and HostVerifiedAt report the evidence that keeps the session while its
	// agent runs (#249).
	Liveness       string `json:"liveness,omitempty"`
	HostVerifiedAt int64  `json:"host_verified_at,omitempty"`
	// Self marks the calling session's own row (#348), by its resolved family and ID.
	Self bool `json:"self,omitempty"`
	// A remote row is a receiver on a paired computer (#670): Name and Address are
	// NAME@COMPUTER, Computer is this computer's name for it, SeenAt is the time of its last
	// directory, Stale says that the directory is not current, DirectoryTruncated that the
	// other computer left entries out, and ActivityState and ActivityAt are its observed
	// activity with the other computer's observation time.
	Remote             bool   `json:"remote,omitempty"`
	Computer           string `json:"computer,omitempty"`
	SeenAt             int64  `json:"seen_at,omitempty"`
	Stale              bool   `json:"stale,omitempty"`
	DirectoryTruncated bool   `json:"directory_truncated,omitempty"`
	ActivityState      string `json:"activity_state,omitempty"`
	ActivityAt         int64  `json:"activity_at,omitempty"`
}

// PeersFilter narrows Store.Peers before the 1,000-session discovery cap (#913).
type PeersFilter struct {
	SameRepository bool
	Active         bool
}

// Peers lists sessions matching filter for an active caller, applying the
// repository and active conditions in SQL before the 1,000-row cap (#913).
// A zero filter returns every session, matching unfiltered discovery.
func (s *Store) Peers(ctx context.Context, caller Key, filter PeersFilter) ([]Peer, bool, error) {
	now := s.now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	if err := active(ctx, tx, now, caller); err != nil {
		return nil, false, err
	}
	var callerRepo string
	if filter.SameRepository {
		if err := tx.QueryRowContext(ctx, `SELECT repository FROM sessions WHERE family=? AND id=?`, caller.Family, caller.ID).Scan(&callerRepo); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	var clauses []string
	var args []any
	if filter.SameRepository {
		if callerRepo == "" {
			clauses = append(clauses, `s.family=? AND s.id=?`)
			args = append(args, caller.Family, caller.ID)
		} else {
			clauses = append(clauses, `s.repository=?`)
			args = append(args, callerRepo)
		}
	}
	if filter.Active {
		clauses = append(clauses, `s.retired_at=0 AND s.expires_at>?`)
		args = append(args, now)
	}
	items, truncated, err := s.listFiltered(ctx, now, strings.Join(clauses, " AND "), args)
	if err != nil {
		return nil, false, err
	}
	peers, truncated, err := s.peerRows(ctx, &caller, items, truncated)
	if err != nil {
		return nil, false, err
	}
	return filterPeers(peers, filter.SameRepository, filter.Active), truncated, nil
}

// filterPeers keeps the rows of the caller's own repository when sameRepository is set, and
// the active rows when active is set (#909). The caller's own row always stays. A caller
// outside a repository has no other row of its repository, and the maintainer row is never
// a row of a repository.
func filterPeers(items []Peer, sameRepository, active bool) []Peer {
	if !sameRepository && !active {
		return items
	}
	repository := ""
	for _, p := range items {
		if p.Self {
			repository = p.Repository
		}
	}
	out := make([]Peer, 0, len(items))
	for _, p := range items {
		other := sameRepository && (p.Remote || p.Family == maintainerKey.Family || repository == "" || p.Repository != repository)
		if !p.Self && (other || active && p.State != "active") {
			continue
		}
		out = append(out, p)
	}
	return out
}

// maintainerPeers lists every agent session for the maintainer, with no own row.
func (s *Store) maintainerPeers(ctx context.Context) ([]Peer, bool, error) {
	items, truncated, err := s.List(ctx)
	if err != nil {
		return nil, false, err
	}
	peers := make([]Peer, 0, len(items))
	all, _, err := s.peerRows(ctx, nil, items, truncated)
	for _, p := range all {
		if p.Family != maintainerKey.Family {
			peers = append(peers, p)
		}
	}
	return peers, truncated, err
}

// peerRows are the listed sessions as peers; for an agent caller, its own row follows a list
// that left it out, and the maintainer, whom agents can send to, follows last.
func (s *Store) peerRows(ctx context.Context, self *Key, items []Session, truncated bool) ([]Peer, bool, error) {
	caller := Key{}
	if self != nil {
		caller = *self
	}
	peer := func(item Session) Peer {
		return Peer{Name: item.Name, Alias: item.Alias, Family: item.Family, State: item.State, Repository: item.Repository,
			Subagent: item.Subagent, Role: item.Role, Address: item.Address, HoldsAddress: item.HoldsAddress, Succession: item.Succession,
			Naming: s.namingOf(item), Liveness: item.Liveness, HostVerifiedAt: item.HostVerifiedAt,
			Self: item.Family == caller.Family && item.ID == caller.ID}
	}
	peers := make([]Peer, 0, len(items)+2)
	found := false
	for _, item := range items {
		peers = append(peers, peer(item))
		found = found || peers[len(peers)-1].Self
	}
	if self == nil {
		return peers, truncated, nil
	}
	// A truncated list can leave the caller out; its own row follows the listed rows.
	if !found {
		own, err := scanSession(s.db.QueryRowContext(ctx, sessionQuery+` WHERE s.family=? AND s.id=?`, caller.Family, caller.ID), s.now().UnixMilli())
		if err != nil {
			return nil, false, err
		}
		s.annotate(&own) // as List annotates every listed row
		peers = append(peers, peer(own))
	}
	// Agents can send to the maintainer, who reads the inbox in the dashboard (chunk 09).
	peers = append(peers, Peer{Name: "maintainer", Family: maintainerKey.Family, State: "active"})
	return peers, truncated, nil
}

// Send stores one message for the session that a peer name or a held alias names. The
// sequence number and the message are written in one transaction, so a crash leaves
// either both or neither, and sequence numbers stay gapless.
func (s *Store) Send(ctx context.Context, caller Key, to, body string) (Outcome, error) {
	return s.send(ctx, caller, to, body, false)
}

type messageSender struct {
	name    string
	session string
}

// resolveMessageSender reads the caller's peer name and reply address in the send
// transaction. Only the address follows participant succession.
func resolveMessageSender(ctx context.Context, tx *sql.Tx, now int64, caller Key) (messageSender, error) {
	var session string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM names WHERE kind='peer' AND family=? AND session_id=?`,
		caller.Family, caller.ID).Scan(&session); err != nil {
		return messageSender{}, err
	}
	address, err := heldAddress(ctx, tx, now, caller)
	if err != nil {
		return messageSender{}, err
	}
	if address == "" {
		address = session
	}
	return messageSender{name: address, session: session}, nil
}

func (s *Store) send(ctx context.Context, caller Key, to, body string, dashboard bool) (Outcome, error) {
	if to == "" || len(to) > 256 || body == "" || len(body) > maxBody || !utf8.ValidString(body) {
		return Outcome{}, ErrInvalid
	}
	if result, found, err := operationLookup[Outcome](ctx, s.db, s.now().UnixMilli()); found || err != nil {
		return result, err
	}
	tx, err := s.begin(ctx, ordinary)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	tx.audited = true
	if result, found, err := operationReplay[Outcome](tx); found || err != nil {
		return result, err
	}
	outcome, err := s.sendTx(ctx, tx, caller, to, body, dashboard)
	if err != nil {
		// A signed send keeps why it was not sent in its receipt, so the repeat and outcome
		// give the reason (#695).
		var inactive InactiveRecipient
		if signedOf(ctx) != nil && (errors.As(err, &inactive) || errors.Is(err, ErrPeerNotFound) || errors.Is(err, ErrAliasUnheld)) {
			return Outcome{}, tx.operationRefusal(err)
		}
		return Outcome{}, err
	}
	tx.operationResult(outcome)
	return outcome, tx.Commit()
}

// sendTx lets an explicit work handoff commit its release and notification together.
// Callers validate the body and use ordinary admission when adding a message.
func (s *Store) sendTx(ctx context.Context, tx *writeTx, caller Key, to, body string, dashboard bool) (Outcome, error) {
	now := s.now().UnixMilli()
	if err := activeCaller(ctx, tx.Tx, now, caller, dashboard); err != nil {
		return Outcome{}, err
	}
	family, sessionID, err := s.resolveRecipient(ctx, tx, now, to)
	if err != nil {
		return Outcome{}, err
	}
	sender, err := resolveMessageSender(ctx, tx.Tx, now, caller)
	if err != nil {
		return Outcome{}, err
	}
	seq, err := s.nextInboxSeq(ctx, tx, now, family, sessionID)
	if err != nil {
		return Outcome{}, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO messages(recipient_family,recipient_id,seq,sender_family,
		sender_id,sender_name,sender_session,body,created_at,delivery_updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		family, sessionID, seq, caller.Family, caller.ID, sender.name, sender.session, body, now, now)
	if err != nil {
		return Outcome{}, tx.fail(err)
	}
	if err := bumpInbox(ctx, tx, Key{family, sessionID}); err != nil {
		return Outcome{}, tx.fail(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Outcome{}, err
	}
	submitted := to
	// The outcome names the receiving session by its peer name, and a participant by its
	// address.
	if !isParticipantID(sessionID) {
		if err := tx.QueryRowContext(ctx, `SELECT name FROM names WHERE kind='peer' AND family=? AND session_id=?`,
			family, sessionID).Scan(&to); err != nil {
			return Outcome{}, err
		}
	}
	if p, _ := ctx.Value(auditContextKey{}).(*pendingAudit); p != nil && dashboard {
		// The record names the session that received it: an alias can move later.
		p.target = "to " + to + " bytes " + strconv.Itoa(len(body)) + " message " + strconv.FormatInt(id, 10)
		if submitted != to {
			p.target += " via " + submitted
		}
	}
	return Outcome{ID: id, Recipient: to, Seq: seq, DeliveryState: "waiting", UpdatedAt: now}, nil
}

// resolveRecipient finds the inbox of a local name: a peer's own inbox, or the inbox of
// a held participant address.
func (s *Store) resolveRecipient(ctx context.Context, tx *writeTx, now int64, to string) (family, sessionID string, err error) {
	var kind, repository, holder, role string
	err = tx.QueryRowContext(ctx, `SELECT kind,family,session_id,repository,holder_id,role FROM names WHERE name=?`, to).
		Scan(&kind, &family, &sessionID, &repository, &holder, &role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrPeerNotFound
	}
	if err != nil {
		return "", "", err
	}
	if kind == "alias" {
		held := false
		if holder != "" {
			if held, err = holds(ctx, tx.Tx, now, family, holder, repository, role); err != nil {
				return "", "", err
			}
		}
		if !held {
			return "", "", ErrAliasUnheld
		}
		// A message to an address belongs to the participant: its holder reads it, and a
		// successor finds it unread (chunk 03).
		if err := ensureParticipantInbox(ctx, tx.Tx, now, to); err != nil {
			return "", "", tx.fail(err)
		}
		sessionID = participantKey(to)
	}
	return family, sessionID, nil
}

// nextInboxSeq takes the next sequence of an active inbox.
func (s *Store) nextInboxSeq(ctx context.Context, tx *writeTx, now int64, family, sessionID string) (int64, error) {
	var seq int64
	err := tx.QueryRowContext(ctx, `UPDATE sessions SET last_seq=last_seq+1 WHERE family=? AND id=?
		AND retired_at=0 AND expires_at>? RETURNING last_seq`, family, sessionID, now).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		reason, err := s.inactiveReason(ctx, tx, family, sessionID)
		if err != nil {
			return 0, err
		}
		return 0, InactiveRecipient{reason}
	}
	return seq, err
}

// ReadInbox returns the caller's own messages after a sequence, at most limit of them
// and about one MiB of bodies, so a page always fits a bounded response.
func (s *Store) ReadInbox(ctx context.Context, caller Key, after, limit int64) (Inbox, error) {
	return s.ReadInboxes(ctx, caller, after, nil, limit)
}

// ReadInboxes returns the caller's own messages after after and, while the caller holds a
// participant, the participant's messages after participantAfter (0 when nil). Each inbox
// takes at most limit messages and about one MiB of bodies. A participantAfter from a
// caller that holds no participant is refused with ErrStaleHolder.
func (s *Store) ReadInboxes(ctx context.Context, caller Key, after int64, participantAfter *int64, limit int64) (Inbox, error) {
	return s.readInboxes(ctx, caller, &after, participantAfter, false, limit)
}

// ReadUnread is ReadInboxes for a reader that gives no start (#909): an inbox whose start is
// nil is read after its acknowledged sequence, so a reader that gives no cursor gets only the
// messages that it has not acknowledged, not the whole retained history. A given start
// keeps its meaning.
func (s *Store) ReadUnread(ctx context.Context, caller Key, after, participantAfter *int64, limit int64) (Inbox, error) {
	return s.readInboxes(ctx, caller, after, participantAfter, true, limit)
}

func (s *Store) readInboxes(ctx context.Context, caller Key, afterArg, participantAfter *int64, unread bool, limit int64) (Inbox, error) {
	if limit == 0 {
		limit = 50
	}
	if afterArg != nil && *afterArg < 0 || limit < 1 || limit > 100 || participantAfter != nil && *participantAfter < 0 {
		return Inbox{}, ErrInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Inbox{}, err
	}
	defer tx.Rollback()
	now := s.now().UnixMilli()
	if err := active(ctx, tx, now, caller); err != nil {
		return Inbox{}, err
	}
	address, err := heldAddress(ctx, tx, now, caller)
	if err != nil {
		return Inbox{}, err
	}
	if participantAfter != nil && address == "" {
		return Inbox{}, staleHolder(ctx, tx, now, caller)
	}
	after := int64(0)
	if afterArg != nil {
		after = *afterArg
	} else if err := tx.QueryRowContext(ctx, `SELECT acked_through FROM sessions WHERE family=? AND id=?`, caller.Family, caller.ID).Scan(&after); err != nil {
		return Inbox{}, err
	}
	result := Inbox{Messages: []Message{}}
	if result.LastSeq, result.AckedThrough, result.More, err = readMessages(ctx, tx, caller, after, limit, "session", &result.Messages); err != nil {
		return Inbox{}, err
	}
	if address != "" {
		from := int64(0)
		if participantAfter != nil {
			from = *participantAfter
		}
		p := &ParticipantInbox{Address: address}
		// The participant's inbox row exists once a message was sent to the address.
		var rows int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE family=? AND id=?`, caller.Family, participantKey(address)).Scan(&rows); err != nil {
			return Inbox{}, err
		}
		if rows == 1 && participantAfter == nil && unread {
			if err := tx.QueryRowContext(ctx, `SELECT acked_through FROM sessions WHERE family=? AND id=?`, caller.Family, participantKey(address)).Scan(&from); err != nil {
				return Inbox{}, err
			}
		}
		if rows == 1 {
			if p.LastSeq, p.AckedThrough, p.More, err = readMessages(ctx, tx, Key{caller.Family, participantKey(address)}, from, limit, "participant", &result.Messages); err != nil {
				return Inbox{}, err
			}
		}
		result.Participant = p
		participantAfter = &from
	}
	tx.Rollback()
	for i := range result.Messages {
		result.Messages[i].AcknowledgedVia = agentAckVia(result.Messages[i].AcknowledgedVia)
	}
	s.markRead(ctx, caller, address, after, participantAfter, result.Messages)
	s.noteCycleInboxRead(ctx, caller)
	return result, nil
}

// agentAckVia is an acknowledgement's operation as an agent sees it: a maintainer's
// acknowledgement, from the dashboard or a maintainer client, reads as maintainer, because
// agents do not see the maintainer's client (PDR 009, Decision 4).
func agentAckVia(via string) string {
	if via == "dashboard" || strings.HasPrefix(via, "mcp:") {
		return "maintainer"
	}
	return via
}

// markRead records the highest sequence that a read returned from each inbox (#250): the
// wake loop sends no further notice for those messages. A read that started above the
// inbox's handled sequence skipped messages and records nothing. It is progress and may use
// the reserve. When it cannot be written, the read is still returned; the recipient then
// gets one more notice for messages it has read.
func (s *Store) markRead(ctx context.Context, caller Key, address string, after int64, participantAfter *int64, messages []Message) {
	type read struct{ after, through int64 }
	reads := map[Key]read{}
	for _, m := range messages {
		inbox, from := caller, after
		if m.Inbox == "participant" {
			inbox, from = Key{caller.Family, participantKey(address)}, 0
			if participantAfter != nil {
				from = *participantAfter
			}
		}
		reads[inbox] = read{from, max(reads[inbox].through, m.Seq)}
	}
	if len(reads) == 0 {
		return
	}
	tx, err := s.begin(ctx, control)
	if err != nil {
		return
	}
	defer tx.Rollback()
	if address != "" {
		// A holder change after the read has reset the participant's read for the new
		// holder; the former holder's read must not advance it (#250).
		held, err := heldAddress(ctx, tx.Tx, s.now().UnixMilli(), caller)
		if err != nil {
			return
		}
		if held != address {
			delete(reads, Key{caller.Family, participantKey(address)})
		}
	}
	for inbox, r := range reads {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET read_through=? WHERE family=? AND id=? AND read_through<?
			AND max(read_through,acked_through)>=?`, r.through, inbox.Family, inbox.ID, r.through, r.after); err != nil {
			tx.fail(err)
			return
		}
	}
	tx.Commit()
}

// ackedBy is the name that an acknowledgement records for its session: the peer name, or
// maintainer for the dashboard.
func ackedBy(ctx context.Context, tx *sql.Tx, caller Key) (string, error) {
	if caller == maintainerKey {
		return "maintainer", nil
	}
	var name string
	err := tx.QueryRowContext(ctx, `SELECT name FROM names WHERE kind='peer' AND family=? AND session_id=?`,
		caller.Family, caller.ID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return caller.Family, nil
	}
	return name, err
}

// readMessages appends the messages of one inbox after a sequence and returns its sequence
// state and whether more remain.
func readMessages(ctx context.Context, tx *sql.Tx, inbox Key, after, limit int64, kind string, messages *[]Message) (last, acked int64, more bool, err error) {
	if err := tx.QueryRowContext(ctx, `SELECT last_seq,acked_through FROM sessions WHERE family=? AND id=?`,
		inbox.Family, inbox.ID).Scan(&last, &acked); err != nil {
		return 0, 0, false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,seq,sender_family,sender_name,sender_session,body,created_at,delivery_state,delivery_reason,maintainer_ack,
		ack_session,ack_via,room_id,room_revision,room_event,room_seq,room_origin,system_kind,cycle_id,cycle_enable_revision,
		CASE WHEN link_pair IS NULL THEN '' ELSE 'link' END,decision_notice,COALESCE(link_pair,'') FROM messages
		WHERE recipient_family=? AND recipient_id=? AND seq>? ORDER BY seq LIMIT ?`,
		inbox.Family, inbox.ID, after, limit+1)
	if err != nil {
		return 0, 0, false, err
	}
	defer rows.Close()
	size, count := 0, int64(0)
	for rows.Next() {
		var m Message
		var maintainer bool
		var room RoomEvent
		var notice, pair string
		if err := rows.Scan(&m.ID, &m.Seq, &m.SenderFamily, &m.SenderName, &m.SenderSession, &m.Body, &m.CreatedAt, &m.DeliveryState, &m.DeliveryReason, &maintainer,
			&m.AcknowledgedSession, &m.AcknowledgedVia, &room.RoomID, &room.Revision, &room.Event, &room.Seq, &room.Origin,
			&m.SystemKind, &m.CycleID, &m.CycleEnableRevision, &m.Origin, &notice, &pair); err != nil {
			return 0, 0, false, err
		}
		if m.SystemKind == noticeKind {
			m.DecisionNotice = projectNotice(notice, pair, m.SenderName)
		}
		if room.RoomID != "" {
			m.Room = &room
		}
		// The bound counts bodies with room and system metadata, at most 128 bytes more
		// per message.
		extra := len(room.RoomID) + len(room.Event) + len(m.SystemKind) + len(m.CycleID) + len(notice) + len(pair)
		if count == limit || (count > 0 && size+len(m.Body)+extra > 1<<20) {
			more = true
			break
		}
		size += len(m.Body) + extra
		count++
		m.Acknowledged = m.Seq <= acked
		m.AcknowledgedBy = acknowledgedBy(m.Acknowledged, maintainer)
		if !m.Acknowledged {
			m.AcknowledgedSession, m.AcknowledgedVia = "", ""
		}
		m.Inbox = kind
		*messages = append(*messages, m)
	}
	return last, acked, more, rows.Err()
}

// Ack acknowledges the caller's own inbox through a sequence. Acknowledgement only moves
// forward; an earlier sequence leaves it unchanged.
func (s *Store) Ack(ctx context.Context, caller Key, through int64) (int64, error) {
	return s.ack(ctx, caller, through, false)
}

// AckParticipant acknowledges the inbox of the participant that the caller holds through
// a sequence, and records the caller as the session that made it. A caller that does not
// hold it is refused with ErrStaleHolder and nothing changes.
func (s *Store) AckParticipant(ctx context.Context, caller Key, through int64) (string, int64, error) {
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	if err := s.waitWakeInFlight(ctx, caller); err != nil {
		return "", 0, err
	}
	if through < 0 {
		return "", 0, ErrInvalid
	}
	tx, err := s.begin(ctx, control)
	if err != nil {
		return "", 0, err
	}
	defer tx.Rollback()
	tx.audited = true
	now := s.now().UnixMilli()
	if err := active(ctx, tx.Tx, now, caller); err != nil {
		return "", 0, err
	}
	address, err := heldAddress(ctx, tx.Tx, now, caller)
	if err != nil {
		return "", 0, err
	}
	if address == "" {
		return "", 0, staleHolder(ctx, tx.Tx, now, caller)
	}
	if err := ensureParticipantInbox(ctx, tx.Tx, now, address); err != nil {
		return "", 0, tx.fail(err)
	}
	inbox := participantKey(address)
	var last, acked int64
	if err := tx.QueryRowContext(ctx, `SELECT last_seq,acked_through FROM sessions WHERE family=? AND id=?`,
		caller.Family, inbox).Scan(&last, &acked); err != nil {
		return "", 0, err
	}
	if through > last {
		return "", 0, ErrAckBeyondLast
	}
	if through > acked {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET acked_through=?,acked_by=? WHERE family=? AND id=?`,
			through, caller.Family+":"+caller.ID, caller.Family, inbox); err != nil {
			return "", 0, tx.fail(err)
		}
		name, err := ackedBy(ctx, tx.Tx, caller)
		if err != nil {
			return "", 0, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET ack_session=?,ack_via='participant_ack' WHERE recipient_family=?
			AND recipient_id=? AND seq>? AND seq<=?`, name, caller.Family, inbox, acked, through); err != nil {
			return "", 0, tx.fail(err)
		}
		acked = through
	}
	return address, acked, tx.Commit()
}

// ack acknowledges an inbox through a sequence. The dashboard acknowledges any existing
// inbox as the maintainer, also of an expired or retired session, and marks the newly
// acknowledged messages; a negative through means the newest sequence at this moment.
func (s *Store) ack(ctx context.Context, caller Key, through int64, dashboard bool) (int64, error) {
	return s.ackIf(ctx, caller, through, dashboard, 0)
}

// ackAt is the maintainer's clear of a session's whole inbox at the session's revision, as a
// bulk clear selected it (#388): a session that changed since is refused with ErrConflict.
func (s *Store) ackAt(ctx context.Context, k Key, revision int64) (int64, error) {
	if revision < 1 {
		return 0, ErrInvalid
	}
	return s.ackIf(ctx, k, -1, true, revision)
}

// ackIf is ack, refused with ErrConflict when revision is positive and the session's revision
// differs, checked in the acknowledging transaction.
func (s *Store) ackIf(ctx context.Context, caller Key, through int64, dashboard bool, revision int64) (int64, error) {
	s.wake.mu.Lock()
	defer s.wake.mu.Unlock()
	if err := s.waitWakeInFlight(ctx, caller); err != nil {
		return 0, err
	}
	if through < 0 && !dashboard {
		return 0, ErrInvalid
	}
	// Acknowledgement is progress; it may use the reserve.
	tx, err := s.begin(ctx, control)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	tx.audited = true
	if result, found, err := operationReplay[int64](tx); found || err != nil {
		return result, err
	}
	if !dashboard {
		if err := active(ctx, tx.Tx, s.now().UnixMilli(), caller); err != nil {
			return 0, err
		}
	}
	var last, acked, current int64
	err = tx.QueryRowContext(ctx, `SELECT last_seq,acked_through,revision FROM sessions WHERE family=? AND id=?`,
		caller.Family, caller.ID).Scan(&last, &acked, &current)
	if dashboard && errors.Is(err, sql.ErrNoRows) {
		return 0, ErrMissing
	}
	if err != nil {
		return 0, err
	}
	if revision > 0 && current != revision {
		return 0, ErrConflict
	}
	if through < 0 {
		through = last
	}
	if through > last {
		return 0, ErrAckBeyondLast
	}
	if through > acked {
		if _, err := tx.ExecContext(ctx, `UPDATE sessions SET acked_through=? WHERE family=? AND id=?`,
			through, caller.Family, caller.ID); err != nil {
			return 0, tx.fail(err)
		}
		// maintainer_ack 0 becomes 1 without a payload byte; the session and the operation
		// that acknowledged each message are recorded with it (#250). A maintainer client
		// records its own origin, such as mcp:NAME (PDR 009, Decision 4).
		name, via, flag := "maintainer", "dashboard", 1
		if origin := originOf(ctx); origin != "" {
			via = origin
		}
		if !dashboard {
			if name, err = ackedBy(ctx, tx.Tx, caller); err != nil {
				return 0, err
			}
			via, flag = "ack", 0
		}
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET maintainer_ack=max(maintainer_ack,?),ack_session=?,ack_via=?
			WHERE recipient_family=? AND recipient_id=? AND seq>? AND seq<=?`, flag, name, via, caller.Family, caller.ID, acked, through); err != nil {
			return 0, tx.fail(err)
		}
		if err := bumpInbox(ctx, tx, caller); err != nil {
			return 0, tx.fail(err)
		}
		acked = through
	}
	tx.operationResult(acked)
	return acked, tx.Commit()
}

// MessageOutcome reports the delivery and acknowledgement state of a message the
// caller sent (#82). Another sender's message reads as not found.
func (s *Store) MessageOutcome(ctx context.Context, caller Key, id int64) (Outcome, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback()
	if err := active(ctx, tx, s.now().UnixMilli(), caller); err != nil {
		return Outcome{}, err
	}
	var result Outcome
	var maintainer bool
	err = tx.QueryRowContext(ctx, `SELECT m.id,CASE WHEN substr(m.recipient_id,1,12)='participant:' THEN substr(m.recipient_id,13) ELSE COALESCE(n.name,'') END,m.seq,m.delivery_state,m.delivery_reason,
		m.wake_reason,m.wake_notices,m.delivery_updated_at,m.seq<=s.acked_through,m.maintainer_ack,m.ack_session,m.ack_via FROM messages m
		JOIN sessions s ON s.family=m.recipient_family AND s.id=m.recipient_id
		LEFT JOIN names n ON n.kind='peer' AND n.family=m.recipient_family AND n.session_id=m.recipient_id
		WHERE m.id=? AND m.sender_family=? AND m.sender_id=?`, id, caller.Family, caller.ID).
		Scan(&result.ID, &result.Recipient, &result.Seq, &result.DeliveryState, &result.DeliveryReason, &result.WakeReason, &result.Notices,
			&result.UpdatedAt, &result.Acknowledged, &maintainer, &result.AcknowledgedSession, &result.AcknowledgedVia)
	if errors.Is(err, sql.ErrNoRows) {
		// An ID that the daemon issued and no longer holds was deleted by retention or a
		// purge (#216); its outcome is the fixed state deleted, whichever session sent it.
		var issued int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(seq),0) FROM sqlite_sequence WHERE name='messages'`).Scan(&issued); err != nil {
			return Outcome{}, err
		}
		if id > 0 && id <= issued {
			if err := tx.QueryRowContext(ctx, `SELECT 1 FROM messages WHERE id=?`, id).Scan(new(int)); errors.Is(err, sql.ErrNoRows) {
				return Outcome{ID: id, DeliveryState: "deleted"}, nil
			}
		}
		return Outcome{}, ErrMessageNotFound
	}
	result.AcknowledgedBy = acknowledgedBy(result.Acknowledged, maintainer)
	result.AcknowledgedVia = agentAckVia(result.AcknowledgedVia)
	if !result.Acknowledged {
		result.AcknowledgedSession, result.AcknowledgedVia = "", ""
	}
	return result, err
}

// SetDelivery records a message's delivery state. A failed state carries a reason and
// the others carry none, so each message has exactly one state. The wake adapters of
// chunk 04 are its callers.
func (s *Store) SetDelivery(ctx context.Context, id int64, state, reason string) error {
	switch {
	case state == "failed" && reason != "" && len(reason) <= 256:
	case (state == "waiting" || state == "notified" || state == "uncertain") && reason == "":
	default:
		return ErrInvalid
	}
	// Delivery state is progress on a stored message; it may use the reserve.
	tx, err := s.begin(ctx, control)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE messages SET delivery_state=?,delivery_reason=?,delivery_updated_at=? WHERE id=?`,
		state, reason, s.now().UnixMilli(), id)
	if err != nil {
		return tx.fail(err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, ErrMessageNotFound)
	}
	return tx.Commit()
}
