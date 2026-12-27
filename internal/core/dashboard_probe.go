package core

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"
)

const (
	dashboardReadWorkers    = 8
	dashboardProbeBudget    = 3 * time.Second
	dashboardDialogBudget   = time.Second
	dashboardRolloutHitTTL  = 15 * time.Second
	dashboardRolloutMissTTL = 5 * time.Second
	dashboardRolloutLimit   = 256
)

type dashboardRolloutKey struct {
	home, thread string
}

type dashboardRolloutEntry struct {
	path    string
	expires time.Time
}

type dashboardRolloutCache struct {
	mu      sync.Mutex
	entries map[dashboardRolloutKey]dashboardRolloutEntry
}

func codexProbeRolloutPath(ctx context.Context, home, thread string) (string, error) {
	if page := dashboardCyclesFromContext(ctx); page != nil && page.rollouts != nil {
		return page.rollouts.path(home, thread, time.Now)
	}
	return codexRolloutPath(home, thread)
}

func (c *dashboardRolloutCache) path(home, thread string, now func() time.Time) (string, error) {
	key := dashboardRolloutKey{home, thread}
	checkedAt := now()
	c.mu.Lock()
	cached, found := c.entries[key]
	c.mu.Unlock()
	if found && checkedAt.Before(cached.expires) {
		if cached.path == "" {
			return "", nil
		}
		if _, err := os.Stat(cached.path); err == nil {
			return cached.path, nil
		}
	}

	path, err := codexRolloutPath(home, thread)
	c.mu.Lock()
	defer c.mu.Unlock()
	// Leave a result that another read published while this lookup was in progress.
	if current, ok := c.entries[key]; ok && (!found || current != cached) {
		return path, err
	}
	if err != nil {
		delete(c.entries, key)
		return "", err
	}
	ttl := dashboardRolloutHitTTL
	if path == "" {
		ttl = dashboardRolloutMissTTL
	}
	if c.entries == nil {
		c.entries = make(map[dashboardRolloutKey]dashboardRolloutEntry)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= dashboardRolloutLimit {
		var oldest dashboardRolloutKey
		var expiry time.Time
		for candidate, entry := range c.entries {
			if expiry.IsZero() || entry.expires.Before(expiry) {
				oldest, expiry = candidate, entry.expires
			}
		}
		delete(c.entries, oldest)
	}
	c.entries[key] = dashboardRolloutEntry{path: path, expires: checkedAt.Add(ttl)}
	return path, nil
}

// dashboardReads bounds live reads across requests. Workers keep their slots until they
// actually finish, including reads that cannot honor cancellation. The caller owns the
// returned results and can render immediately at the deadline.
func dashboardReads[T any](ctx context.Context, slots chan struct{}, rows []int, read func(context.Context, int) (T, bool)) map[int]T {
	return dashboardReadRows(ctx, rows, func(ctx context.Context, row int) (T, bool) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			return read(ctx, row)
		default:
			var empty T
			return empty, false
		}
	})
}

func dashboardReadRows[T any](ctx context.Context, rows []int, read func(context.Context, int) (T, bool)) map[int]T {
	type result struct {
		row      int
		value    T
		complete bool
	}
	if len(rows) == 0 {
		return nil
	}
	jobs := make(chan int, len(rows))
	for _, row := range rows {
		jobs <- row
	}
	close(jobs)
	results := make(chan result, len(rows))
	for range min(dashboardReadWorkers, len(rows)) {
		go func() {
			for row := range jobs {
				if ctx.Err() != nil {
					return
				}
				value, complete := read(ctx, row)
				results <- result{row, value, complete && ctx.Err() == nil}
			}
		}()
	}
	completed := make(map[int]T, len(rows))
	for range rows {
		select {
		case out := <-results:
			if out.complete {
				completed[out.row] = out.value
			}
		case <-ctx.Done():
			// Keep any completed reads already delivered by the workers.
			for {
				select {
				case out := <-results:
					if out.complete {
						completed[out.row] = out.value
					}
				default:
					return completed
				}
			}
		}
	}
	return completed
}

// bulkContextProbes uses the dashboard's shared probe capacity, waiting for a slot
// within the probe budget. Leave the rest of the HTTP write window for the ordered
// transactions and audits. Probes have no page cache and never mutate the store.
func (s *Store) bulkContextProbes(ctx context.Context, selections []dashboardBulkSelection) map[int]CycleProbe {
	var indices []int
	for i, selection := range selections {
		if selection.err == nil {
			indices = append(indices, i)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, dashboardProbeBudget)
	defer cancel()
	probe := contextCycleProbe
	return dashboardReadRows(ctx, indices, func(ctx context.Context, i int) (CycleProbe, bool) {
		select {
		case s.dashboardProbeSlots <- struct{}{}:
			defer func() { <-s.dashboardProbeSlots }()
		case <-ctx.Done():
			return CycleProbe{}, false
		}
		if ctx.Err() != nil {
			return CycleProbe{}, false
		}
		return probe(s, ctx, selections[i].key), true
	})
}

func (s *Store) dashboardContextRows(ctx context.Context, sessions []Session, enables map[Key]ContextEnable, now int64, page *dashboardCycles) []contextRow {
	indices := make([]int, len(sessions))
	for i := range indices {
		indices[i] = i
	}
	probeCtx, cancelProbes := context.WithTimeout(ctx, dashboardProbeBudget)
	probe := contextCycleProbe
	probed := dashboardReads(probeCtx, s.dashboardProbeSlots, indices, func(ctx context.Context, i int) (contextRow, bool) {
		session := sessions[i]
		return s.contextRowWithCycles(ctx, session, enables[Key{session.Family, session.ID}], now, page, probe), true
	})
	cancelProbes()

	rows := make([]contextRow, len(sessions))
	var waiting []int
	for i, session := range sessions {
		if row, ok := probed[i]; ok {
			rows[i] = row
			continue
		}
		key := Key{session.Family, session.ID}
		rows[i] = s.contextRowWithCycles(ctx, session, enables[key], now, page, nil)
		if rows[i].Managed != nil && rows[i].Managed.State == cycleWaitingPrompt {
			rows[i].DialogTimedOut = true
			waiting = append(waiting, i)
		}
	}

	if len(waiting) == 0 {
		return rows
	}

	dialogCtx, cancelDialogs := context.WithTimeout(ctx, dashboardDialogBudget)
	defer cancelDialogs()
	dialogs := dashboardReads(dialogCtx, s.dashboardDialogSlots, waiting, func(ctx context.Context, i int) (*CycleDialog, bool) {
		session := sessions[i]
		cycle := page.rows[Key{session.Family, session.ID}].cycle
		dialog, err := s.cycleDialogFromPage(ctx, cycle, page)
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return nil, false
		}
		if err != nil || dialog.Digest == "" {
			return nil, true
		}
		return &dialog, true
	})
	for i, dialog := range dialogs {
		rows[i].Dialog, rows[i].DialogTimedOut = dialog, false
	}
	return rows
}
