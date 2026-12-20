# Task notifications with any fields

## Goal

Claude Code's Monitor tool writes a `<task-notification>` with a
`<task-id>`, a `<summary>` and an `<event>` holding the watched log lines.
The parser accepts only the fields it knew about, so these envelopes show as
raw XML in a "You" bubble. Each new field Claude Code adds causes the same
break.

A `<task-notification>` with a `<task-id>` always comes from Claude Code
running a task. Show every such envelope as an assistant notification,
whatever fields it has.

## Design and decisions

- An envelope with at least one `<task-id>` is recognized whatever its
  fields. Fields may repeat; their values are joined.
- Known fields are formatted as before. An unknown field goes to Chat after
  Summary, Result and Note, in the order it appears. Its label comes from the
  tag name (`event` → **Event**, `exit-code` → **Exit code**). Its value
  goes in a fenced block so log lines keep their line breaks and are not
  read as Markdown.
- Unknown `<usage>` sub-fields are listed as `name: value`. A usage body
  that is not made of fields is shown as it is.
- If an envelope with a task ID cannot be split into fields (stray or
  ambiguous closing tags), it still becomes an assistant message: Chat shows
  the whole envelope in a fenced block, so nothing is lost.
- Envelopes without a `<task-id>` keep the old strict rules: known fields
  only, no repeats except as before, and a summary, result, note or status.
- Text-only records with several envelopes are recognized only when every
  envelope is. Mixed prose or non-text blocks stay a user message.
- No frontend change, and no scan checkpoint bump: transcripts are parsed
  when opened.

## Risks

- A user who pastes a complete envelope with a task ID as their whole
  message sees it as an assistant notification. This already applies to
  known envelopes and is unlikely.
- Labels for unknown fields are only as readable as the tag names Claude
  Code chooses.

## Release criteria

- Parser tests: the Monitor envelope shows **Summary** and **Event** in
  Chat with its lines intact, and the task ID in the notice; unknown fields,
  repeated fields, unknown usage sub-fields and unparsable bodies with a task
  ID are recognized; envelopes without a task ID keep falling back as before.
- A loader test turns the Monitor envelope in a user record into an
  assistant message.
- `go test ./internal/provider/claude/...` passes; `go vet` and `gofumpt`
  are clean on the changed files.
