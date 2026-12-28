import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import ts from 'typescript';
import * as navigation from '../src/lib/problemNavigation.ts';
import { diagnosticKey } from '../src/lib/codeDiagnostics.ts';
import { fixtureStore, loadServerComponent, loadServerModule, renderWithFixture } from './helpers.mjs';
const { orderedProblems, groupProblems, stepProblem, problemKey, problemPath, rangeOffsets, problemLocation, matchesProblemNavigation } = navigation;
const range = { start: { line: 0, character: 1 }, end: { line: 1, character: 2 } };
const diagnostic = (extra = {}) => ({ path: 'a.md', severity: 'error', message: '<script>attack</script>', source: 'go', freshness: 'current', basis: { kind: 'saved', revision: 'r' }, range, ...extra });
const finding = d => ({ diagnostic: d, entries: [{ providerId: 'go', diagnostic: d }] });

test('file links convert positive 1-based positions without clamping', () => {
  assert.deepEqual(navigation.fileLinkRange('a😀z\r\nβx', { line: 1, column: 4, endLine: 2 }),
    { start: { line: 0, character: 3 }, end: { line: 1, character: 2 } });
  assert.deepEqual(navigation.fileLinkRange('a\nb', { line: 2 }),
    { start: { line: 1, character: 0 }, end: { line: 1, character: 0 } });
  for (const location of [{ line: 0 }, { line: 1.2 }, { line: 3 }, { line: 1, column: 3 },
    { line: 1, column: 8 }, { line: 2, endLine: 1 }, { column: 1 }, { line: 1, endLine: Infinity }]) {
    assert.equal(navigation.fileLinkRange('a😀z\nb', location), undefined);
  }
});

test('stable ordering, filtered-set wrap and real keyboard handler do not change global findings', () => {
  const input = [finding(diagnostic({ path: 'z' })), finding(diagnostic({ severity: 'hint' })), finding(diagnostic())];
  const rows = orderedProblems(input, ['error']);
  assert.equal(rows.length, 2); assert.equal(input.length, 3);
  assert.equal(rows[0].diagnostic.path, 'a.md');
  assert.deepEqual(orderedProblems([...input].reverse(), ['error']), rows);
  let selected = diagnosticKey(rows[1].diagnostic), prevented = 0;
  const step = direction => selected = diagnosticKey(stepProblem(rows, selected, direction).diagnostic);
  assert.equal(problemKey({ key: 'ArrowDown', preventDefault() { prevented++; } }, step), true);
  assert.equal(selected, diagnosticKey(rows[0].diagnostic));
  problemKey({ key: 'ArrowUp', preventDefault() { prevented++; } }, step);
  assert.equal(selected, diagnosticKey(rows[1].diagnostic)); assert.equal(prevented, 2);
  assert.equal(problemKey({ key: 'Escape' }, step), false);
  assert.equal(problemKey({ key: 'ArrowDown', ctrlKey: true }, step), false);
  assert.equal(stepProblem([], selected, 1), undefined);
  assert.equal(stepProblem(rows, 'removed', -1), rows[1]);
});

test('grouping by path equals filtering the ordered rows for each path', () => {
  const severities = ['hint', 'error', 'warning'];
  // Paths that object keys would reorder or collide with keep their place too.
  const input = Array.from({ length: 60 }, (_, i) => finding(diagnostic({
    path: ['b.ts', '10', '2', '__proto__', 'a/b.ts'][i % 5], severity: severities[i % 3], message: `m${i % 7}`, code: `${i}` })));
  for (const enabled of [severities, ['error'], []]) {
    const rows = orderedProblems(input, enabled);
    const paths = [...new Set(rows.map(f => f.diagnostic.path))];
    assert.deepEqual([...groupProblems(rows)], paths.map(path => [path, rows.filter(f => f.diagnostic.path === path)]));
  }
  assert.equal(groupProblems([]).size, 0);
});

test('indexed source ranges preserve mixed newlines, lone CR, UTF16 and empty EOF boundaries', () => {
  const offsets = navigation.sourceRangeOffsets('a😀z\r\nβ\nx\ry\r\n');
  const at = (line, character) => ({ start: { line, character }, end: { line, character } });
  for (const [line, character, expected] of [[0, 0, 0], [0, 4, 4], [1, 1, 7], [2, 2, 10], [3, 0, 13]]) {
    assert.deepEqual(offsets(at(line, character)), { anchor: expected, head: expected });
  }
  for (const [line, character] of [[0, 2], [0, 5], [-1, 0], [4, 0], [3, 1], [0.5, 0], [0, NaN]]) {
    assert.equal(offsets(at(line, character)), undefined);
  }
  assert.equal(offsets({ start: { line: 1, character: 0 }, end: { line: 0, character: 0 } }), undefined);
  assert.equal(offsets({ start: null, end: null }), undefined);
  assert.deepEqual(navigation.sourceRangeOffsets('')(at(0, 0)), { anchor: 0, head: 0 });
});

test('UTF16 exclusive multiline CRLF offsets reject invalid columns and split surrogate pairs', () => {
  assert.deepEqual(rangeOffsets('a😀z\r\nβx\r\n', range), { anchor: 1, head: 8 });
  assert.deepEqual(rangeOffsets('a😀z\nβx\n', range), { anchor: 1, head: 7 });
  assert.equal(rangeOffsets('a😀z\nβx', { start: { line: 0, character: 2 }, end: { line: 0, character: 3 } }), undefined);
  assert.equal(rangeOffsets('x', range), undefined);
  assert.match(problemLocation(diagnostic(), { dirty: true, revision: 'r' }), /unsaved draft/);
  assert.match(problemLocation(diagnostic({ freshness: 'stale' }), { dirty: false, revision: 'r' }), /^Stale:/);
  assert.equal(problemLocation(diagnostic(), { dirty: false, revision: 'r' }), '');
  for (const path of ['../x', '/etc/passwd', 'file:///x', 'C:/x', 'a//b', 'a\\b', 'a\0b']) assert.equal(problemPath(path), false);
  assert.equal(problemPath('src/😀.ts'), true);
});

const panelURL = new URL('../src/lib/components/common/go-to-file/ProblemsPanel.svelte', import.meta.url);
const panel = await loadServerComponent(panelURL, [
  ["'svelte'", JSON.stringify(import.meta.resolve('svelte'))],
  ["import { codeDiagnostics as checks } from '../../../stores/codeDiagnostics.svelte';", fixtureStore('checks')],
  ["'../../../codeDiagnostics'", JSON.stringify(new URL('../src/lib/codeDiagnostics.ts', import.meta.url).href)],
  ["'../../../problemNavigation'", JSON.stringify(new URL('../src/lib/problemNavigation.ts', import.meta.url).href)],
  ["'../../../codeCheckSummary'", JSON.stringify(new URL('../src/lib/codeCheckSummary.ts', import.meta.url).href)],
]);
test('expanded panel groups and escapes attributed file-level and stale findings', async () => {
  const findings = [finding(diagnostic()), finding(diagnostic({ path: 'z.ts', range: undefined, severity: 'hint', freshness: 'stale' }))];
  const html = await renderWithFixture(panel, { checks: { findings } }, { expanded: true, onnavigate() {} });
  for (const text of ['a.md', 'z.ts', 'File-level', 'stale', 'go (go)', '1:2–2:3', 'Previous problem', 'Next problem', '&lt;script>']) assert.ok(html.includes(text), text);
  assert.doesNotMatch(html, /<script>|href=/);
});

test('expanded panel lists each file once with its findings, errors first', async () => {
  const findings = [['z.ts', 'error', 'z1'], ['a.md', 'hint', 'a2'], ['z.ts', 'warning', 'z2'], ['a.md', 'error', 'a1']]
    .map(([path, severity, message]) => finding(diagnostic({ path, severity, message })));
  const html = await renderWithFixture(panel, { checks: { findings } }, { expanded: true, onnavigate() {} });
  const results = html.slice(html.indexOf('aria-label="Problems by file"')).replace(/title="[^"]*"|data-problem-key="[^"]*"/g, '');
  assert.deepEqual(results.match(/>(?:a\.md|z\.ts|a1|a2|z1|z2)(?=<)/g).map(s => s.slice(1)), ['a.md', 'a1', 'a2', 'z.ts', 'z1', 'z2']);
});

test('panel is collapsed initially and exposes count without executable content', async () => {
  const html = await renderWithFixture(panel, { checks: { findings: [finding(diagnostic())] } }, { onnavigate() {} });
  assert.match(html, /role="status"[^>]*>1 error</); assert.match(html, /aria-expanded="false"/); assert.doesNotMatch(html, /<script>|attack/);
});

// Execute the actual viewer navigation block against the real FilesStore, with
// a queued tick instead of DOM rendering. Not native focus/paint coverage.
const storeURL = new URL('../src/lib/stores/files.svelte.ts', import.meta.url);
const { FilesStore } = await loadServerModule(storeURL, [
  ["import { api } from '../api';", fixtureStore('api', '__problemFixture')],
  ...['manage', 'link', 'files', 'fileEditing'].map(name => [`'../${name}'`, JSON.stringify(new URL(`../src/lib/${name}.ts`, import.meta.url).href)]),
  ["import { link } from './link.svelte';", 'const link = { dataHost: undefined, blockedReason: null };'],
]);
function viewerHarness(files) {
  const source = readFileSync(new URL('../src/lib/components/common/go-to-file/FileViewer.svelte', import.meta.url), 'utf8');
  const block = source.slice(source.indexOf('  let previewOn'), source.indexOf('  // Editing.'));
  const js = ts.transpileModule(block.replaceAll('export function', 'function').replace('let previewOn = $state(false)', 'let previewOn = $state(true)'), { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
  const ticks = [], reveals = [];
  let effect;
  const ctx = { ...navigation, files, codeDiagnostics: { directory: files.dir, liveBasis: () => undefined, status: 'ready', snapshot: { context: { generation: '1' } } }, link: { dataHost: undefined }, frozen: false, blocked: false, highlightPending: false, largeView: false,
    fileStatus: p => files.listing?.status?.[p], pendingAnchor: null, presentation: true,
    get text() { return files.content?.text ?? ''; }, get editing() { return !!files.activeTab?.edit?.editing; },
    get showPreview() { return control.preview(); }, get showDiff() { return files.diff; },
    editor: { revealRange: (r, valid) => { if (valid()) reveals.push(r); return true; } },
    codeScroll: {}, revealSourceRange: (_, r) => { reveals.push(r); return true; },
    isTextContent: c => !!c && !c.binary && !c.tooLarge && !c.image,
    lineSelections: new Map(), selectionVersion: 0,
    closeBlame() {}, untrack: fn => fn(), tick: () => new Promise(resolve => ticks.push(resolve)),
    $state: Object.assign(v => v, { raw: v => v }), $effect: fn => effect = fn,
  };
  ctx.$effect = fn => ctx.runEffect = fn;
  const control = new Function('ctx', `with(ctx) { ${js}; return { navigateProblem, navigateMatch, navigateFileLink, effect: () => ctx.runEffect(), preview: () => previewOn, notice: () => navigationNoticeFor(files.activeTab) }; }`)(ctx);
  return { ...control, ctx, reveals, async flush() { ticks.splice(0).forEach(f => f()); await Promise.resolve(); } };
}
const content = path => ({ path, text: 'a😀z\r\nβx', size: 9, revision: 'r', edit: { eligible: true, newline: 'crlf' } });

test('actual viewer async navigation keeps dirty preview and existing editor, switches diff/source, drops superseded loads', async () => {
  const reads = new Map();
  globalThis.__problemFixture = { api: { listFiles: async () => ({ files: [] }), readFile: (_, p) => new Promise(resolve => reads.set(p, resolve)) } };
  const files = new FilesStore(); await files.show('/p');
  files.openFile('draft.md'); reads.get('draft.md')(content('draft.md')); await Promise.resolve(); await Promise.resolve();
  files.startEditing('draft.md'); const draft = files.activeTab; files.updateDraft(draft, 'unsaved😀');
  const h = viewerHarness(files);
  h.navigateProblem(diagnostic({ path: 'draft.md' })); h.effect();
  assert.match(h.notice(), /unsaved draft/); assert.equal(h.reveals.length, 0); assert.equal(files.activeTab, draft);
  h.navigateProblem(diagnostic({ path: 'late.md' })); h.effect();
  h.navigateProblem(diagnostic({ path: 'next.md' })); h.effect();
  reads.get('late.md')(content('late.md')); await Promise.resolve(); await Promise.resolve(); h.effect(); await h.flush();
  assert.equal(h.reveals.length, 0);
  reads.get('next.md')(content('next.md')); await Promise.resolve(); await Promise.resolve(); files.diff = true; h.effect(); await h.flush();
  assert.equal(files.diff, false); assert.equal(h.preview(), false); assert.deepEqual(h.reveals, [range]);
  assert.equal(h.ctx.lineSelections.size, 0, 'only links mark lines; a problem keeps its own selection');
  assert.equal(draft.edit.draft, 'unsaved😀'); assert.equal(files.tabs.includes(draft), true);
  const kept = files.activeTab; h.navigateProblem(diagnostic({ path: 'next.md' })); assert.equal(files.activeTab, kept);
  h.effect(); files.selectTab('draft.md'); await h.flush(); assert.equal(h.reveals.length, 1);
  delete globalThis.__problemFixture;
});

test('file link reveal waits for source, preserves drafts, and retires superseded or switched requests', async () => {
  const reads = new Map();
  globalThis.__problemFixture = { api: { listFiles: async () => ({ files: [] }), readFile: (_, p) => new Promise(resolve => reads.set(p, resolve)) } };
  const files = new FilesStore(); await files.show('/p');
  files.openFile('a.md'); files.revealFileLink('a.md', { line: 1 });
  assert.equal(files.fileLinkReveal, null, 'resolver must keep the working tab first');
  files.keepTab('a.md'); files.revealFileLink('a.md', { line: 2 });
  const first = files.fileLinkReveal;
  const h = viewerHarness(files); h.navigateFileLink(first); h.effect(); await h.flush();
  assert.equal(h.reveals.length, 0);
  reads.get('a.md')(content('a.md')); await Promise.resolve(); await Promise.resolve();
  h.effect(); await h.flush();
  assert.deepEqual(h.reveals, [{ start: { line: 1, character: 0 }, end: { line: 1, character: 0 } }]);
  assert.equal(files.fileLinkReveal, null); assert.equal(h.preview(), false);
  assert.deepEqual(h.ctx.lineSelections.get(files.activeTab), { anchor: 2, head: 2 }, 'a line link marks its line');
  assert.equal(h.ctx.selectionVersion, 1);
  files.startEditing('a.md'); const tab = files.activeTab; files.updateDraft(tab, 'draft\nchanged');
  files.revealFileLink('a.md', { line: 2, endLine: 2 }); h.navigateFileLink(files.fileLinkReveal); h.effect(); await h.flush();
  assert.equal(files.activeTab, tab); assert.equal(tab.edit.draft, 'draft\nchanged');
  assert.deepEqual(h.reveals.at(-1).end, { line: 1, character: 7 });
  files.revealFileLink('a.md', { line: 1, endLine: 2 }); h.navigateFileLink(files.fileLinkReveal); h.effect(); await h.flush();
  assert.deepEqual(h.ctx.lineSelections.get(tab), { anchor: 1, head: 2 }, 'a range link marks every line in it');
  files.diff = true;
  files.revealFileLink('a.md', { line: 99 }); h.navigateFileLink(files.fileLinkReveal); h.effect(); await h.flush();
  assert.match(h.notice(), /outside the current source/); assert.equal(files.diff, false);
  assert.deepEqual(h.ctx.lineSelections.get(tab), { anchor: 1, head: 2 }, 'a link outside the text marks nothing');
  assert.equal(files.activeTab, tab); assert.equal(files.fileLinkReveal, null);
  files.revealFileLink('a.md', { line: 1 }); h.navigateFileLink(files.fileLinkReveal); h.effect();
  files.revealFileLink('a.md', { line: 2 }); await h.flush(); assert.equal(h.reveals.length, 3);
  h.navigateFileLink(files.fileLinkReveal); h.effect();
  files.openFile('b.md', { keep: true }); await h.flush(); assert.equal(h.reveals.length, 3);
  assert.equal(files.matchesFileLinkReveal(first), false);
  files.revealFileLink('a.md', { line: 1 }); assert.equal(files.fileLinkReveal, null);
  files.selectTab('a.md'); files.revealFileLink('a.md', { line: 1 });
  const bound = files.fileLinkReveal;
  assert.equal(files.matchesFileLinkReveal(bound), true);
  globalThis.__problemFixture.api.readFile = async (_, path) => content(path);
  await files.connectionChanged(); assert.equal(files.matchesFileLinkReveal(bound), false);
  delete globalThis.__problemFixture;
});

test('actual viewer live navigation rechecks document/version/sync after the render boundary', async () => {
  globalThis.__problemFixture = { api: { listFiles: async () => ({ files: [] }), readFile: async (_, path) => content(path) } };
  const files = new FilesStore(); await files.show('/p');
  files.openFile('a.go'); await Promise.resolve(); await Promise.resolve();
  files.startEditing('a.go'); const tab = files.activeTab; files.updateDraft(tab, 'a😀draft\nβx');
  const h = viewerHarness(files);
  let live = { documentId: 'doc', version: 2, synced: true };
  h.ctx.codeDiagnostics.liveBasis = path => path === 'a.go' ? live : undefined;
  const d = diagnostic({ path: 'a.go', basis: { kind: 'document', documentId: 'doc', version: 2 } });
  h.navigateProblem(d); h.effect(); await h.flush(); assert.equal(h.reveals.length, 1);
  for (const basis of [{ documentId: 'old', version: 2 }, { documentId: 'doc', version: 1 }, { documentId: 'doc' }]) {
    h.navigateProblem({ ...d, basis: { kind: 'document', ...basis } }); h.effect(); await h.flush();
    assert.equal(h.reveals.length, 1);
  }
  h.navigateProblem(d); h.effect(); live = { ...live, synced: false }; await h.flush();
  assert.equal(h.reveals.length, 1, 'typing while mounting cannot select an old range');
  assert.equal(tab.edit.draft, 'a😀draft\nβx');
  delete globalThis.__problemFixture;
});

test('actual viewer opens a search match in the preview tab and refuses text that changed since the search', async () => {
  globalThis.__problemFixture = { api: { listFiles: async () => ({ files: [] }), readFile: async (_, path) => content(path) } };
  const files = new FilesStore(); await files.show('/p');
  const h = viewerHarness(files);
  const match = { start: { line: 1, character: 0 }, end: { line: 1, character: 2 } };
  h.navigateMatch('a.go', match, 'βx'); await Promise.resolve(); await Promise.resolve(); h.effect(); await h.flush();
  assert.deepEqual(h.reveals, [match]); assert.equal(h.notice(), '');
  assert.equal(files.activeTab.preview, true, 'a click on a match is a preview, as in the file list');
  h.navigateMatch('b.go', match, 'βx', true); await Promise.resolve(); await Promise.resolve(); h.effect(); await h.flush();
  assert.equal(files.activeTab.preview, false); assert.equal(h.reveals.length, 2);
  h.navigateMatch('b.go', match, 'zz'); h.effect(); await h.flush();
  assert.match(h.notice(), /changed since the search/); assert.equal(h.reveals.length, 2);
  h.navigateMatch('../outside', match, 'βx'); assert.match(h.notice(), /Cannot open this search result/);
  delete globalThis.__problemFixture;
});

test('pending navigation identity rejects host/root/generation/reconnect/tab/newer requests', () => {
  const identity = { dir: '/p', host: undefined, version: '1', context: 'generation1' }, tab = {};
  const request = { id: 1, identity, tab, path: 'a' };
  assert.equal(matchesProblemNavigation(request, request, identity, tab, 'a'), true);
  for (const patch of [{ dir: '/q' }, { host: 'remote' }, { version: '2' }, { context: 'generation2' }]) assert.equal(matchesProblemNavigation(request, request, { ...identity, ...patch }, tab, 'a'), false);
  assert.equal(matchesProblemNavigation(request, { ...request }, identity, tab, 'a'), false);
  assert.equal(matchesProblemNavigation(request, request, identity, {}, 'a'), false);
});

test('viewer failed/file-level/unverified targets never select or reload a draft', async () => {
  globalThis.__problemFixture = { api: { listFiles: async () => ({ files: [] }), readFile: async (_, path) => { if (path === 'missing') throw Error('unreadable'); return content(path); } } };
  const files = new FilesStore(); await files.show('/p');
  const h = viewerHarness(files);
  h.navigateProblem(diagnostic({ path: 'missing' })); await Promise.resolve(); await Promise.resolve(); h.effect();
  // The read error is the tab's own; a notice would stay above other tabs.
  assert.match(files.fileError, /unreadable/); assert.equal(h.notice(), '');
  h.navigateProblem(diagnostic({ path: 'level', range: undefined })); await Promise.resolve(); await Promise.resolve(); h.effect();
  assert.match(h.notice(), /File-level/);
  // The notice is about that tab only, not the files opened after it.
  files.openFile('other.md', { keep: true }); await Promise.resolve(); await Promise.resolve(); assert.equal(h.notice(), '');
  h.navigateProblem(diagnostic({ path: 'level', basis: { kind: 'saved', revision: 'old' } })); h.effect(); assert.match(h.notice(), /unverified/);
  assert.equal(h.reveals.length, 0);
  files.startEditing('level'); const tab = files.activeTab;
  h.navigateProblem(diagnostic({ path: 'level' })); h.effect(); await h.flush();
  assert.deepEqual(h.reveals, [range]); assert.equal(files.activeTab, tab);
  h.navigateProblem(diagnostic({ path: 'level' })); h.effect(); files.updateDraft(tab, 'new draft'); await h.flush();
  assert.equal(h.reveals.length, 1); assert.match(h.notice(), /^Stale:/);
  delete globalThis.__problemFixture;
});

test('source range walks highlighted text nodes, excluding gutters, with UTF16 multiline endpoints', () => {
  const a = { textContent: 'a' }, emoji = { textContent: '😀z' }, end = { textContent: 'βxy' };
  const lines = [{ nodes: [a, emoji], childNodes: [a, emoji], scrollIntoView() { this.scrolled = true; } }, { nodes: [end], childNodes: [end] }];
  let selected;
  const doc = {
    createTreeWalker(el) { let n = 0; return { nextNode: () => el.nodes[n++] ?? null }; },
    createRange() { return { setStart(node, offset) { this.start = [node, offset]; }, setEnd(node, offset) { this.end = [node, offset]; } }; },
    getSelection: () => ({ removeAllRanges() {}, addRange(r) { selected = r; } }),
  };
  const root = { ownerDocument: doc, querySelector: selector => lines[Number(/"(\d+)"/.exec(selector)[1]) - 1] };
  assert.equal(navigation.revealSourceRange(root, { start: { line: 0, character: 3 }, end: { line: 1, character: 2 } }), true);
  assert.deepEqual(selected.start, [emoji, 2]); assert.deepEqual(selected.end, [end, 2]); assert.equal(lines[0].scrolled, true);
});

test('actual viewer post-render request rejects context replacement and hostile paths before opening', async () => {
  let reads = 0;
  globalThis.__problemFixture = { api: { listFiles: async () => ({ files: [] }), readFile: async (_, path) => { reads++; return content(path); } } };
  const files = new FilesStore(); await files.show('/p'); const h = viewerHarness(files);
  h.navigateProblem(diagnostic({ path: '../outside' })); assert.equal(reads, 0); assert.equal(files.tabs.length, 0);
  h.navigateProblem(diagnostic()); await Promise.resolve(); await Promise.resolve(); h.effect();
  h.ctx.codeDiagnostics.snapshot.context.generation = '2'; await h.flush(); assert.equal(h.reveals.length, 0);
  h.navigateProblem(diagnostic()); h.effect(); h.ctx.link.dataHost = 'another-host'; await h.flush(); assert.equal(h.reveals.length, 0);
  delete globalThis.__problemFixture;
});
