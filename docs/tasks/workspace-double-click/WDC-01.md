# WDC-01 — Double-click a workspace row to open Go to File

- **Status:** ✅ Done
- **Estimate:** 1 h
- **Depends on:** None
- **Plan:** [workspace-double-click.md](../../plan/workspace-double-click.md)

## Scope

A double-click on a directory row in the sidebar's workspace list opens Go to
File for that directory. The first click still selects the workspace and
opens its latest session; the second click of the pair does not select again.

## Likely files

- `frontend/src/lib/components/sidebar/GroupNodeItem.svelte`
- `frontend/test/workspace-double-click.test.mjs`

## Acceptance criteria

- Double-clicking a directory row calls `files.show(cwd)` once and selects
  the row once.
- Single clicks, programmatic clicks and Enter only select.
- Missing directories, agent group rows and double-clicks on the disclosure,
  ⋯ and star buttons do not open Go to File.

## Tests

Run the new test file, the frontend suite, Svelte check and production build.

## Evidence

Done:

- `GroupNodeItem.svelte`: `handleRowClick` returns early when the click's
  `detail > 1`; new `handleRowDoubleClick` on the row's `ondblclick` calls
  `files.show(node.cwd)` for directory rows with a `cwd` that is not missing,
  unless the target is inside a `button`.
- `test/workspace-double-click.test.mjs`: mounts the row with a recording
  `files.show` and covers the acceptance criteria (5 tests). With the change
  reverted, 3 of the 5 fail.

Verified (from `frontend/`):

- `node --loader ./test/resolver.mjs --test test/workspace-double-click.test.mjs test/workspace-stars.test.mjs`:
  15 pass, 0 fail.
- `npm test`: 1643 tests, 1638 pass, 0 fail, 5 skipped.
- `npm run check`: 0 errors, 0 warnings. `npm run build`: succeeds.

Not checked: double-clicking a workspace in the running desktop app.
