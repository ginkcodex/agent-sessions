import test from 'node:test';
import assert from 'node:assert/strict';
import { fixtureStore, loadServerModule } from './helpers.mjs';

const STORE_URL = new URL('../src/lib/stores/files.svelte.ts', import.meta.url);
let storeModule;

async function setup() {
  const lib = (rel) => JSON.stringify(new URL(rel, STORE_URL).href);
  storeModule ??= await loadServerModule(STORE_URL, [
    ["import { api } from '../api';", fixtureStore('api', '__relist')],
    ["'../manage'", lib('../manage.ts')],
    ["'../link'", lib('../link.ts')],
    ["'../files'", lib('../files.ts')],
    ["'../fileEditing'", lib('../fileEditing.ts')],
    ["import { link } from './link.svelte';", "const link = { dataHost: undefined, blockedReason: null };"],
  ]);
  const requests = [], folders = [];
  let held = false;
  const answer = (request, files, extra = {}) => request.resolve({ root: request.dir, files, ...extra });
  globalThis.__relist = { api: {
    listFiles: (dir) => {
      if (!held) return Promise.resolve({ root: dir, files: ['old'] });
      const { promise, resolve, reject } = Promise.withResolvers();
      requests.push({ dir, resolve, reject });
      return promise;
    },
    listDirectory: async (_dir, path) => { folders.push(path); return { files: [], directories: [] }; },
  } };
  const store = new storeModule.FilesStore();
  await store.show('/p');
  held = true;
  return { store, requests, folders, answer };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

test('refreshes asked for during a quiet refresh become one more after it', async () => {
  const { store, requests, answer } = await setup();
  const calls = [store.refreshListing(), store.refreshListing(), store.refreshListing()];
  assert.equal(requests.length, 1, 'only one request runs');

  answer(requests[0], ['first']);
  await settle();
  assert.deepEqual(store.listing.files, ['first'], 'the reply is shown, not superseded');
  assert.equal(requests.length, 2, 'the changes during it lead to one more');

  answer(requests[1], ['second']);
  await Promise.all(calls);
  assert.deepEqual(store.listing.files, ['second']);
  assert.equal(requests.length, 2);

  const later = store.refreshListing();
  assert.equal(requests.length, 3, 'a finished refresh blocks nothing');
  answer(requests[2], ['third']);
  await later;
});

test('a failed quiet refresh still runs the one waiting, and later ones', async () => {
  const { store, requests, answer } = await setup();
  const calls = [store.refreshListing(), store.refreshListing()];
  requests[0].reject(new Error('gone'));
  await settle();
  assert.equal(requests.length, 2);
  answer(requests[1], ['back']);
  await Promise.all(calls);
  assert.equal(store.listError, null);
  assert.deepEqual(store.listing.files, ['back']);
});

test('a manual refresh takes over from a quiet one', async () => {
  const { store, requests, answer } = await setup();
  const quiet = [store.refreshListing(), store.refreshListing()];
  const manual = store.refresh();
  assert.equal(requests.length, 2);
  answer(requests[1], ['manual']);
  await manual;
  answer(requests[0], ['stale']);
  await Promise.all(quiet);
  assert.deepEqual(store.listing.files, ['manual'], 'the superseded reply is dropped');
  assert.equal(requests.length, 2, 'the manual request covers the waiting one');
});

test('another folder does not wait for, or take, an earlier reply', async () => {
  const { store, requests, answer } = await setup();
  const first = store.refreshListing();
  const show = store.show('/q');
  assert.equal(requests.length, 2);
  answer(requests[1], ['q']);
  await show;
  const quiet = store.refreshListing();
  assert.equal(requests.length, 3, 'the request for /p does not hold back /q');
  answer(requests[0], ['p']);
  await first;
  assert.deepEqual(store.listing.files, ['q']);
  const joined = store.refreshListing();
  assert.equal(requests.length, 3, 'the finished /p request leaves /q\'s in place');
  answer(requests[2], ['q2']);
  await settle();
  answer(requests[3], ['q3']);
  await Promise.all([quiet, joined]);
  assert.deepEqual(store.listing.files, ['q3']);
});

test('a reconnect drops the running reply and starts afresh', async () => {
  const { store, requests, answer } = await setup();
  const before = store.refreshListing();
  const after = store.connectionChanged(undefined);
  answer(requests.at(-1), ['reconnected']);
  await after;
  const quiet = store.refreshListing();
  assert.equal(requests.length, 3);
  answer(requests[0], ['old connection']);
  answer(requests[2], ['latest']);
  await Promise.all([before, quiet]);
  assert.deepEqual(store.listing.files, ['latest']);
});

test('an open lazy folder is read again after a quiet refresh', async () => {
  const { store, requests, folders, answer } = await setup();
  const extra = { ignoredDirectories: ['node_modules'] };
  const first = store.refreshListing();
  answer(requests[0], ['a'], extra);
  await first;
  store.setExpanded(new Set(['node_modules']));
  await settle();
  const read = folders.length;
  assert.ok(read > 0, 'the folder was read when opened');
  const second = store.refreshListing();
  answer(requests[1], ['a'], extra);
  await second;
  await settle();
  assert.equal(folders.length, read + 1);
});
