# First transcript page without a full parse (PH-06)

Spike result, 2026-12-28. Plan:
[performance-hotspots.md](performance-hotspots.md). No product code was
written.

## Answer

It can be done for Claude and Codex, from a boundary stored the last time the
whole log was parsed. The page is replaced when the full parse ends. It is
not a small change (two providers, stored state, the page protocol), so it
waits for a decision: [PH-18](../tasks/performance-hotspots/PH-18.md) and
[PH-19](../tasks/performance-hotspots/PH-19.md).

## Measured

`Load` on generated logs of 38 MB, on a Ryzen 7 8845H. "Big" is 256 turns with
large prompts, "small" is many turns of short records. "Last 25 turns" parses
a file holding only those, which is what a boundary would leave to parse.

| Log | Full parse | Last 25 turns |
|---|---|---|
| Claude, big | 266 ms, 202 MB allocated | 28 ms, 21 MB |
| Claude, small | 1.21 s, 367 MB | 0.9 ms, 1.2 MB |
| Codex, big | 228 ms, 172 MB | 24 ms, 18 MB |
| Codex, small | 576 ms, 268 MB | 1.1 ms, 1.4 MB |

Reading the lines alone takes 3–7 ms, so the cost is in decoding.

## Approach A: a stored boundary

After a full parse, store for the log: a line offset some messages before the
end, the number of messages before it, the parser state below, and a digest
like `provider.PrefixDigest`. A cold first page validates it, parses from the
offset and returns the real offset and total. The index worker already parses
every changed session, so most sessions would have one.

| Question | How it is kept |
|---|---|
| Order, offset, total | Same parser over the same lines, plus the stored count. |
| Revision | The page has none. The full parse starts at once and its page, with a revision, replaces this one. |
| Tool results, Claude | A result for a call above the boundary changes no message in the page and adds none. |
| Tool results, Codex | Needs the call IDs above the boundary: an unknown result adds a system message, and a repeated call ID is skipped. |
| Codex turns | Store the model, and put the boundary where no assistant turn is open. |
| Claude split messages | Store the current message ID: a later record with it changes the message above, and adds none. |
| Claude branches | The loader ignores `parentUuid` and shows records in file order, so a tail parse shows the same. |
| Compaction | A summary for a boundary above the page changes no message in it. |
| Partly written last line | Same disposable fork as today. |
| Current source | The source is resolved again on every call; the boundary is used only for the same path with a matching digest. |

Limits:

- The digest covers the first and last 4 KiB before the offset. A rewrite in
  the middle that keeps both gives a wrong offset and total until the full
  parse replaces the page. A full parse today cannot be wrong this way.
- Metadata is built from the whole file, so it cannot come from the tail. A
  page carries none today.

Fall back to the full parse when there is no boundary, the path or digest does
not match, the file is shorter than the offset, the page asked for starts
before the boundary (scrolling up, a search hit, an anchor), or the tail holds
fewer messages than asked.

## Approach B: a partial page from the end, with nothing stored

Read back from the end, parse from a line start, and replace the page later.

It works for sessions never parsed before, but cannot report the real offset or
total without counting every message, which repeats each parser's rules in a
second place. The first message may be cut in two, Codex messages lack their
model, and a Codex result for a call above shows as an extra notice. The page
protocol and every client would need to accept an unknown offset. Not
recommended.

## Cheaper first step

A cold Claude load decodes each record twice: `checkpoint.consume` for the
metadata, then `loader.record` for the messages. In the small log each takes
about 46% of the load, and `consume` scans the line once per field it reads.
Reading the fields in one pass changes no output:
[PH-17](../tasks/performance-hotspots/PH-17.md).
