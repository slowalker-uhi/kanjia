package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// EventLookupDiag records what the database knows about an event id that a
// detail request just missed (KJ-R67-007).
//
// Round 69 (KJ-R69-003): the sample is ONE explicit, short read transaction,
// so MAX(id) and the existence probe share a snapshot and the transaction is
// rolled back before the function returns. The write handle is sampled only
// when the write gate is free (TryLock): a diagnostic must never queue behind
// a writer or make a 404 storm contend with ingestion. When the gate is busy
// the sample says so instead of blocking.
type EventLookupDiag struct {
	MaxID        int64
	VisibleRead  bool
	VisibleWrite bool
	WriteChecked bool
	ReadTxOK     bool
	ReadErr      string
	WriteErr     string
	SampleMS     int64
}

// eventLookupDiagTimeout bounds the whole sample: one read transaction and one
// optional write-handle probe.
const eventLookupDiagTimeout = 800 * time.Millisecond

// DiagnoseEventLookup runs only on the 404 path of GET /api/events/{id}.
func (s *Store) DiagnoseEventLookup(ctx context.Context, id int64) EventLookupDiag {
	d := EventLookupDiag{SampleMS: time.Now().UnixMilli()}
	ctx, cancel := context.WithTimeout(ctx, eventLookupDiagTimeout)
	defer cancel()

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		d.ReadErr = err.Error()
		return d
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0) FROM events`).Scan(&d.MaxID); err != nil {
		d.ReadErr = err.Error()
	} else {
		d.ReadTxOK = true
	}
	var one int
	switch err := tx.QueryRowContext(ctx, `SELECT 1 FROM events WHERE id = ?`, id).Scan(&one); {
	case err == nil:
		d.VisibleRead = true
	case errors.Is(err, sql.ErrNoRows):
		// Expected on a 404: the snapshot really does not have the row.
	default:
		if d.ReadErr == "" {
			d.ReadErr = err.Error()
		}
	}
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) && d.ReadErr == "" {
		d.ReadErr = "rollback: " + err.Error()
	}

	// The write handle is the single connection every insert commits through:
	// a row visible there and not on the reader means the reader snapshot was
	// behind. TryLock keeps the diagnostic out of the writers' way.
	if s.writeMu.TryLock() {
		d.WriteChecked = true
		var v int
		err := s.wdb.QueryRowContext(ctx, `SELECT 1 FROM events WHERE id = ?`, id).Scan(&v)
		s.writeMu.Unlock()
		switch {
		case err == nil:
			d.VisibleWrite = true
		case errors.Is(err, sql.ErrNoRows):
		default:
			d.WriteErr = err.Error()
		}
	}
	return d
}
