# Performance hotspots

Planned 2026-12-28. Tasks: [performance-hotspots](../tasks/performance-hotspots/README.md).

An audit of v1.8.1 (`4f88799`) looked for work that is repeated or thrown
away. It found eight hotspots. This plan reviews a fix for each, says which
are safe to make now, and leaves the rest as tasks with the behavior they
must keep. It is not performance Milestone 4, which
[performance.md](performance.md) still has to design.

## Findings

Synthetic data, Linux/WSL2, Ryzen 7 8845H. Times are backend operations, not
what a user sees in the app or over SSH. MB is memory allocated per
operation, not peak use.

| # | Hotspot | Measured |
|---|---|---|
| 1 | A catalog event reloads the tree, agent counts and often the list; each call copies and sorts the whole catalog (`internal/scan/catalog.go`, `internal/engine/service.go`) | 1,000 sessions: 4.3–4.5 ms, 4.1 MB. 10,000: 42.6–43.1 ms, 40.8 MB |
| 2 | The first page of a transcript parses the whole file, then drops all but 256 KB | 38 MB log: Claude 362–364 ms, Codex 283–290 ms, about 200 MB |
| 3 | Appending one message rebuilds every search document of the session and reads every stored one; only the writes are incremental | 1,000 messages: 7.6–7.8 ms. 10,000: 65.5 ms, 44.6 MB |
| 4 | Workspace search hashes and copies every file, also those without a match, and reopens the project root for each | 5,000 files, no match: 281–297 ms, 120 MB |
| 5 | Go to File relists the project on refresh, and its file probes read and hash unchanged files | 20,001 files: 152–230 ms, six Git calls |
| 6 | The transcript view keeps every loaded message in the DOM | Not measured |
| 7 | Live chat renders the growing reply's whole Markdown again for each chunk | Not measured |
| 8 | The Problems panel filters all findings once per expanded file, up to 10,000 findings | Not measured in the app |

## Decisions

### Safe now

- **Search (4), PH-01.** Only a file with matches is returned, so only it
  needs a revision. The no-match check can run on the bytes read, without a
  copy into a string: text files are valid UTF-8, for which Go's regexp gives
  the same answer either way. One `os.Root` serves the whole search, as
  downloads already do; symlinks out of the project stay refused.
- **Catalog snapshot (1), PH-02.** The catalog keeps its sorted list until the
  next change. Callers still get their own copy, so none can alter another's.
  The chat live badge is still added per call and never cached. The check
  that a directory belongs to a session reads the list without copying it.
- **Problems (8), PH-03.** Findings are grouped by file once. They are already
  sorted by file, so order, filters, selection and collapsed files stay.

### Done with a condition

- **Fewer reloads (1), PH-04.** The tree depends on more than which sessions
  exist: title, time, folder, archive state and live badge all show in it or
  filter it. An event skips the reload only when the server proves none of
  these changed. Older servers keep today's full reload.

### Not yet

- **First page (2), PH-06.** Reading only the end of a file is not safe as is.
  A page reports its real offset and the total, a tool result joins a call
  that may be far above it, and a Claude file can hold several branches. A
  spike must show a way to keep these before any code is planned. The spike
  ([result](performance-hotspots-first-page.md)) found one, from a stored
  boundary; building it waits for a decision.
- **Search index (3), PH-07.** A parser's `FirstChanged` is relative to its own
  previous snapshot, which may not be the one the index stored. Skipping the
  unchanged part is right only when both are proven the same; otherwise the
  index silently misses text. PH-07 made extracting the text cheaper instead;
  the prefix is still rebuilt.
- **Go to File (5), PH-09 and PH-10.** Changes made outside the app produce no
  event we could rely on, so the periodic refresh must stay. Size and time
  alone do not prove a file unchanged, so probes must keep hashing.
- **Transcript DOM (6), PH-12, and live Markdown (7), PH-13.** Profile first.
  Dropping rows can break scroll anchors, find and focus; delaying chunks can
  reorder text around tool calls and questions. PH-12 measured the transcript: nothing to
  change up to 200 loaded messages; keep the DOM, and bound the window by
  dropping far rows (PH-20), which waits for a decision. PH-13 keeps a live reply's
  unchanged blocks instead of delaying chunks, so their order is untouched.
- **Index backlog, PH-15.** The queue read is not what bounds a drain; the one
  job per 150 ms tick is. PH-21 shortens that wait after a job that worked,
  trading CPU share for time; failures keep the tick.

### Dropped

- Caching the lookup maps of `reconcile` (`frontend/src/lib/chatTail.ts`) by
  saved messages. It runs when the messages change, and then the cache would
  miss; otherwise only at a turn's start or end.
- Stopping `FindAllStringIndex` at the match cap by passing it a count. It
  counts empty matches too, so a pattern such as `a*` could lose real ones.
  PH-11 may use another way.

## Risks

- **Stale catalog list.** Every method that writes `byKey` must drop the
  cached list. Tests call each of them after a read and compare.
- **Memory.** The catalog keeps one extra list of session metadata, where
  before three were made for each refresh.
- **Project folder replaced during a search.** The search now stays in the
  folder it started in instead of following the new one. If the root cannot
  be opened, it reports the error instead of an empty result.

## Release criteria

- PH-01 to PH-03: existing tests pass, new tests cover the risks above, and
  the benchmarks improve on the same machine.
- Every later task states its fallback and has a test for it.
- The desktop app is checked by hand (PH-14) before the gains are claimed for
  what users see.
