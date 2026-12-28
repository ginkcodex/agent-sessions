import test from 'node:test';
import assert from 'node:assert/strict';
import { JSDOM } from 'jsdom';
import { patchHtml } from '../src/lib/patchHtml.ts';
import { renderMarkdown } from '../src/lib/markdown.ts';

const { window } = new JSDOM('<!doctype html><div id="live"></div><div id="whole"></div>');
const live = window.document.getElementById('live');
const whole = window.document.getElementById('whole');

const reply = [
  '# Title', '', 'Text with **bold**, `code` and [a link](internal/a.go:3).', '',
  '- one', '- two', '  - nested', '', '| a | b |', '|---|---|', '| 1 | 2 |', '',
  '> quoted', '> more', '', '```bash', '$ ls -la', '```', '', '```mermaid', 'graph TD; A-->B', '```', '',
  '## Title', '', 'Raw <b>html</b> & entities.', '', '1. first', '2. second', '', '---', 'end',
].join('\n');

test('patchHtml matches a whole render at every step of a streamed reply', () => {
  for (const step of [1, 7, 40]) {
    live.textContent = '';
    for (let at = step; at < reply.length + step; at += step) {
      const html = renderMarkdown(reply.slice(0, at), 'transcript', undefined, { runnable: true });
      patchHtml(live, html);
      whole.innerHTML = html;
      assert.equal(live.innerHTML, whole.innerHTML, `step ${step}, ${at} characters`);
    }
  }
});

test('patchHtml keeps unchanged leading nodes, and what was changed inside them', () => {
  const box = window.document.createElement('div');
  patchHtml(box, '<h1>a</h1>\n<p>b</p>\n<p>c</p>');
  const [heading, , first] = box.childNodes;
  heading.dataset.drawn = 'yes';
  patchHtml(box, '<h1>a</h1>\n<p>b</p>\n<p>c more</p>\n<p>d</p>');
  assert.equal(box.childNodes[0], heading);
  assert.equal(box.childNodes[2], first);
  assert.equal(heading.dataset.drawn, 'yes');
  assert.notEqual(box.childNodes[4], undefined);
  assert.equal(box.textContent, 'a\nb\nc more\nd');

  patchHtml(box, '<h1>z</h1>\n<p>b</p>');
  assert.notEqual(box.childNodes[0], heading, 'a change at the start replaces from there');
  assert.equal(box.innerHTML, '<h1>z</h1>\n<p>b</p>');
  patchHtml(box, '');
  assert.equal(box.childNodes.length, 0);
  patchHtml(box, '<p>again</p>');
  assert.equal(box.innerHTML, '<p>again</p>');

  // Content cleared behind its back is put back, not taken to be there still.
  box.textContent = '';
  patchHtml(box, '<p>again</p>');
  assert.equal(box.innerHTML, '<p>again</p>');
});
