package wide

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// writeMany is Write for thousands of rows: the same table, filled with
// one INSERT per batch of rows instead of one per row (Write's row-by-row
// inserts take over a second for a few thousand days).
func writeMany(ctx context.Context, conn *sql.Conn, name string, cols []Col, rows [][]any) error {
	if err := Write(ctx, conn, name, cols, nil); err != nil {
		return err
	}
	const batch = 250
	one := "(" + strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ") + ")"
	for i := 0; i < len(rows); i += batch {
		j := min(i+batch, len(rows))
		marks := make([]string, 0, j-i)
		args := make([]any, 0, (j-i)*len(cols))
		for _, r := range rows[i:j] {
			if len(r) != len(cols) {
				return fmt.Errorf("%s: a row has %d values for %d columns", name, len(r), len(cols))
			}
			marks = append(marks, one)
			args = append(args, r...)
		}
		if _, err := conn.ExecContext(ctx, `INSERT INTO `+name+` VALUES `+strings.Join(marks, ", "), args...); err != nil {
			return err
		}
	}
	return nil
}
