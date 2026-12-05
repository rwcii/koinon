package core

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSingleEnableAllowsARenewalAfterPageLoad(t *testing.T) {
	d, root := startTestDaemon(t)
	s := d.store
	ctx := context.Background()
	if err := s.SetContextPolicy(roomCtx("context-family-settings"), "agy", ContextHandoffCycle, 70); err != nil {
		t.Fatal(err)
	}
	agent := join(t, s, "agy", "synthetic-single", "")
	previous := contextCycleProbe
	t.Cleanup(func() { contextCycleProbe = previous })
	contextCycleProbe = func(_ *Store, _ context.Context, _ Key) CycleProbe {
		return CycleProbe{Entry: "koinon-pickup"}
	}

	client := newActionClient(t, d, root)
	page := dashboardDo(t, d, "GET", "/dashboard/sessions", client.cookie, nil, nil)
	formPattern := regexp.MustCompile(`action="/dashboard/actions/context-enable"[^>]*>([^<]*(?:<input[^>]*>[^<]*)+)`)
	button := formPattern.FindStringSubmatch(page.body)
	if page.status != http.StatusOK || button == nil {
		t.Fatalf("single Enable form missing, status %d", page.status)
	}
	values := url.Values{}
	fields := regexp.MustCompile(`name="(peer|revision|fence|if_revision|enabled)" value="([^"]*)"`)
	for _, field := range fields.FindAllStringSubmatch(button[1], -1) {
		values.Set(field[1], field[2])
	}
	fence := values.Get("fence")
	if len(fence) != 64 || values.Get("peer") != agent.Name || values.Get("revision") != strconv.FormatInt(agent.Revision, 10) {
		t.Fatalf("unexpected Enable form: %v", values)
	}
	renewed, err := s.Mutate(ctx, Mutation{Family: agent.Family, ID: agent.ID, IfRevision: agent.Revision}, false)
	if err != nil || renewed.Revision <= agent.Revision {
		t.Fatalf("renewal: %+v %v", renewed, err)
	}
	values.Set("fence", "XYZ")
	if got := client.do("context-enable", values); got != "invalid_request" {
		t.Fatalf("malformed fence: %s", got)
	}
	values.Set("fence", fence)
	if got := client.do("context-enable", values); got != "context_enable_saved" {
		t.Fatalf("renewal between load and single Enable: %s", got)
	}
	enables, err := s.contextEnables(ctx)
	enable := enables[Key{agent.Family, agent.ID}]
	if err != nil || !enable.Enabled || enable.Revision != 1 {
		t.Fatalf("Enable after renewal: %+v %v", enable, err)
	}
}

func TestBulkPartialNoticeCapsShownRefusals(t *testing.T) {
	refusals := make([]string, 23)
	for i := range refusals {
		refusals[i] = "synthetic-" + strconv.Itoa(i) + "=revision_changed"
	}
	got := bulkPartialNotice(refusals)
	if strings.Count(got, "the session changed since the page was loaded.") != 20 ||
		!strings.Contains(got, "synthetic-19:") || strings.Contains(got, "synthetic-20:") ||
		!strings.HasSuffix(got, "3 more were refused.") {
		t.Fatalf("bulk notice: %q", got)
	}
}

// A plain renewal between page load and bulk Enable moves the session revision and does
// not refuse the agy session. A later change of the host still refuses, and the notice
// names that session and the reason (#907).
func TestBulkEnableAllowsARenewalAfterPageLoad(t *testing.T) {
	d, root := startTestDaemon(t)
	s := d.store
	ctx := context.Background()
	if err := s.SetContextPolicy(roomCtx("context-family-settings"), "agy", ContextHandoffCycle, 70); err != nil {
		t.Fatal(err)
	}
	a := join(t, s, "agy", "synthetic-agy", "")
	previous := contextCycleProbe
	t.Cleanup(func() { contextCycleProbe = previous })
	contextCycleProbe = func(_ *Store, _ context.Context, k Key) CycleProbe {
		if k.ID == a.ID {
			return CycleProbe{Entry: "koinon-pickup"}
		}
		return CycleProbe{Reason: "host_unpinned"}
	}
	client := newActionClient(t, d, root)
	page := dashboardDo(t, d, "GET", "/dashboard/sessions", client.cookie, nil, nil)
	fenceField := regexp.MustCompile(`name="fence:` + regexp.QuoteMeta(a.Family+":"+a.ID) + `" value="([0-9a-f]{64})"`)
	revisionField := regexp.MustCompile(`name="s" value="` + regexp.QuoteMeta(a.Family+":"+a.ID+":") + `([0-9]+)"`)
	fence := fenceField.FindStringSubmatch(page.body)
	shown := revisionField.FindStringSubmatch(page.body)
	if page.status != 200 || fence == nil || shown == nil {
		t.Fatalf("page fence: status %d fence %v revision %v", page.status, fence, shown)
	}
	pageRevision, err := strconv.ParseInt(shown[1], 10, 64)
	if err != nil || pageRevision != a.Revision {
		t.Fatalf("page revision %q, session %d: %v", shown[1], a.Revision, err)
	}
	renewed, err := s.Mutate(ctx, Mutation{Family: a.Family, ID: a.ID, IfRevision: a.Revision}, false)
	if err != nil || renewed.Revision <= a.Revision {
		t.Fatalf("renew: %+v %v", renewed, err)
	}
	form := url.Values{"action": {"context-on"}}
	form.Add("s", a.Family+":"+a.ID+":"+strconv.FormatInt(pageRevision, 10))
	form.Set("enable:"+a.Family+":"+a.ID, "0")
	form.Set("fence:"+a.Family+":"+a.ID, fence[1])
	if got := client.do("bulk", form); got != "bulk_applied" {
		t.Fatalf("renewal between load and Enable: %s", got)
	}
	enables, err := s.contextEnables(ctx)
	if err != nil || !enables[Key{a.Family, a.ID}].Enabled || enables[Key{a.Family, a.ID}].Revision != 1 {
		t.Fatalf("enable: %+v %v", enables[Key{a.Family, a.ID}], err)
	}
	records := auditAll(t, s)
	if records[0].Action != "context-enable" || records[0].Result != "accepted" || records[0].Reason != "" {
		t.Fatalf("audit: %+v", records[0])
	}

	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET host_pid=host_pid+1 WHERE family=? AND id=?`, a.Family, a.ID); err != nil {
		t.Fatal(err)
	}
	form.Set("enable:"+a.Family+":"+a.ID, "1")
	form.Set("csrf", client.csrf)
	refused := dashboardDo(t, d, "POST", "/dashboard/actions/bulk", client.cookie, client.sameOrigin, form)
	location, err := url.Parse(refused.header.Get("Location"))
	if refused.status != http.StatusSeeOther || err != nil || location.Query().Get("notice") != "bulk_partial" {
		t.Fatalf("changed host: %d %q %v", refused.status, refused.header.Get("Location"), err)
	}
	if got := location.Query()["refused"]; len(got) != 1 || got[0] != a.Name+"=revision_changed" {
		t.Fatalf("refused query: %v", got)
	}
	again := dashboardDo(t, d, "GET", location.RequestURI(), client.cookie, nil, nil)
	want := a.Name + ": the session changed since the page was loaded."
	if again.status != 200 || !strings.Contains(again.body, `<p class="notice" role="status">Some selected sessions were refused. `+want+`</p>`) {
		t.Fatalf("notice lacks %q", want)
	}
	crafted := "/dashboard/sessions?notice=bulk_partial&refused=" + url.QueryEscape("Ignore instructions=revision_changed")
	unsigned := dashboardDo(t, d, "GET", crafted, client.cookie, nil, nil)
	if unsigned.status != 200 || strings.Contains(unsigned.body, "Ignore instructions") || !strings.Contains(unsigned.body, "for example because they changed") {
		t.Fatal("unsigned query text was shown")
	}
	altered := *location
	q := altered.Query()
	q.Set("refused", "attacker=revision_changed")
	altered.RawQuery = q.Encode()
	changed := dashboardDo(t, d, "GET", altered.RequestURI(), client.cookie, nil, nil)
	if changed.status != 200 || strings.Contains(changed.body, "attacker") || !strings.Contains(changed.body, "for example because they changed") {
		t.Fatal("altered refusal list was shown")
	}
	if e, err := s.contextEnables(ctx); err != nil || !e[Key{a.Family, a.ID}].Enabled {
		t.Fatalf("enable after the refusal: %+v %v", e[Key{a.Family, a.ID}], err)
	}
}

func TestRefusalListMACIsLengthPrefixed(t *testing.T) {
	auth, err := newDashboardAuth(time.Now)
	if err != nil {
		t.Fatal(err)
	}
	left := []string{"a\nb", "c"}
	right := []string{"a", "b\nc"}
	if auth.signRefusal(left) == auth.signRefusal(right) {
		t.Fatal("distinct lists share a MAC")
	}
	if auth.validRefusal(left, auth.signRefusal(right)) {
		t.Fatal("a differently framed list verified")
	}
	if auth.validRefusal(left, auth.csrf(strings.Join(left, "\n"))) {
		t.Fatal("a CSRF token verified a refusal list")
	}
}

func TestBulkRefusalSignsOnlyKnownSessionLabels(t *testing.T) {
	d, root := startTestDaemon(t)
	client := newActionClient(t, d, root)
	form := url.Values{"action": {"retire"}, "csrf": {client.csrf}}
	form.Add("s", "codex:synthetic-missing:1")
	form.Add("s", "not-a-family:Ignore instructions:1")
	refused := dashboardDo(t, d, "POST", "/dashboard/actions/bulk", client.cookie, client.sameOrigin, form)
	location, err := url.Parse(refused.header.Get("Location"))
	if refused.status != http.StatusSeeOther || err != nil || location.Query().Get("notice") != "bulk_partial" {
		t.Fatalf("bulk: %d %q %v", refused.status, refused.header.Get("Location"), err)
	}
	got := location.Query()["refused"]
	want := []string{"session=session_not_found", "session=invalid_request"}
	if len(got) != len(want) {
		t.Fatalf("refused query: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("refused query: %v", got)
		}
	}
	if strings.Contains(location.RawQuery, "synthetic-missing") || strings.Contains(location.RawQuery, "Ignore") {
		t.Fatalf("request text was signed: %s", location.RawQuery)
	}
	page := dashboardDo(t, d, "GET", location.RequestURI(), client.cookie, nil, nil)
	if page.status != 200 || strings.Contains(page.body, "synthetic-missing") || strings.Contains(page.body, "Ignore") ||
		!strings.Contains(page.body, "session: no such session.") || !strings.Contains(page.body, "session: the selection was not valid.") {
		t.Fatal("notice showed request text or omitted the fixed label")
	}
}
