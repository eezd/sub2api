package repository

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *imageWorkbenchRepository) WorkbenchKeys(ctx context.Context, uid int64) ([]service.WorkbenchKey, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,name FROM api_keys WHERE user_id=$1 AND status='active' AND deleted_at IS NULL AND (expires_at IS NULL OR expires_at>NOW()) ORDER BY id`, uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.WorkbenchKey{}
	for rows.Next() {
		var k service.WorkbenchKey
		if err = rows.Scan(&k.ID, &k.Name); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}
