import test from 'node:test';
import assert from 'node:assert/strict';
import { loadServerModule } from './helpers.mjs';

const url = new URL('../src/lib/stores/appState.svelte.ts', import.meta.url);
const lib = (name) => JSON.stringify(new URL(`../${name}.ts`, url).href);
const { AppState } = await loadServerModule(url, [
  ...['tree', 'catalog', 'manage', 'link', 'navHistory'].map((name) => [`'../${name}'`, lib(name)]),
  ["import { api, subscribeCatalogChanged } from '../api';",
    `const api = new Proxy({}, { get: (_, key) => globalThis.__eventsAPI[key] });
     const subscribeCatalogChanged = (fn) => { globalThis.__eventsEmit = fn; return () => {}; };`],
]);

const ref = (id) => ({ agent: 'claude', id });
const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

async function fixture(run) {
  const calls = [];
  const api = {
    failGroups: false,
    listGroups: async () => {
      calls.push('groups');
      if (api.failGroups) throw new Error('offline');
      return [{ key: 'group', sessions: [ref('a'), ref('b')] }];
    },
    agentCounts: async () => ({}),
    listSessions: async () => { calls.push('sessions'); return [{ ref: ref('a') }, { ref: ref('b') }]; },
    getSessionMeta: async (r) => { calls.push(`meta ${r.id}`); return { ref: r }; },
  };
  globalThis.__eventsAPI = api;
  const store = new AppState();
  const emit = async (groupsDirty, changed) => {
    calls.length = 0;
    globalThis.__eventsEmit({ changed, removed: [], groupsDirty });
    await flush();
    return [...calls];
  };
  try {
    await store.init();
    await run({ store, api, calls, emit });
  } finally {
    store.destroy();
    delete globalThis.__eventsAPI;
    delete globalThis.__eventsEmit;
  }
}

test('an event without a tree change reloads only the list and the open session', async () => {
  await fixture(async ({ emit }) => {
    assert.deepEqual(await emit(false, [ref('a')]), ['sessions', 'meta a']);
    assert.deepEqual(await emit(false, [ref('b')]), ['sessions']);
    assert.deepEqual(await emit(false, [ref('elsewhere')]), []);
    assert.deepEqual(await emit(true, [ref('b')]), ['groups', 'sessions']);
  });
});

test('an event without a tree change retries a tree load that failed', async () => {
  await fixture(async ({ api, emit }) => {
    api.failGroups = true;
    await emit(true, [ref('b')]);
    api.failGroups = false;
    assert.deepEqual(await emit(false, [ref('b')]), ['groups', 'sessions']);
    assert.deepEqual(await emit(false, [ref('b')]), ['sessions']);
  });
});

test('an event without a tree change keeps a group the tree in hand does not have yet', async () => {
  await fixture(async ({ store, emit }) => {
    // As when going back to another grouping mode: its tree is still loading.
    store.selectedGroupKey = 'group-of-the-next-tree';
    await emit(false, [ref('a')]);
    assert.equal(store.selectedGroupKey, 'group-of-the-next-tree');
  });
});
