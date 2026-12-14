package core

import (
	"net/http"

	"github.com/rwcii/koinon/internal/link"
)

// messageRoutes adds the message API. Every request names its caller, which must be an
// active session; a caller reads and acknowledges only its own inbox.
func (d *Daemon) messageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/wake/agy-stop", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller Key `json:"caller"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		if request.Caller.Family != "agy" || !validKey(request.Caller.Family, request.Caller.ID) {
			failure(w, ErrInvalid)
			return
		}
		d.store.wake.mu.Lock()
		defer d.store.wake.mu.Unlock()
		notice, err := d.store.offerWake(r.Context(), request.Caller)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "notice": notice})
	})
	mux.HandleFunc("POST /v1/peers", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller Key `json:"caller"`
			// SameRepository and Active narrow the list (#909): a pickup needs its own team,
			// not every session that this computer and its paired computers know.
			SameRepository bool `json:"same_repository"`
			Active         bool `json:"active"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		d.store.ToolCall(request.Caller)
		items, truncated, err := d.store.Peers(r.Context(), request.Caller, PeersFilter{
			SameRepository: request.SameRepository,
			Active:         request.Active,
		})
		if err != nil {
			failure(w, err)
			return
		}
		if !request.SameRepository {
			items = append(items, d.remoteRows()...)
		}
		items = filterPeers(items, request.SameRepository, request.Active)
		respond(w, 200, map[string]any{"ok": true, "peers": items, "truncated": truncated})
	})
	mux.HandleFunc("POST /v1/messages/send", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller Key    `json:"caller"`
			To     string `json:"to"`
			Body   string `json:"body"`
			// ReplyTo is a received message from another computer: the reply goes back to its
			// sender on the pair it came from (#670 chunk 03).
			ReplyTo int64 `json:"reply_to"`
		}
		if err := decodeLimit(w, r, &request, 6*maxBody+4096); err != nil {
			failure(w, err)
			return
		}
		d.store.ToolCall(request.Caller)
		if request.ReplyTo < 0 {
			failure(w, ErrInvalid)
			return
		}
		if request.ReplyTo > 0 || link.IsRemoteAddress(request.To) {
			result, err := d.linkSend(r.Context(), &request.Caller, request.To, request.Body, request.ReplyTo)
			if err != nil {
				failure(w, err)
				return
			}
			respond(w, 200, map[string]any{"ok": true, "message": result})
			return
		}
		result, err := d.store.Send(r.Context(), request.Caller, request.To, request.Body)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "message": result})
	})
	mux.HandleFunc("POST /v1/inbox/read", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller           Key    `json:"caller"`
			After            *int64 `json:"after"`
			ParticipantAfter *int64 `json:"participant_after"`
			Limit            int64  `json:"limit"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		d.store.ToolCall(request.Caller)
		// An absent after reads after the acknowledged sequence (#909).
		result, err := d.store.ReadUnread(r.Context(), request.Caller, request.After, request.ParticipantAfter, request.Limit)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "inbox": result})
	})
	mux.HandleFunc("POST /v1/inbox/ack", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller             Key    `json:"caller"`
			Through            int64  `json:"through"`
			ParticipantThrough *int64 `json:"participant_through"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		d.store.ToolCall(request.Caller)
		reply := map[string]any{"ok": true}
		// The participant inbox is acknowledged first, so a stale holder changes nothing.
		if request.ParticipantThrough != nil {
			address, acked, err := d.store.AckParticipant(r.Context(), request.Caller, *request.ParticipantThrough)
			if err != nil {
				failure(w, err)
				return
			}
			reply["participant"] = map[string]any{"address": address, "acked_through": acked}
		}
		acked, err := d.store.Ack(r.Context(), request.Caller, request.Through)
		if err != nil {
			failure(w, err)
			return
		}
		reply["acked_through"] = acked
		respond(w, 200, reply)
	})
	mux.HandleFunc("POST /v1/messages/outcome", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Caller    Key    `json:"caller"`
			MessageID int64  `json:"message_id"`
			LinkID    string `json:"link_id"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		d.store.ToolCall(request.Caller)
		// Exactly one of message_id and link_id (#670 chunk 03).
		if (request.MessageID != 0) == (request.LinkID != "") {
			failure(w, ErrInvalid)
			return
		}
		var result Outcome
		var err error
		if request.LinkID != "" {
			result, err = d.store.linkOutcome(r.Context(), request.Caller, request.LinkID)
		} else {
			result, err = d.store.MessageOutcome(r.Context(), request.Caller, request.MessageID)
		}
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "message": result})
	})
	mux.HandleFunc("POST /v1/monitor", func(w http.ResponseWriter, r *http.Request) {
		var request MonitorRequest
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		d.store.ToolCall(request.Caller)
		result, err := d.store.MonitorManage(r.Context(), request)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "monitor": result})
	})
	mux.HandleFunc("POST /v1/sessions/registered", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Family         string               `json:"family"`
			SessionID      string               `json:"session_id"`
			ClaudeReporter *ObservationReporter `json:"claude_reporter,omitempty"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		caller := Key{Family: request.Family, ID: request.SessionID}
		registered, err := d.store.SessionRegistered(r.Context(), caller)
		if err == nil && !registered && request.ClaudeReporter != nil && caller.Family == "claude" {
			if moved, moveErr := d.store.claudeObservationCaller(r.Context(), caller, *request.ClaudeReporter); moveErr == nil {
				registered, err = d.store.SessionRegistered(r.Context(), moved)
			}
		}
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "registered": registered})
	})
	mux.HandleFunc("POST /v1/monitor/event", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Family         string               `json:"family"`
			SessionID      string               `json:"session_id"`
			Kind           string               `json:"kind"`
			Excerpt        string               `json:"excerpt"`
			EventID        string               `json:"event_id,omitempty"`
			ClaudeReporter *ObservationReporter `json:"claude_reporter,omitempty"`
		}
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		ctx := r.Context()
		caller := Key{Family: request.Family, ID: request.SessionID}
		if request.ClaudeReporter != nil {
			if caller.Family != "claude" {
				failure(w, ErrInvalid)
				return
			}
			var err error
			caller, err = d.store.claudeObservationCaller(ctx, caller, *request.ClaudeReporter)
			if err != nil {
				failure(w, err)
				return
			}
		}
		if err := d.store.ReportHookPaneAlert(ctx, caller, request.Kind, request.Excerpt, request.EventID); err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("POST /v1/fix-loop/record", func(w http.ResponseWriter, r *http.Request) {
		var request FixLoopRecordRequest
		if err := decodeLimit(w, r, &request, 65536); err != nil {
			failure(w, err)
			return
		}
		if request.Caller.Family != "" && request.Caller.ID != "" {
			d.store.ToolCall(request.Caller)
		}
		item, err := d.store.RecordReviewOutcome(r.Context(), request)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "fix_loop": item})
	})
	mux.HandleFunc("POST /v1/fix-loop/status", func(w http.ResponseWriter, r *http.Request) {
		var request FixLoopStatusRequest
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		if request.Caller.Family != "" && request.Caller.ID != "" {
			d.store.ToolCall(request.Caller)
		}
		result, err := d.store.FixLoopStatus(r.Context(), request)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "fix_loop": result})
	})
	mux.HandleFunc("POST /v1/fix-loop/release", func(w http.ResponseWriter, r *http.Request) {
		var request FixLoopReleaseRequest
		if err := decode(w, r, &request); err != nil {
			failure(w, err)
			return
		}
		if request.Caller.Family != "" && request.Caller.ID != "" {
			d.store.ToolCall(request.Caller)
		}
		item, err := d.store.ReleaseFixLoop(r.Context(), request)
		if err != nil {
			failure(w, err)
			return
		}
		respond(w, 200, map[string]any{"ok": true, "fix_loop": item})
	})
}
