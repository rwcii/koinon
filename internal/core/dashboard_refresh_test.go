package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// refreshScript runs the dashboard's app.js in a Node VM with a synthetic list and a fetch
// that the script completes by hand, and prints one line per case.
const refreshScript = `
const fs = require('fs');
const vm = require('vm');
function run(name, script) {
  const state = { focused: false, requests: 0, complete: null, selection: null };
  const input = { tagName: 'TEXTAREA' };
  // The list's disclosures: one with a form, one read-only with a data-key (closed by default),
  // one read-only without, one read-only with a data-key (open by default), and one whose server
  // default flips open on a later fragment (like Recipients when a recipient becomes unresolved).
  // Replacing the list's HTML restores their server-rendered defaults.
  let unresolvedDefault = false;
  const fresh = () => [{ form: true, open: false }, { key: 'k', open: false }, { open: false }, { key: 'd', open: true }, { key: 'r', open: unresolvedDefault }];
  // The list's form fields as loaded: a note, a hidden field, a select and a checkbox.
  const fields = () => [{ tagName: 'TEXTAREA', type: 'textarea', value: '', defaultValue: '' },
    { tagName: 'INPUT', type: 'hidden', value: 'csrf', defaultValue: 'csrf' },
    { tagName: 'SELECT', multiple: false, selectedIndex: 0, options: [{ selected: true, defaultSelected: true }, { selected: false, defaultSelected: false }] },
    // A select without a selected attribute shows its first enabled option, as the work view's
    // outcome select does; HTML sets no defaultSelected on it.
    { tagName: 'SELECT', multiple: false, selectedIndex: 1, options: [{ disabled: true, selected: false, defaultSelected: false },
      { selected: true, defaultSelected: false }, { selected: false, defaultSelected: false }] },
    { tagName: 'INPUT', type: 'checkbox', checked: false, defaultChecked: false }];
  let html = 'unsaved edit form';
  const list = {
    dataset: { refresh: '5000', holdPointer: name.startsWith('board-') ? 'true' : undefined }, details: fresh(), fields: fields(), checked: false, held: false, hovered: false, kanban: null,
    get innerHTML() { return html; },
    set innerHTML(v) { html = v; if (v === 'unresolved fragment') { unresolvedDefault = true; } this.details = fresh(); this.fields = fields(); if (this.kanban) { this.kanban = { scrollLeft: 0 }; } },
    querySelector(selector) {
      const match = {
        'details[open]:not([data-key])': d => d.open && !d.key,
        'details[open] form': d => d.open && d.form,
        'form[data-busy]': () => false
      };
      if (selector === 'article.card:hover') { return this.hovered ? {} : null; }
      if (selector === '.kanban') { return this.kanban; }
      if (selector === '[data-page-title]') { return html.startsWith('renamed') ? { dataset: { pageTitle: 'Decisions on renamed' } } : null; }
      return selector.split(', ').some(part => {
        if (part === 'input[form=bulk]:checked') { return this.checked; }
        if (!match[part]) { throw new Error('unmodelled selector ' + part); }
        return this.details.some(match[part]);
      }) ? {} : null;
    },
    querySelectorAll(selector) {
      const all = this.details.filter(d => d.key).map(d => ({ dataset: { key: d.key }, d,
        get open() { return d.open; }, set open(v) { d.open = v; } }));
      if (selector === 'details[data-key]') { return all; }
      if (selector === 'details[open][data-key]') { return all.filter(e => e.open); }
      if (selector === 'input, textarea, select') { return this.fields; }
      throw new Error('unmodelled selector ' + selector);
    },
    contains(node) { return node === input; },
    removeAttribute(name) { if (name === 'data-held') { this.held = false; } },
    setAttribute(name) { if (name === 'data-held') { this.held = true; } }
  };
  Object.defineProperty(state, 'open', { set(v) { list.details[0].open = v; } });
  let tick;
  const heading = { textContent: 'Decisions on old' };
  state.heading = heading;
  const document = {
    getElementById(id) { return id === "list" ? list : null; }, visibilityState: 'visible', addEventListener() {},
    querySelector(selector) { return selector === 'main > h1' ? heading : null; }, title: 'Koinon · Decisions on old',
    get activeElement() { return state.focused ? input : null; }
  };
  const context = { document, URL, AbortController, window: { getSelection() { return state.selection; }, matchMedia(q) { return { matches: q === '(hover: hover)' && !state.touch }; }, location: { href: 'http://localhost/dashboard/memory', reload() { state.reloaded = true; } }, setInterval(f, ms) { if (ms === 5000) { tick = f; } }, setTimeout() {}, clearTimeout() {}, addEventListener() {} },
    fetch() { state.requests++; return new Promise(resolve => { state.complete = resolve; }); } };
  vm.runInNewContext(fs.readFileSync(process.argv[2], 'utf8'), context);
  state.document = document;
  return script(state, () => tick(), list).then(result => console.log(name + ' ' + result));
}
const answer = state => state.complete({ ok: true, text: async () => 'replacement fragment' });
const settle = () => new Promise(resolve => setImmediate(resolve));
(async () => {
  await run('idle', async (state, tick, list) => { tick(); answer(state); await settle(); return list.innerHTML; });
  await run('open-before', async (state, tick, list) => { state.open = true; tick(); return state.requests + ' ' + list.innerHTML; });
  await run('open-in-flight', async (state, tick, list) => { tick(); state.open = true; answer(state); await settle(); return list.innerHTML; });
  await run('focus-in-flight', async (state, tick, list) => { tick(); state.focused = true; answer(state); await settle(); return list.innerHTML; });
  await run('keyed-open', async (state, tick, list) => { list.details[1].open = true; tick(); answer(state); await settle(); return list.innerHTML + ' reopened ' + list.details[1].open; });
  await run('keyed-closed', async (state, tick, list) => { list.details[3].open = false; tick(); answer(state); await settle(); return list.innerHTML + ' closed ' + !list.details[3].open; });
  await run('keyed-default-flipped-open', async (state, tick, list) => {
    tick(); answer(state); await settle();
    tick(); state.complete({ ok: true, text: async () => 'unresolved fragment' }); await settle();
    const opened = list.details[4].open;
    list.details[4].open = false;
    tick(); state.complete({ ok: true, text: async () => 'unresolved fragment' }); await settle();
    return list.innerHTML + ' opened ' + opened + ' reclosed ' + !list.details[4].open;
  });
  await run('kanban-scroll', async (state, tick, list) => { list.kanban = { scrollLeft: 240 }; tick(); answer(state); await settle(); return list.innerHTML + ' scroll ' + list.kanban.scrollLeft; });
  await run('unkeyed-open', async (state, tick, list) => { list.details[2].open = true; tick(); return state.requests + ' ' + list.innerHTML; });
  await run('checked-before', async (state, tick, list) => { list.checked = true; tick(); return state.requests + ' ' + list.innerHTML; });
  await run('checked-in-flight', async (state, tick, list) => { tick(); list.checked = true; answer(state); await settle(); return list.innerHTML; });
  // A typed note, a changed select or a changed checkbox holds the refresh without focus, and
  // the list is marked as held; unchanged fields do not hold it (#510).
  await run('typed-unfocused', async (state, tick, list) => { list.fields[0].value = 'my note'; tick(); return state.requests + ' ' + list.innerHTML + ' held ' + list.held; });
  await run('typed-in-flight', async (state, tick, list) => { tick(); list.fields[0].value = 'my note'; answer(state); await settle(); return list.innerHTML + ' held ' + list.held; });
  await run('select-changed', async (state, tick, list) => { list.fields[2].selectedIndex = 1; list.fields[2].options[0].selected = false; list.fields[2].options[1].selected = true; tick(); return state.requests + ' ' + list.innerHTML; });
  await run('implicit-select-changed', async (state, tick, list) => { list.fields[3].selectedIndex = 2; tick(); return state.requests + ' ' + list.innerHTML; });
  await run('implicit-select-reset', async (state, tick, list) => { list.fields[3].selectedIndex = 2; tick(); answer(state); await settle(); list.fields[3].selectedIndex = 1; tick(); answer(state); await settle(); return list.innerHTML + ' held ' + list.held; });
  await run('checkbox-changed', async (state, tick, list) => { list.fields[4].checked = true; tick(); return state.requests + ' ' + list.innerHTML; });
  await run('typed-then-cleared', async (state, tick, list) => { list.fields[0].value = 'x'; tick(); answer(state); await settle(); list.fields[0].value = ''; tick(); answer(state); await settle(); return list.innerHTML + ' held ' + list.held; });
  // On the decision board a pointer over a card or a text selection with any part in the
  // list holds the refresh; after the pointer leaves, or for a selection outside the list, the
  // list is replaced again. A touch screen, whose main pointer cannot hover, keeps a stale
  // :hover after a tap and gets no pointer hold. Other views keep no such hold (#800). The model selection gives
  // its two ends, each in the list or not, and whether it runs across the whole list;
  // containsNode(list, true) is true when any part of the list is selected, as in a browser.
  const selected = (list, anchorIn, focusIn, across) => ({ isCollapsed: false, rangeCount: 1,
    containsNode(node, partial) { return node === list && partial === true && (anchorIn || focusIn || across); } });
  await run('board-pointer-over', async (state, tick, list) => { list.hovered = true; tick(); answer(state); await settle(); return state.requests + ' ' + list.innerHTML; });
  await run('board-touch-hover', async (state, tick, list) => { state.touch = true; list.hovered = true; tick(); answer(state); await settle(); return list.innerHTML; });
  // A refreshed board fragment carries the page title, so a changed computer name reaches the
  // heading and the tab title; a fragment without one leaves both as they are.
  await run('board-title-follows', async (state, tick, list) => { tick(); state.complete({ ok: true, text: async () => 'renamed fragment' }); await settle(); return state.heading.textContent + ' | ' + state.document.title; });
  await run('board-title-kept', async (state, tick, list) => { tick(); answer(state); await settle(); return state.heading.textContent + ' | ' + state.document.title; });
  await run('board-pointer-left', async (state, tick, list) => { list.hovered = true; tick(); list.hovered = false; answer(state); await settle(); return list.innerHTML; });
  await run('board-selection-in-list', async (state, tick, list) => { state.selection = selected(list, true, true, false); tick(); answer(state); await settle(); return state.requests + ' ' + list.innerHTML; });
  await run('board-selection-leaves-list', async (state, tick, list) => { state.selection = selected(list, true, false, false); tick(); answer(state); await settle(); return state.requests + ' ' + list.innerHTML; });
  await run('board-selection-enters-list', async (state, tick, list) => { state.selection = selected(list, false, true, false); tick(); answer(state); await settle(); return state.requests + ' ' + list.innerHTML; });
  await run('board-selection-across-list', async (state, tick, list) => { state.selection = selected(list, false, false, true); tick(); answer(state); await settle(); return state.requests + ' ' + list.innerHTML; });
  await run('board-selection-elsewhere', async (state, tick, list) => { state.selection = selected(list, false, false, false); tick(); answer(state); await settle(); return list.innerHTML; });
  await run('other-view-hover-selection', async (state, tick, list) => { list.hovered = true; state.selection = selected(list, true, true, false); tick(); answer(state); await settle(); return list.innerHTML; });
  // A fault page loads the whole view once its list reads again (#507).
  await run('fault-recovers', async (state, tick, list) => { list.dataset.reload = 'true'; tick(); answer(state); await settle(); return list.innerHTML + ' reloaded ' + (state.reloaded === true); });
  await run('fault-persists', async (state, tick, list) => { list.dataset.reload = 'true'; tick(); state.complete({ ok: false }); await settle(); return list.innerHTML + ' reloaded ' + (state.reloaded === true); });
})();
`

// Reads continue while forms are held, but the 5-second refresh never replaces a list
// whose disclosure is open or whose form field has focus, also when the person opens it while a refresh is in flight (#243 review). An
// open read-only disclosure with a data-key does not hold it and is open again after (#373).
// A session selected for a bulk action holds it, so the selection stays (#429). A field with
// input not yet sent holds it also without focus, and the list is marked held (#510). A fault
// page loads the whole view once the list reads again (#507). On the decision board, a pointer
// over a card or a text selection with any part in the list holds it too (#800).
func TestRefreshKeepsFormsInUse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node required in CI")
		}
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "refresh.js")
	if err := os.WriteFile(script, []byte(refreshScript), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := filepath.Abs(filepath.Join("web", "static", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script, app)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v %s", err, out)
	}
	want := "idle replacement fragment\nopen-before 1 unsaved edit form\nopen-in-flight unsaved edit form\nfocus-in-flight unsaved edit form\n" +
		"keyed-open replacement fragment reopened true\nkeyed-closed replacement fragment closed true\nkeyed-default-flipped-open unresolved fragment opened true reclosed true\nkanban-scroll replacement fragment scroll 240\nunkeyed-open 1 unsaved edit form\n" +
		"checked-before 1 unsaved edit form\nchecked-in-flight unsaved edit form\n" +
		"typed-unfocused 1 unsaved edit form held true\ntyped-in-flight unsaved edit form held true\n" +
		"select-changed 1 unsaved edit form\nimplicit-select-changed 1 unsaved edit form\n" +
		"implicit-select-reset replacement fragment held false\ncheckbox-changed 1 unsaved edit form\n" +
		"typed-then-cleared replacement fragment held false\n" +
		"board-pointer-over 1 unsaved edit form\nboard-touch-hover replacement fragment\n" +
		"board-title-follows Decisions on renamed | Koinon · Decisions on renamed\n" +
		"board-title-kept Decisions on old | Koinon · Decisions on old\n" +
		"board-pointer-left replacement fragment\n" +
		"board-selection-in-list 1 unsaved edit form\nboard-selection-leaves-list 1 unsaved edit form\n" +
		"board-selection-enters-list 1 unsaved edit form\nboard-selection-across-list 1 unsaved edit form\n" +
		"board-selection-elsewhere replacement fragment\n" +
		"other-view-hover-selection replacement fragment\n" +
		"fault-recovers unsaved edit form reloaded true\nfault-persists unsaved edit form reloaded false\n"
	if string(out) != want {
		t.Fatalf("refresh:\n%s\nwant:\n%s", out, strings.TrimSpace(want))
	}
}

// selectAllScript runs app.js in a Node VM with a synthetic sessions list of three session
// boxes and the select-all box, sends change events and prints the boxes after each.
const selectAllScript = `
const fs = require('fs');
const vm = require('vm');
const changeListeners = [];
const box = (row) => ({ checked: false, indeterminate: false,
  matches(selector) { return row && selector === 'input[form=bulk][name=s]'; } });
const rows = [box(true), box(true), box(true)];
const all = box(false);
const outside = box(true);
const list = {
  dataset: {},
  contains(node) { return node !== outside; },
  querySelector(selector) {
    if (selector === 'input[data-select-all]') { return all; }
    throw new Error('unmodelled selector ' + selector);
  },
  querySelectorAll(selector) {
    if (selector === 'input[form=bulk][name=s]') { return rows; }
    throw new Error('unmodelled selector ' + selector);
  }
};
const document = { getElementById(id) { return id === "list" ? list : null; }, visibilityState: 'visible',
  addEventListener(type, f) { if (type === 'change') { changeListeners.push(f); } } };
vm.runInNewContext(fs.readFileSync(process.argv[2], 'utf8'), { document, URL, window: { location: { href: 'http://localhost/dashboard/sessions' }, setInterval() {} } });
const show = (name) => console.log(name + ' ' + rows.map(r => r.checked ? 'x' : '-').join('') + ' all=' + all.checked + ' some=' + all.indeterminate);
const send = (target) => changeListeners.forEach((f) => f({ target }));
all.checked = true; send(all); show('select-all');
rows[1].checked = false; send(rows[1]); show('clear-one');
rows[1].checked = true; send(rows[1]); show('check-last');
all.checked = false; send(all); show('clear-all');
rows[0].checked = true; send(rows[0]); show('check-one');
outside.checked = true; send(outside); show('outside');
`

// "Select all sessions on this page" checks and clears every session box of the bulk form,
// and a session box shows whether all, some or none are checked (#429).
func TestSelectAllSessions(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node required in CI")
		}
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "select.js")
	if err := os.WriteFile(script, []byte(selectAllScript), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := filepath.Abs(filepath.Join("web", "static", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script, app)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v %s", err, out)
	}
	want := "select-all xxx all=true some=false\nclear-one x-x all=false some=true\ncheck-last xxx all=true some=false\n" +
		"clear-all --- all=false some=false\ncheck-one x-- all=false some=true\noutside x-- all=false some=true\n"
	if string(out) != want {
		t.Fatalf("select all:\n%s\nwant:\n%s", out, strings.TrimSpace(want))
	}
}

const teamsDropdownScript = `
const fs = require('fs');
const vm = require('vm');
const listeners = {};
let submits = 0;
const form = { submit() { submits++; } };
const opt = (text, selected) => ({ textContent: text, selected: !!selected, hidden: false, disabled: false });
const select = {
  options: [opt('develop', true), opt('feat/one', false), opt('main', false)],
  selectedIndex: 0,
  dataset: { autoSubmit: 'true' },
  form,
  matches(s) { return s === 'select[data-auto-submit="true"]'; }
};
const input = {
  value: '',
  dataset: { filterSelect: 'branch-select' },
  matches(s) { return s === 'input[data-filter-select]'; }
};
const document = {
  getElementById(id) { return id === 'branch-select' ? select : null; },
  visibilityState: 'visible',
  addEventListener(type, f) { (listeners[type] = listeners[type] || []).push(f); }
};
vm.runInNewContext(fs.readFileSync(process.argv[2], 'utf8'), { document, URL, window: { location: { href: 'http://localhost/dashboard/teams' }, setInterval() {} } });
const emit = (type, ev) => (listeners[type] || []).forEach((f) => f(ev));
input.value = 'no-result';
emit('input', { target: input });
let prevented = false;
emit('keydown', { key: 'Enter', target: input, preventDefault() { prevented = true; } });
console.log('no-match submits=' + submits + ' idx=' + select.selectedIndex + ' prevented=' + prevented);
input.value = 'feat';
emit('input', { target: input });
prevented = false;
emit('keydown', { key: 'Enter', target: input, preventDefault() { prevented = true; } });
console.log('match submits=' + submits + ' idx=' + select.selectedIndex + ' prevented=' + prevented);
`

func TestTeamsDropdownFilter(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node required in CI")
		}
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "teams-dropdown.js")
	if err := os.WriteFile(script, []byte(teamsDropdownScript), 0600); err != nil {
		t.Fatal(err)
	}
	app, err := filepath.Abs(filepath.Join("web", "static", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, script, app)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v %s", err, out)
	}
	want := "no-match submits=0 idx=0 prevented=true\nmatch submits=1 idx=1 prevented=true\n"
	if string(out) != want {
		t.Fatalf("teams dropdown:\n%s\nwant:\n%s", out, strings.TrimSpace(want))
	}
}
