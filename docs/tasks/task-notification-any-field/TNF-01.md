# TNF-01 — Recognize every task notification with a task ID

- **Status:** ✅ Done
- **Estimate:** 2 h
- **Depends on:** None
- **Plan:** [task-notification-any-field.md](../../plan/task-notification-any-field.md)

## Scope

A `<task-notification>` with a `<task-id>` becomes an assistant message
whatever its fields. Unknown fields show in Chat under a label made from the
tag name, in a fenced block. Unparsable bodies with a task ID show the raw
envelope in a fenced block. Envelopes without a task ID keep the old rules.

## Likely files

- `internal/provider/claude/task_notification.go`
- `internal/provider/claude/task_notification_test.go`

## Acceptance criteria and tests

- The Monitor envelope (task ID, summary, multi-line `event`) gives Chat
  text `**Summary**` … `**Event**` with the lines in a fenced block, and a
  notice with `**Task ID**`.
- With a task ID: unknown fields, repeated fields, unknown usage sub-fields,
  a task ID alone, and ambiguous closing tags are all recognized.
- Without a task ID: every case in `TestTaskNotificationFallback` that has
  no task ID still falls back.
- A loader test: the Monitor envelope in a user record becomes an assistant
  message.
- `go test ./internal/provider/claude/...`, `go vet`, `gofumpt -l`.

## Evidence

- Done:
  - `notificationFields` has a strict mode (the known fields, only
    `task-id` repeats) and a lenient one (any tag name, every field may
    repeat). It returns fields in order, so unknown ones show as they came.
  - An envelope whose lenient reading has a `task-id` is formatted
    leniently: unknown fields go to Chat as **Label** plus a fenced block,
    unknown usage counters as `name: value`, a text usage body as it is.
  - If that gives nothing, or the body cannot be split but contains
    `<task-id>`, Chat shows the whole envelope in a fenced block under
    **Task notification**.
  - Without a task ID, the strict rules apply as before.
- Tests:
  - `TestTaskNotificationMonitorEvent`: Summary plus **Event** with both
    lines in a fence and the entity decoded; notice **Task ID**.
  - `TestTaskNotificationAnyFieldsWithTaskID`: task ID only, unknown field,
    backticks in a field (longer fence), repeated status, unknown and text
    usage, a stray closing tag, an ambiguous field, marker-only IDs, and a
    Monitor envelope followed by a completed one.
  - `TestTaskNotificationFallback`: the cases without a task ID still fall
    back. Added: a stray `</task-id>` without an opening one, trailing
    prose, and a second envelope without a task ID and with an unknown
    field.
  - `TestLoadTaskNotification/monitor_event`: a user record becomes an
    assistant message.
  - `go test -race ./internal/provider/...`: all pass. `go vet`, `gofumpt
    -l` and `golangci-lint` report nothing in the changed files.
  - A throwaway test (since deleted) loaded the real session where this
    came up, through the provider: no raw envelopes are left in user
    messages, and all 6 Monitor events show **Event**. The same check on
    every local Claude session with notifications (10): no raw user bubbles
    and no raw fallbacks.
- Not checked: the app window. Rendering goes through the existing assistant
  notification path, which is unchanged.
