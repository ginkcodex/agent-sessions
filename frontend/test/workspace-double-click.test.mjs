import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { JSDOM } from 'jsdom';
import { compile } from 'svelte/compiler';

// A double-click on a workspace row opens Go to File there (WDC-01).

const dom = new JSDOM('<!doctype html><body></body>', { pretendToBeVisual: true });
globalThis.window = dom.window;
for (const key of Object.getOwnPropertyNames(dom.window)) {
  if (key in globalThis || !/^[A-Z]|^(document|getComputedStyle|requestAnimationFrame|cancelAnimationFrame)$/.test(key)) continue;
  globalThis[key] = dom.window[key];
}
Object.defineProperty(globalThis, 'navigator', { value: dom.window.navigator, configurable: true });
const client = path => JSON.stringify(new URL(`../node_modules/svelte/src/${path}`, import.meta.url).href);
const lib = path => JSON.stringify(new URL(`../src/lib/${path}.ts`, import.meta.url).href);
const { mount, unmount, flushSync } = await import(new URL('../node_modules/svelte/src/index-client.js', import.meta.url).href);

const shown = globalThis.__dblShown = [];
const url = new URL('../src/lib/components/sidebar/GroupNodeItem.svelte', import.meta.url);
let code = compile(readFileSync(url, 'utf8'), { generate: 'client', filename: fileURLToPath(url), css: 'external' }).js.code
  .replaceAll("'svelte/internal/disclose-version'", client('internal/disclose-version.js'))
  .replaceAll("'svelte/internal/client'", client('internal/client/index.js'))
  .replaceAll("'svelte/internal/flags/legacy'", client('internal/flags/legacy.js'));
for (const [from, to] of [
  ["import Icon from '../common/Icon.svelte';", 'const Icon = () => {};'],
  ["import GroupNodeItem from './GroupNodeItem.svelte';", 'const GroupNodeItem = () => {};'],
  ["import AgentIcon from '../common/AgentIcon.svelte';", 'const AgentIcon = () => {};'],
  ["import ContextMenu from '../common/ContextMenu.svelte';", 'const ContextMenu = () => {};'],
  ["'../../tree'", lib('tree')],
  ["import { importer } from '../../stores/importer.svelte';", 'const importer = {};'],
  ["import { files } from '../../stores/files.svelte';", 'const files = { show: async dir => { globalThis.__dblShown.push(dir); } };'],
  ["import { newSession } from '../../stores/newSession.svelte';", 'const newSession = { available: false, refresh: async () => {} };'],
  ["'../../newSession'", lib('newSession')],
  ["import { workspaces } from '../../stores/workspaces.svelte';", 'const workspaces = { directories: [] };'],
  ["import { workspaceStars } from '../../stores/workspaceStars.svelte';", 'const workspaceStars = { isStarred: () => false, toggle() {} };'],
  ["'svelte'", client('index-client.js')],
]) code = code.replaceAll(from, to);
const Row = (await import(`data:text/javascript,${encodeURIComponent(code)}`)).default;

const ref = id => ({ agent: 'claude-code', id });
const directory = (cwd, extra = {}) => ({ key: `dir:${cwd}`, kind: 'directory', label: cwd, cwd, children: [], sessions: [ref('a')], sessionCount: 1, ...extra });
const agentGroup = { key: 'agent:claude-code', kind: 'agent', label: 'Claude Code', agent: 'claude-code', children: [], sessions: [ref('a')], sessionCount: 1 };

function open(node) {
  shown.length = 0;
  const calls = { selected: 0, collapsed: 0 };
  const target = document.createElement('div'); document.body.append(target);
  const instance = mount(Row, { target, props: {
    node, selectedKey: null, collapsedKeys: new Set(), defaultCollapsed: new Set(),
    onSelect() { calls.selected++; }, onToggleCollapse() { calls.collapsed++; },
  } });
  flushSync();
  return { target, calls, row: target.querySelector('.node-row'), close() { unmount(instance); target.remove(); } };
}

// A real double-click: click (detail 1), click (detail 2), dblclick.
function doubleClick(el) {
  for (const detail of [1, 2]) el.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true, detail }));
  el.dispatchEvent(new dom.window.MouseEvent('dblclick', { bubbles: true, cancelable: true, detail: 2 }));
  flushSync();
}

test('double-clicking a workspace row selects it once and opens Go to File there', () => {
  const r = open(directory('/work/project'));
  try {
    doubleClick(r.row);
    assert.deepEqual(shown, ['/work/project']);
    assert.equal(r.calls.selected, 1, 'the second click of the pair does not select again');
  } finally { r.close(); }
});

test('a single click still only selects the workspace', () => {
  const r = open(directory('/work/project'));
  try {
    r.row.dispatchEvent(new dom.window.MouseEvent('click', { bubbles: true, cancelable: true, detail: 1 }));
    r.row.click(); // Programmatic clicks carry detail 0.
    r.row.dispatchEvent(new dom.window.KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
    flushSync();
    assert.equal(r.calls.selected, 3);
    assert.deepEqual(shown, []);
  } finally { r.close(); }
});

test('a missing directory does not open Go to File', () => {
  const r = open(directory('/gone', { cwdMissing: true }));
  try {
    doubleClick(r.row);
    assert.deepEqual(shown, []);
    assert.equal(r.calls.selected, 1);
  } finally { r.close(); }
});

test('agent group rows do not open Go to File', () => {
  const r = open(agentGroup);
  try {
    doubleClick(r.row);
    assert.deepEqual(shown, []);
    assert.equal(r.calls.selected, 1);
  } finally { r.close(); }
});

test("double-clicking the row's buttons does not open Go to File", () => {
  const r = open(directory('/work/project', { children: [directory('/work/project/sub')] }));
  try {
    for (const selector of ['.disclosure-btn', '.menu-btn', '.star-btn']) {
      const button = r.target.querySelector(selector);
      assert.ok(button, selector);
      button.dispatchEvent(new dom.window.MouseEvent('dblclick', { bubbles: true, cancelable: true, detail: 2 }));
      flushSync();
    }
    assert.deepEqual(shown, []);
    assert.equal(r.calls.selected, 0);
  } finally { r.close(); }
});
