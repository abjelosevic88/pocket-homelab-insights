package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// Source states (the last pull's outcome for one app and one person).
const (
	StateNever    = "never"
	StateComplete = "complete"
	StateMissing  = "missing"
	StateRevoked  = "revoked"
	StateRunning  = "running"
)

// Source is one connected app for one person.
type Source struct {
	UserID         int64  `json:"-"`
	App            string `json:"app"`
	State          string `json:"state"`
	Detail         string `json:"detail"`
	Hidden         bool   `json:"hidden"`
	HiddenReason   string `json:"hidden_reason"`
	SnapshotID     *int64 `json:"snapshot_id"`
	LastPullAt     string `json:"last_pull_at"`
	LastCompleteAt string `json:"last_complete_at"`
	NextPullAt     string `json:"next_pull_at"`
	Demo           bool   `json:"demo"`
}

// Pull is one attempt to bring in an app's export.
type Pull struct {
	ID         int64  `json:"id"`
	UserID     int64  `json:"-"`
	App        string `json:"app"`
	Trigger    string `json:"trigger"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	State      string `json:"state"`
	Reason     string `json:"reason"`
	Bytes      int64  `json:"bytes"`
	Records    int    `json:"records"`
	Dropped    int    `json:"dropped"`
	Truncated  bool   `json:"truncated"`
	DateMin    string `json:"date_min"`
	DateMax    string `json:"date_max"`
	Schema     string `json:"schema"`
	SnapshotID *int64 `json:"snapshot_id"`
	// export cost
	WaitMs      int64 `json:"wait_ms"`      // until the app started answering (it builds the export)
	ReadMs      int64 `json:"read_ms"`      // streaming it through intake
	StoredBytes int64 `json:"stored_bytes"` // the snapshot on disk
	HeapBytes   int64 `json:"heap_bytes"`   // memory Insights held after reading it (rows kept)
	// Mode: how the app was read: export | full (the change feed's full
	// listing) | changes (only what changed since the last pull).
	Mode string `json:"mode"`
}

// Snapshot is one published folder of Parquet files.
type Snapshot struct {
	ID          int64  `json:"id"`
	UserID      int64  `json:"-"`
	App         string `json:"app"`
	PullID      int64  `json:"pull_id"`
	Day         string `json:"day"`
	Dir         string `json:"-"`
	Records     int    `json:"records"`
	DateMin     string `json:"date_min"`
	DateMax     string `json:"date_max"`
	Schema      string `json:"schema"`
	PublishedAt string `json:"published_at"`
	CompactedAt string `json:"compacted_at"`
}

// Notice is something the person should know about their data.
type Notice struct {
	ID        int64  `json:"id"`
	App       string `json:"app"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
	Read      bool   `json:"read"`
}

// Decision is the person's answer to a possible duplicate.
type Decision struct {
	Pair      string `json:"pair"`
	Outcome   string `json:"outcome"`
	DecidedAt string `json:"decided_at"`
}

// ---- sources ----

const sourceCols = `user_id, app, state, detail, hidden, hidden_reason, snapshot_id, last_pull_at, last_complete_at, next_pull_at, demo`

func scanSource(row interface{ Scan(...any) error }) (*Source, error) {
	var s Source
	var hidden, demo int
	var snap sql.NullInt64
	if err := row.Scan(&s.UserID, &s.App, &s.State, &s.Detail, &hidden, &s.HiddenReason, &snap, &s.LastPullAt, &s.LastCompleteAt, &s.NextPullAt, &demo); err != nil {
		return nil, notFound(err)
	}
	s.Hidden, s.Demo = hidden == 1, demo == 1
	if snap.Valid {
		v := snap.Int64
		s.SnapshotID = &v
	}
	return &s, nil
}

// GetSource returns one person's source row, creating it ("never") if missing.
func (s *Store) GetSource(ctx context.Context, uid int64, app string) (*Source, error) {
	if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO sources (user_id, app) VALUES (?, ?)`, uid, app); err != nil {
		return nil, err
	}
	return scanSource(s.DB.QueryRowContext(ctx, `SELECT `+sourceCols+` FROM sources WHERE user_id = ? AND app = ?`, uid, app))
}

// ListSources returns every source row of one person.
func (s *Store) ListSources(ctx context.Context, uid int64) ([]Source, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+sourceCols+` FROM sources WHERE user_id = ? ORDER BY app`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *src)
	}
	return out, rows.Err()
}

// AllSources lists every person's sources (the scheduler and the gate).
func (s *Store) AllSources(ctx context.Context) ([]Source, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+sourceCols+` FROM sources ORDER BY user_id, app`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *src)
	}
	return out, rows.Err()
}

// SetSourceState records a pull outcome that publishes nothing.
func (s *Store) SetSourceState(ctx context.Context, uid int64, app, state, detail string) error {
	if _, err := s.GetSource(ctx, uid, app); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE sources SET state = ?, detail = ?, last_pull_at = ? WHERE user_id = ? AND app = ?`, state, detail, Now(), uid, app)
	return err
}

// SetSourceHidden hides (or shows again) an app's data for a person.
func (s *Store) SetSourceHidden(ctx context.Context, uid int64, app string, hidden bool, reason string) error {
	if _, err := s.GetSource(ctx, uid, app); err != nil {
		return err
	}
	if !hidden {
		reason = ""
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE sources SET hidden = ?, hidden_reason = ? WHERE user_id = ? AND app = ?`, boolInt(hidden), reason, uid, app)
	return err
}

// HideAll hides every source of every person (the restore gate).
func (s *Store) HideAll(ctx context.Context, reason string) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE sources SET hidden = 1, hidden_reason = ? WHERE demo = 0`, reason)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// SetNextPull schedules the next nightly pull.
func (s *Store) SetNextPull(ctx context.Context, uid int64, app, at string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sources SET next_pull_at = ? WHERE user_id = ? AND app = ?`, at, uid, app)
	return err
}

// MarkDemo marks a source as invented demo data.
func (s *Store) MarkDemo(ctx context.Context, uid int64, app string) error {
	if _, err := s.GetSource(ctx, uid, app); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE sources SET demo = 1 WHERE user_id = ? AND app = ?`, uid, app)
	return err
}

// UnmarkDemo turns a demo source back into one never pulled (its data is
// the caller's to delete first, with ForgetApp).
func (s *Store) UnmarkDemo(ctx context.Context, uid int64, app string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sources SET demo = 0, state = ?, detail = '', snapshot_id = NULL, last_pull_at = '', last_complete_at = '' WHERE user_id = ? AND app = ?`, StateNever, uid, app)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM pulls WHERE user_id = ? AND app = ? AND trigger = 'demo'`, uid, app)
	return err
}

// BackdateSnapshot dates a snapshot as if it had been published at t (the
// demo's Money history, so its backtest has snapshots from the past).
func (s *Store) BackdateSnapshot(ctx context.Context, uid, id int64, t time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE snapshots SET day = ?, published_at = ? WHERE user_id = ? AND id = ?`,
		t.In(time.Local).Format("2006-01-02"), t.UTC().Format(time.RFC3339Nano), uid, id)
	return err
}

// ---- pulls ----

// StartPull records a pull that has begun.
func (s *Store) StartPull(ctx context.Context, uid int64, app, trigger string) (int64, error) {
	if _, err := s.GetSource(ctx, uid, app); err != nil {
		return 0, err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO pulls (user_id, app, trigger, started_at) VALUES (?, ?, ?, ?)`, uid, app, trigger, Now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// FinishPull stores how a pull ended (not its publish; see Publish).
func (s *Store) FinishPull(ctx context.Context, p *Pull) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE pulls SET finished_at = ?, state = ?, reason = ?, bytes = ?, records = ?, dropped = ?, truncated = ?, date_min = ?, date_max = ?, schema = ?, snapshot_id = ?,
		wait_ms = ?, read_ms = ?, stored_bytes = ?, heap_bytes = ?, mode = ? WHERE id = ? AND user_id = ?`,
		Now(), p.State, p.Reason, p.Bytes, p.Records, p.Dropped, boolInt(p.Truncated), p.DateMin, p.DateMax, p.Schema, nullI(p.SnapshotID),
		p.WaitMs, p.ReadMs, p.StoredBytes, p.HeapBytes, modeOr(p.Mode), p.ID, p.UserID)
	return err
}

// ListPulls returns a person's latest pulls (newest first).
func (s *Store) ListPulls(ctx context.Context, uid int64, app string, limit int) ([]Pull, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	q := `SELECT id, user_id, app, trigger, started_at, finished_at, state, reason, bytes, records, dropped, truncated, date_min, date_max, schema, snapshot_id,
		wait_ms, read_ms, stored_bytes, heap_bytes, mode FROM pulls WHERE user_id = ?`
	args := []any{uid}
	if app != "" {
		q += ` AND app = ?`
		args = append(args, app)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Pull{}
	for rows.Next() {
		var p Pull
		var tr int
		var snap sql.NullInt64
		if err := rows.Scan(&p.ID, &p.UserID, &p.App, &p.Trigger, &p.StartedAt, &p.FinishedAt, &p.State, &p.Reason, &p.Bytes, &p.Records, &p.Dropped, &tr, &p.DateMin, &p.DateMax, &p.Schema, &snap,
			&p.WaitMs, &p.ReadMs, &p.StoredBytes, &p.HeapBytes, &p.Mode); err != nil {
			return nil, err
		}
		p.Truncated = tr == 1
		if snap.Valid {
			v := snap.Int64
			p.SnapshotID = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AllPulls returns the latest pulls of every person (for the admin's export
// cost: sizes and times only).
func (s *Store) AllPulls(ctx context.Context, limit int) ([]Pull, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, app, trigger, started_at, finished_at, state, reason, bytes, records, dropped, truncated, date_min, date_max, schema, snapshot_id,
		wait_ms, read_ms, stored_bytes, heap_bytes, mode FROM pulls ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Pull{}
	for rows.Next() {
		var p Pull
		var tr int
		var snap sql.NullInt64
		if err := rows.Scan(&p.ID, &p.UserID, &p.App, &p.Trigger, &p.StartedAt, &p.FinishedAt, &p.State, &p.Reason, &p.Bytes, &p.Records, &p.Dropped, &tr, &p.DateMin, &p.DateMax, &p.Schema, &snap,
			&p.WaitMs, &p.ReadMs, &p.StoredBytes, &p.HeapBytes, &p.Mode); err != nil {
			return nil, err
		}
		p.Truncated = tr == 1
		out = append(out, p)
	}
	return out, rows.Err()
}

// AbandonRunningPulls marks pulls left running by a stop as missing.
func (s *Store) AbandonRunningPulls(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE pulls SET state = 'missing', reason = 'stopped before it finished', finished_at = ? WHERE state = 'running'`, Now())
	return err
}

// ---- publishing ----

// Publish is the atomic step of a pull: the snapshot row, the source
// pointing at it, the new inventory, tombstones for records that are gone,
// and the pull's outcome, all in one transaction. still decides, inside the
// transaction, whether the grant is still valid; false rolls everything back.
type Publish struct {
	Pull     *Pull
	Snapshot *Snapshot
	IDs      []string
	// Known are the ids held in the retained snapshots (read from the
	// Parquet files). After a restore the inventory is as old as the
	// backup, so anything retained that this complete pull lacks is gone.
	Known []string
	// Unhide lifts the restore gate for this source once the pull is in.
	Unhide bool
}

// PublishResult reports what the publish changed.
type PublishResult struct {
	SnapshotID int64
	Added      []string // record ids not in the last complete pull
	Deleted    []string // record ids that disappeared (now tombstoned)
	Returned   int      // tombstoned ids seen again (tombstone lifted)
}

// ErrGrantGone is returned when the grant was switched off during the pull.
var ErrGrantGone = errGrantGone{}

type errGrantGone struct{}

func (errGrantGone) Error() string { return "the link was switched off while the pull ran" }

// PublishSnapshot runs a Publish. still is called inside the transaction,
// after everything else is written and before the commit.
func (s *Store) PublishSnapshot(ctx context.Context, p Publish, still func() bool) (*PublishResult, error) {
	uid, app := p.Pull.UserID, p.Pull.App
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	now := Now()
	snap := p.Snapshot
	res, err := tx.ExecContext(ctx, `INSERT INTO snapshots (user_id, app, pull_id, day, dir, records, date_min, date_max, schema, published_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uid, app, p.Pull.ID, snap.Day, snap.Dir, snap.Records, snap.DateMin, snap.DateMax, snap.Schema, now)
	if err != nil {
		return nil, err
	}
	sid, _ := res.LastInsertId()
	out := &PublishResult{SnapshotID: sid}

	// deletions: what the last complete pull had and this one has not
	old := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT record_id FROM inventory WHERE user_id = ? AND app = ?`, uid, app)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		old[id] = true
	}
	rows.Close()
	for _, id := range p.Known {
		old[id] = true
	}
	now2 := map[string]bool{}
	for _, id := range p.IDs {
		now2[id] = true
	}
	for id := range old {
		if !now2[id] {
			out.Deleted = append(out.Deleted, id)
		}
	}
	sort.Strings(out.Deleted)
	for _, id := range p.IDs {
		if !old[id] {
			out.Added = append(out.Added, id)
		}
	}
	sort.Strings(out.Added)
	if _, err := tx.ExecContext(ctx, `INSERT INTO changes (user_id, app, pull_id, day, added, deleted, total, added_ids, deleted_ids, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		uid, app, p.Pull.ID, snap.Day, len(out.Added), len(out.Deleted), len(p.IDs), jsonList(capList(out.Added, changeIDs)), jsonList(capList(out.Deleted, changeIDs)), now); err != nil {
		return nil, err
	}
	for _, id := range out.Deleted {
		if _, err := tx.ExecContext(ctx, `INSERT INTO tombstones (user_id, app, record_id, deleted_at, reason) VALUES (?, ?, ?, ?, 'deleted') ON CONFLICT(user_id, app, record_id) DO NOTHING`, uid, app, id, now); err != nil {
			return nil, err
		}
	}
	// a tombstoned id that is back (the app restored it) exists again
	if len(p.IDs) > 0 {
		r, err := tx.ExecContext(ctx, `DELETE FROM tombstones WHERE user_id = ? AND app = ? AND record_id IN (SELECT value FROM json_each(?))`, uid, app, jsonList(p.IDs))
		if err != nil {
			return nil, err
		}
		n, _ := r.RowsAffected()
		out.Returned = int(n)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM inventory WHERE user_id = ? AND app = ?`, uid, app); err != nil {
		return nil, err
	}
	for _, id := range p.IDs {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO inventory (user_id, app, record_id) VALUES (?, ?, ?)`, uid, app, id); err != nil {
			return nil, err
		}
	}
	upd := `UPDATE sources SET state = 'complete', detail = '', snapshot_id = ?, last_pull_at = ?, last_complete_at = ?`
	if p.Unhide {
		upd += `, hidden = 0, hidden_reason = ''`
	}
	if _, err := tx.ExecContext(ctx, upd+` WHERE user_id = ? AND app = ?`, sid, now, now, uid, app); err != nil {
		return nil, err
	}
	p.Pull.State, p.Pull.SnapshotID = StateComplete, &sid
	if _, err := tx.ExecContext(ctx, `UPDATE pulls SET finished_at = ?, state = ?, reason = ?, bytes = ?, records = ?, dropped = ?, truncated = 0, date_min = ?, date_max = ?, schema = ?, snapshot_id = ?,
		wait_ms = ?, read_ms = ?, stored_bytes = ?, heap_bytes = ?, mode = ? WHERE id = ? AND user_id = ?`,
		now, p.Pull.State, p.Pull.Reason, p.Pull.Bytes, p.Pull.Records, p.Pull.Dropped, p.Pull.DateMin, p.Pull.DateMax, p.Pull.Schema, sid,
		p.Pull.WaitMs, p.Pull.ReadMs, p.Pull.StoredBytes, p.Pull.HeapBytes, modeOr(p.Pull.Mode), p.Pull.ID, uid); err != nil {
		return nil, err
	}
	if still != nil && !still() {
		return nil, ErrGrantGone
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// changeIDs is how many ids a change list keeps per direction.
const changeIDs = 200

func capList(v []string, n int) []string {
	if v == nil {
		return []string{}
	}
	if len(v) > n {
		return v[:n]
	}
	return v
}

func jsonList(v []string) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// ---- snapshots ----

const snapCols = `id, user_id, app, pull_id, day, dir, records, date_min, date_max, schema, published_at, compacted_at`

func scanSnaps(rows *sql.Rows) ([]Snapshot, error) {
	defer rows.Close()
	out := []Snapshot{}
	for rows.Next() {
		var x Snapshot
		if err := rows.Scan(&x.ID, &x.UserID, &x.App, &x.PullID, &x.Day, &x.Dir, &x.Records, &x.DateMin, &x.DateMax, &x.Schema, &x.PublishedAt, &x.CompactedAt); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// GetSnapshot returns one of a person's snapshots.
func (s *Store) GetSnapshot(ctx context.Context, uid, id int64) (*Snapshot, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+snapCols+` FROM snapshots WHERE user_id = ? AND id = ?`, uid, id)
	if err != nil {
		return nil, err
	}
	list, err := scanSnaps(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// ListSnapshots returns a person's snapshots of an app ("" = every app).
func (s *Store) ListSnapshots(ctx context.Context, uid int64, app string) ([]Snapshot, error) {
	q, args := `SELECT `+snapCols+` FROM snapshots WHERE user_id = ?`, []any{uid}
	if app != "" {
		q += ` AND app = ?`
		args = append(args, app)
	}
	rows, err := s.DB.QueryContext(ctx, q+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	return scanSnaps(rows)
}

// AllSnapshots lists every snapshot on the box (the janitor's orphan sweep).
func (s *Store) AllSnapshots(ctx context.Context) ([]Snapshot, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+snapCols+` FROM snapshots ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return scanSnaps(rows)
}

// DeleteSnapshotRow forgets one snapshot (its folder is the caller's).
func (s *Store) DeleteSnapshotRow(ctx context.Context, uid, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM snapshots WHERE user_id = ? AND id = ?`, uid, id)
	return err
}

// MarkCompacted records that a snapshot no longer holds tombstoned records.
func (s *Store) MarkCompacted(ctx context.Context, uid, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE snapshots SET compacted_at = ? WHERE user_id = ? AND id = ?`, Now(), uid, id)
	return err
}

// ---- tombstones ----

// Tombstones returns the tombstoned record ids of one app for a person.
func (s *Store) Tombstones(ctx context.Context, uid int64, app string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT record_id FROM tombstones WHERE user_id = ? AND app = ? ORDER BY record_id`, uid, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// PendingCompaction lists the people and apps with tombstones not yet
// removed from the Parquet files.
func (s *Store) PendingCompaction(ctx context.Context) (map[int64][]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT user_id, app FROM tombstones WHERE compacted_at = ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var uid int64
		var app string
		if err := rows.Scan(&uid, &app); err != nil {
			return nil, err
		}
		out[uid] = append(out[uid], app)
	}
	return out, rows.Err()
}

// MarkTombstonesCompacted records that the files no longer hold them.
func (s *Store) MarkTombstonesCompacted(ctx context.Context, uid int64, app string, ids []string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE tombstones SET compacted_at = ? WHERE user_id = ? AND app = ? AND record_id IN (SELECT value FROM json_each(?))`, Now(), uid, app, jsonList(ids))
	return err
}

// ---- clean-up when a link is switched off ----

// ForgetApp deletes everything Insights holds of one app for one person:
// snapshots, inventory, tombstones (the Parquet folders are the caller's).
// Decisions stay: they hold only ids and are the person's own work.
func (s *Store) ForgetApp(ctx context.Context, uid int64, app string) ([]Snapshot, error) {
	snaps, err := s.ListSnapshots(ctx, uid, app)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`DELETE FROM snapshots WHERE user_id = ? AND app = ?`,
		`DELETE FROM inventory WHERE user_id = ? AND app = ?`,
		`DELETE FROM tombstones WHERE user_id = ? AND app = ?`,
		`DELETE FROM inspections WHERE user_id = ? AND app = ?`,
		`DELETE FROM changes WHERE user_id = ? AND app = ?`,
		`UPDATE sources SET snapshot_id = NULL, state = 'revoked', detail = 'switched off in Pocket Core', last_complete_at = '' WHERE user_id = ? AND app = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, uid, app); err != nil {
			return nil, err
		}
	}
	return snaps, tx.Commit()
}

// ---- decisions ----

// PairKey is the stored key of a pair of records, order-independent.
func PairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

// Decisions returns a person's answers keyed by pair.
func (s *Store) Decisions(ctx context.Context, uid int64) (map[string]Decision, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT pair, outcome, decided_at FROM decisions WHERE user_id = ?`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Decision{}
	for rows.Next() {
		var d Decision
		if err := rows.Scan(&d.Pair, &d.Outcome, &d.DecidedAt); err != nil {
			return nil, err
		}
		out[d.Pair] = d
	}
	return out, rows.Err()
}

// SetDecision stores (or, with outcome "", removes) an answer.
func (s *Store) SetDecision(ctx context.Context, uid int64, pair, outcome string) error {
	if outcome == "" {
		_, err := s.DB.ExecContext(ctx, `DELETE FROM decisions WHERE user_id = ? AND pair = ?`, uid, pair)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO decisions (user_id, pair, outcome, decided_at) VALUES (?, ?, ?, ?) ON CONFLICT(user_id, pair) DO UPDATE SET outcome = excluded.outcome, decided_at = excluded.decided_at`, uid, pair, outcome, Now())
	return err
}

// ---- inspections ----

// SaveInspection keeps the last "what crossed the link" report of an app.
func (s *Store) SaveInspection(ctx context.Context, uid int64, app string, pullID int64, verdict string, report any) error {
	b, _ := json.Marshal(report)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO inspections (user_id, app, pull_id, at, verdict, report) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(user_id, app) DO UPDATE SET pull_id = excluded.pull_id, at = excluded.at, verdict = excluded.verdict, report = excluded.report`, uid, app, pullID, Now(), verdict, string(b))
	return err
}

// Inspection returns the last report of an app (raw JSON).
func (s *Store) Inspection(ctx context.Context, uid int64, app string) (verdict, at string, report json.RawMessage, err error) {
	var r string
	err = s.DB.QueryRowContext(ctx, `SELECT verdict, at, report FROM inspections WHERE user_id = ? AND app = ?`, uid, app).Scan(&verdict, &at, &r)
	return verdict, at, json.RawMessage(r), notFound(err)
}

// ---- notices ----

// AddNotice stores a notice for the person.
func (s *Store) AddNotice(ctx context.Context, uid int64, app, kind, text string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO notices (user_id, app, kind, text, created_at) VALUES (?, ?, ?, ?, ?)`, uid, app, kind, strings.TrimSpace(text), Now())
	return err
}

// ListNotices returns a person's latest notices.
func (s *Store) ListNotices(ctx context.Context, uid int64, limit int) ([]Notice, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, app, kind, text, created_at, read_at FROM notices WHERE user_id = ? ORDER BY id DESC LIMIT ?`, uid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Notice{}
	for rows.Next() {
		var n Notice
		var read string
		if err := rows.Scan(&n.ID, &n.App, &n.Kind, &n.Text, &n.CreatedAt, &read); err != nil {
			return nil, err
		}
		n.Read = read != ""
		out = append(out, n)
	}
	return out, rows.Err()
}

// ReadNotices marks every notice of a person as read.
func (s *Store) ReadNotices(ctx context.Context, uid int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE notices SET read_at = ? WHERE user_id = ? AND read_at = ''`, Now(), uid)
	return err
}

// ---- heartbeat (restore detection) ----

// Heartbeat returns the last heartbeat written ("" = never).
func (s *Store) Heartbeat(ctx context.Context) string {
	var v string
	_ = s.DB.QueryRowContext(ctx, `SELECT value FROM cache WHERE key = 'heartbeat'`).Scan(&v)
	return v
}

// Beat writes the heartbeat.
func (s *Store) Beat(ctx context.Context) error { return s.CachePut(ctx, "heartbeat", Now()) }

func modeOr(m string) string {
	if m == "" {
		return "export"
	}
	return m
}
