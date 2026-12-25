package store

import (
	"context"
	"database/sql"
)

// EventLookupDiag records what the database knows about an event id that a
// detail request just missed (KJ-R67-007).
//
// VisibleRead is a fresh query on the read pool, VisibleWrite the same query on
// the single write connection. They differ when a pooled reader is looking at
// an older WAL snapshot, which is exactly the "404 now, 200 a second later"
// pattern this diagnostic exists to prove or rule out.
type EventLookupDiag struct {
	MaxID        int64
	Count        int64
	VisibleRead  bool
	VisibleWrite bool
	ReadErr      string
	WriteErr     string
}

// DiagnoseEventLookup runs only on the 404 path of GET /api/events/{id}, so
// its two small queries never sit in front of a normal read.
func (s *Store) DiagnoseEventLookup(ctx context.Context, id int64) EventLookupDiag {
	var d EventLookupDiag
	rows, err := s.query(ctx, `SELECT COALESCE(MAX(id),0), COUNT(*) FROM events`)
	if err != nil {
		d.ReadErr = err.Error()
	} else {
		if rows.Next() {
			if e := rows.Scan(&d.MaxID, &d.Count); e != nil {
				d.ReadErr = e.Error()
			}
		}
		_ = rows.Close()
	}
	rows2, err := s.query(ctx, `SELECT 1 FROM events WHERE id = ?`, id)
	if err != nil {
		if d.ReadErr == "" {
			d.ReadErr = err.Error()
		}
	} else {
		d.VisibleRead = rows2.Next()
		_ = rows2.Close()
	}
	// The write handle is the one connection every insert commits through: if
	// the row is visible there and not on the reader, the reader's snapshot is
	// behind.
	s.writeMu.Lock()
	var one int
	err = s.wdb.QueryRowContext(ctx, `SELECT 1 FROM events WHERE id = ?`, id).Scan(&one)
	s.writeMu.Unlock()
	if err == nil {
		d.VisibleWrite = true
	} else if err != sql.ErrNoRows && d.WriteErr == "" {
		d.WriteErr = err.Error()
	}
	return d
}
