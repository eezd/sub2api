package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

func scanWorkbenchCanvas(row interface{ Scan(...any) error }) (service.WorkbenchCanvas, error) {
	var c service.WorkbenchCanvas
	var raw []byte
	err := row.Scan(&c.ID, &c.Revision, &c.Name, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return c, service.ErrWorkbenchNotFound
	}
	if err == nil {
		err = json.Unmarshal(raw, &c.Nodes)
	}
	return c, err
}
func (r *imageWorkbenchRepository) Canvas(ctx context.Context, uid int64, id string) (service.WorkbenchCanvas, error) {
	return scanWorkbenchCanvas(r.db.QueryRowContext(ctx, `SELECT id,revision,name,nodes FROM image_workbench_canvases WHERE user_id=$1 AND id=$2`, uid, id))
}
func (r *imageWorkbenchRepository) Canvases(ctx context.Context, uid int64, page int) ([]service.WorkbenchCanvasSummary, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,revision,name,updated_at FROM image_workbench_canvases WHERE user_id=$1 ORDER BY updated_at DESC,id LIMIT 30 OFFSET $2`, uid, (page-1)*30)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []service.WorkbenchCanvasSummary{}
	for rows.Next() {
		var c service.WorkbenchCanvasSummary
		err := rows.Scan(&c.ID, &c.Revision, &c.Name, &c.UpdatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (r *imageWorkbenchRepository) SaveCanvas(ctx context.Context, uid int64, id string, in service.WorkbenchCanvasInput) (service.WorkbenchCanvas, error) {
	var c service.WorkbenchCanvas
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return c, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return c, err
	}
	var oldBytes int64
	if id != "" {
		var revision int64
		err = tx.QueryRowContext(ctx, `SELECT revision,logical_bytes FROM image_workbench_canvases WHERE id=$1 AND user_id=$2`, id, uid).Scan(&revision, &oldBytes)
		if errors.Is(err, sql.ErrNoRows) {
			return c, service.ErrWorkbenchNotFound
		}
		if err != nil {
			return c, err
		}
		if revision != in.Revision {
			return c, service.ErrWorkbenchConflict
		}
		c.Revision = revision + 1
	} else {
		id = uuid.NewString()
		c.Revision = 1
	}
	c.ID = id
	c.Name = in.Name
	c.Nodes = in.Nodes
	for _, n := range c.Nodes {
		if n.AssetID != nil {
			var owned bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM image_workbench_assets a WHERE a.id=$1 AND a.user_id=$2 AND NOT a.deleting AND NOT EXISTS(SELECT 1 FROM image_workbench_jobs j WHERE j.deleting AND j.id IN (SELECT job_id FROM image_workbench_items WHERE asset_id=a.id UNION SELECT job_id FROM image_workbench_references WHERE asset_id=a.id)))`, *n.AssetID, uid).Scan(&owned)
			if err != nil {
				return c, err
			}
			if !owned {
				return c, service.ErrWorkbenchNotFound
			}
		}
	}
	size, err := service.CanvasLogicalBytes(c)
	if err != nil {
		return c, err
	}
	usage, err := workbenchUsage(ctx, tx, uid)
	if err != nil {
		return c, err
	}
	if size > oldBytes && usage.UsedBytes+usage.ReservedBytes+size-oldBytes > usage.StorageBytes {
		return c, service.ErrWorkbenchQuota
	}
	raw, err := json.Marshal(c.Nodes)
	if err != nil {
		return c, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO image_workbench_canvases(id,user_id,revision,name,nodes,logical_bytes) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(id) DO UPDATE SET revision=EXCLUDED.revision,name=EXCLUDED.name,nodes=EXCLUDED.nodes,logical_bytes=EXCLUDED.logical_bytes,updated_at=NOW()`, c.ID, uid, c.Revision, c.Name, raw, size)
	if err != nil {
		return c, err
	}
	return c, tx.Commit()
}
func (r *imageWorkbenchRepository) DeleteCanvas(ctx context.Context, uid int64, id string, revision int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM image_workbench_canvases WHERE id=$1 AND user_id=$2 AND revision=$3`, id, uid, revision)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var exists bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM image_workbench_canvases WHERE id=$1 AND user_id=$2)`, id, uid).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return service.ErrWorkbenchConflict
		}
		return service.ErrWorkbenchNotFound
	}
	return tx.Commit()
}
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
func (r *imageWorkbenchRepository) CanvasQuotas(ctx context.Context, page int, search string) (service.WorkbenchQuotaList, error) {
	out := service.WorkbenchQuotaList{Items: []service.WorkbenchQuota{}}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE deleted_at IS NULL AND (strpos(lower(email),lower($1))>0 OR $1='')`, search).Scan(&out.Total); err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT u.id,u.email,COALESCE((SELECT SUM(size+metadata_bytes) FROM image_workbench_assets WHERE user_id=u.id),0)+COALESCE((SELECT SUM(logical_bytes) FROM image_workbench_canvases WHERE user_id=u.id),0)+COALESCE((SELECT SUM(metadata_bytes) FROM image_workbench_jobs WHERE user_id=u.id),0),COALESCE((SELECT SUM(reserved_bytes) FROM image_workbench_jobs WHERE user_id=u.id),0),COALESCE(q.storage_bytes,$2) FROM users u LEFT JOIN image_workbench_quotas q ON q.user_id=u.id WHERE u.deleted_at IS NULL AND (strpos(lower(u.email),lower($1))>0 OR $1='') ORDER BY u.id LIMIT 20 OFFSET $3`, search, service.WorkbenchStorageLimit, (page-1)*20)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var q service.WorkbenchQuota
		if err = rows.Scan(&q.UserID, &q.Email, &q.UsedBytes, &q.ReservedBytes, &q.StorageBytes); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Items = append(out.Items, q)
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return out, err
	}
	return out, tx.Commit()
}
func (r *imageWorkbenchRepository) SetCanvasQuota(ctx context.Context, actor, uid, limit int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return err
	}
	u, err := workbenchUsage(ctx, tx, uid)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO image_workbench_quotas(user_id,storage_bytes) VALUES($1,$2) ON CONFLICT(user_id) DO UPDATE SET storage_bytes=EXCLUDED.storage_bytes,updated_at=NOW()`, uid, limit); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO image_workbench_quota_audits(actor_user_id,target_user_id,previous_storage_bytes,storage_bytes) VALUES($1,$2,$3,$4)`, actor, uid, u.StorageBytes, limit); err != nil {
		return err
	}
	return tx.Commit()
}
