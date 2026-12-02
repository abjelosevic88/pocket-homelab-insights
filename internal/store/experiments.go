package store

import "context"

// ---- self-experiments (plan 9.4) ----

// Experiment is a self-experiment the person set up (the same fields as
// wide.Experiment, which compares it).
type Experiment struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Change    string `json:"change"`
	Outcome   string `json:"outcome"`
	Mode      string `json:"mode"`
	Start     string `json:"start"`
	End       string `json:"end"`
	BaseStart string `json:"baseline_start"`
	BaseEnd   string `json:"baseline_end"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

const experimentCols = `id, name, change, outcome, mode, start_date, end_date, baseline_start, baseline_end, created_at, updated_at`

func scanExperiment(row interface{ Scan(...any) error }) (*Experiment, error) {
	var e Experiment
	if err := row.Scan(&e.ID, &e.Name, &e.Change, &e.Outcome, &e.Mode, &e.Start, &e.End, &e.BaseStart, &e.BaseEnd, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return nil, notFound(err)
	}
	return &e, nil
}

// Experiments lists a person's experiments, newest start first.
func (s *Store) Experiments(ctx context.Context, uid int64) ([]Experiment, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+experimentCols+` FROM experiments WHERE user_id = ? ORDER BY start_date DESC, id DESC`, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Experiment{}
	for rows.Next() {
		e, err := scanExperiment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// GetExperiment reads one of the person's experiments.
func (s *Store) GetExperiment(ctx context.Context, uid, id int64) (*Experiment, error) {
	return scanExperiment(s.DB.QueryRowContext(ctx, `SELECT `+experimentCols+` FROM experiments WHERE user_id = ? AND id = ?`, uid, id))
}

// CreateExperiment stores a new experiment.
func (s *Store) CreateExperiment(ctx context.Context, uid int64, e *Experiment) error {
	now := Now()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO experiments (user_id, name, change, outcome, mode, start_date, end_date, baseline_start, baseline_end, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, uid, e.Name, e.Change, e.Outcome, e.Mode, e.Start, e.End, e.BaseStart, e.BaseEnd, now, now)
	if err != nil {
		return err
	}
	e.ID, _ = res.LastInsertId()
	e.CreatedAt, e.UpdatedAt = now, now
	return nil
}

// SaveExperiment replaces an experiment's definition.
func (s *Store) SaveExperiment(ctx context.Context, uid int64, e *Experiment) error {
	e.UpdatedAt = Now()
	res, err := s.DB.ExecContext(ctx, `UPDATE experiments SET name = ?, change = ?, outcome = ?, mode = ?, start_date = ?, end_date = ?, baseline_start = ?, baseline_end = ?, updated_at = ?
WHERE user_id = ? AND id = ?`, e.Name, e.Change, e.Outcome, e.Mode, e.Start, e.End, e.BaseStart, e.BaseEnd, e.UpdatedAt, uid, e.ID)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteExperiment deletes one of the person's experiments.
func (s *Store) DeleteExperiment(ctx context.Context, uid, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM experiments WHERE user_id = ? AND id = ?`, uid, id)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ErrNotFound
	}
	return nil
}
