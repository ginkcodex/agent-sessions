package index

import (
	"context"
	"database/sql"
)

// changeWatch tells whether anything was committed to the database since an
// earlier look, by this process or another one. SQLite's data_version only
// compares within one connection, and only sees other connections' commits, so
// the watch keeps a read-only connection of its own. That also leaves the
// pooled ones to queries and writes.
type changeWatch struct {
	db   *sql.DB
	conn *sql.Conn
}

// watchChanges returns nil when the connection cannot be opened. The caller
// then has to assume that the database changed.
func (d *DB) watchChanges(ctx context.Context) *changeWatch {
	if d.db == nil {
		return nil
	}
	db, err := sql.Open("sqlite", readOnlyDSN(d.path))
	if err != nil {
		return nil
	}
	// A pinned connection is never replaced by a new one, whose version
	// numbers would not compare with the old ones.
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil
	}
	return &changeWatch{db: db, conn: conn}
}

// version returns a number that differs after a commit. ok is false when it
// cannot be read.
func (c *changeWatch) version(ctx context.Context) (v int64, ok bool) {
	if c == nil {
		return 0, false
	}
	err := c.conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&v)
	return v, err == nil
}

func (c *changeWatch) close() {
	if c == nil {
		return
	}
	_ = c.conn.Close()
	_ = c.db.Close()
}

// ftsQueue is the worker's copy of the job queue, read again only after a
// commit. Waiting out a debounce or a backoff needs no new read.
type ftsQueue struct {
	jobs    []ftsJob
	version int64
	current bool
}

// refresh reads the queue if it may have changed, and reports whether it did.
func (q *ftsQueue) refresh(ctx context.Context, db *DB, watch *changeWatch) (bool, error) {
	// The version is read first, so that a commit during the read below shows
	// up next time.
	version, watched := watch.version(ctx)
	if q.current && watched && version == q.version {
		return false, nil
	}
	jobs, err := db.pendingFTSJobs(ctx)
	q.jobs, q.version, q.current = jobs, version, watched && err == nil
	if err != nil {
		q.jobs = nil
		return false, err
	}
	return true, nil
}
