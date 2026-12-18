package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// DeleteResult 仅解除指定结果的关联。其他任务仍使用的图片继续占用空间。
func (r *imageWorkbenchRepository) DeleteResult(ctx context.Context, uid int64, jobID, assetID string, remove func(service.WorkbenchAsset) error) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return false, err
	}
	job, err := scanWorkbenchJob(tx.QueryRowContext(ctx, `SELECT `+workbenchJobColumns+` FROM image_workbench_jobs WHERE user_id=$1 AND id=$2`, uid, jobID))
	if err != nil {
		return false, err
	}
	if job.Status == "running" || job.Deleting {
		return false, service.ErrWorkbenchBusy
	}
	a, err := scanWorkbenchAsset(tx.QueryRowContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets
		WHERE user_id=$1 AND id=$2 AND EXISTS (SELECT 1 FROM image_workbench_items WHERE job_id=$3 AND asset_id=$2)`, uid, assetID, jobID))
	if err != nil {
		return false, err
	}
	var shared bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM image_workbench_references WHERE asset_id=$1)
		OR EXISTS(SELECT 1 FROM image_workbench_items WHERE asset_id=$1 AND job_id<>$2)`, assetID, jobID).Scan(&shared)
	if err != nil {
		return false, err
	}
	const detach = `DELETE FROM image_workbench_items WHERE job_id=$1 AND asset_id=$2`
	if shared {
		if _, err = tx.ExecContext(ctx, detach, jobID, assetID); err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	// 先持久化删除意图，阻止新引用。对象删除失败时保留结果和计量供重试。
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_assets SET deleting=true WHERE user_id=$1 AND id=$2`, uid, assetID); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	if err = remove(a); err != nil {
		return false, err
	}
	cleanup, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = cleanup.Rollback() }()
	if err = workbenchUserLock(ctx, cleanup, uid); err != nil {
		return false, err
	}
	if _, err = cleanup.ExecContext(ctx, detach, jobID, assetID); err != nil {
		return false, err
	}
	if _, err = cleanup.ExecContext(ctx, `DELETE FROM image_workbench_assets WHERE user_id=$1 AND id=$2 AND deleting`, uid, assetID); err != nil {
		return false, err
	}
	return false, cleanup.Commit()
}

func (r *imageWorkbenchRepository) AdminImageOwner(ctx context.Context, id string) (int64, error) {
	var uid int64
	err := r.db.QueryRowContext(ctx, `SELECT a.user_id FROM image_workbench_assets a JOIN users u ON u.id=a.user_id
		WHERE a.id=$1 AND NOT a.deleting AND u.deleted_at IS NULL`, id).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrWorkbenchNotFound
	}
	return uid, err
}

func (r *imageWorkbenchRepository) AdminImages(ctx context.Context, uid int64, kind string, cursor *service.WorkbenchImageCursor) ([]service.WorkbenchAdminImage, error) {
	var before, beforeID any
	if cursor != nil {
		before, beforeID = cursor.CreatedAt, cursor.ID
	}
	rows, err := r.db.QueryContext(ctx, `SELECT * FROM (
		SELECT a.id,a.filename,a.mime_type,a.size,a.width,a.height,a.draft,a.user_id,u.email,a.created_at,
			EXISTS(SELECT 1 FROM image_workbench_items i WHERE i.asset_id=a.id) AS generated,
			a.draft OR EXISTS(SELECT 1 FROM image_workbench_references r WHERE r.asset_id=a.id) AS reference
		FROM image_workbench_assets a JOIN users u ON u.id=a.user_id AND u.deleted_at IS NULL
		WHERE NOT a.deleting AND ($1::bigint=0 OR a.user_id=$1)
			AND ($3::timestamptz IS NULL OR (a.created_at,a.id) < ($3::timestamptz,$4::uuid))
	) images WHERE $2='' OR ($2='generated' AND generated) OR ($2='reference' AND reference)
	ORDER BY created_at DESC,id DESC LIMIT 30`, uid, kind, before, beforeID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	images := []service.WorkbenchAdminImage{}
	for rows.Next() {
		var a service.WorkbenchAdminImage
		if err = rows.Scan(&a.ID, &a.Filename, &a.MimeType, &a.Size, &a.Width, &a.Height, &a.Draft, &a.UserID, &a.Email, &a.CreatedAt, &a.Generated, &a.Reference); err != nil {
			return nil, err
		}
		images = append(images, a)
	}
	return images, rows.Err()
}
