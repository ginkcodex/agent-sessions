# Double-click a workspace to open Go to File

## Goal

A click on a directory row in the workspace list selects that workspace and
opens its latest session in the transcript. Opening Go to File for the same
directory takes two more steps: the ⋯ menu (or right-click), then
**Go to File…**. Let a double-click on the row open Go to File directly.

## Design

- `GroupNodeItem.svelte` handles `dblclick` on a directory row that has a
  `cwd`, and calls `files.show(cwd)`, the same call the menu item makes.
- The first click of the double-click still selects the workspace and opens
  its latest session, so Go to File opens over the transcript of that
  workspace.
- The second click of the pair (`MouseEvent.detail > 1`) is ignored, so the
  group is not selected twice, sessions are not reloaded twice and no
  duplicate back/forward history entry is pushed.
- Double-clicks that land on the row's own buttons (disclosure arrow, ⋯,
  star) do nothing extra; those keep their single-click meaning.

## Decisions

- Directory rows only. Agent group and flat session rows have no directory
  menu and no Go to File item, so a double-click there stays a click.
- A missing directory (`cwdMissing`) does not open Go to File, matching the
  disabled menu item.
- Keyboard: unchanged. Enter/Space still select the row; Go to File stays
  reachable from the ⋯ menu.
- No delay on single clicks. Waiting to tell a click from a double-click
  would slow the common action; selecting first and then opening the dialog
  is cheap and matches how file managers behave.

## Risks

- Discoverability: a double-click has no visible affordance. The menu item
  stays, so nothing is lost for users who never find it.
- A slow session load after the first click finishes while Go to File is
  open. The transcript does not take focus on load, so the dialog keeps it.

## Release criteria

- Tests: a double-click selects once and opens Go to File for the row's
  directory; single clicks and Enter only select; missing directories, agent
  group rows and the row's buttons do not open it.
- Frontend tests, Svelte check and production build pass; record checks not
  run.
