# Performance hotspots — tasks

- **Plan:** [performance-hotspots.md](../../plan/performance-hotspots.md)
- **Progress:** 15/21 done

Planned 2026-12-28 from an audit of v1.8.1. PH-01 to PH-03 change no
behavior and come first. PH-06, PH-12 and PH-13 measure before anything is
changed. Estimates are a coding agent's working time with test runs, except
PH-14, which needs a person.

| Task | Status | Scope | Est | Depends on |
|---|---|---|---|---|
| [PH-01](PH-01.md) | ✅ Done | Search: hash and copy only files that match, open the root once | 10 min | — |
| [PH-02](PH-02.md) | ✅ Done | Catalog: reuse the sorted list, check folders without a copy | 10 min | — |
| [PH-03](PH-03.md) | ✅ Done | Problems panel: group findings once | 10 min | — |
| [PH-04](PH-04.md) | ✅ Done | Catalog events: skip reloads that change nothing | 20 min | PH-02 |
| [PH-05](PH-05.md) | ✅ Done | Selected group: build one tree, not three | 10 min | PH-02 |
| [PH-06](PH-06.md) | ✅ Done | Spike: first page without a full parse | 20 min | — |
| [PH-07](PH-07.md) | 🟡 Partial | Search index: rebuild only the changed end | 30 min | — |
| [PH-08](PH-08.md) | ✅ Done | Index worker: cheaper idle polling | 15 min | — |
| [PH-09](PH-09.md) | ✅ Done | Go to File: one refresh at a time | 20 min | — |
| [PH-10](PH-10.md) | ✅ Done | Open files: stream hashes, active tab first | 15 min | — |
| [PH-11](PH-11.md) | ✅ Done | Search: unused Git status, dense matches | 15 min | PH-01 |
| [PH-12](PH-12.md) | ✅ Done | Profile long transcripts, choose an approach | 30 min | — |
| [PH-13](PH-13.md) | ✅ Done | Profile live replies, fix if needed | 20 min | — |
| [PH-14](PH-14.md) | ⬜ Not started | Desktop check of PH-01 to PH-05 | 1 h (a person) | PH-01 to PH-05 |
| [PH-15](PH-15.md) | ✅ Done | Index backlog: queue read and count per job | 1 h | PH-08 |
| [PH-16](PH-16.md) | ✅ Done | Search: previews keep whole files in memory | 15 min | PH-11 |
| [PH-17](PH-17.md) | ✅ Done | Claude metadata: read each record's fields once | 30 min | — |
| [PH-18](PH-18.md) | ⛔ Blocked | First page: store a boundary at each full parse | 2 h | — |
| [PH-19](PH-19.md) | ⛔ Blocked | First page: serve it from the boundary | 3 h | PH-18 |
| [PH-20](PH-20.md) | ⛔ Blocked | Bound the loaded transcript window | 3 h | — |
| [PH-21](PH-21.md) | ⛔ Blocked | Index a backlog faster than one job per tick | 1 h | — |
