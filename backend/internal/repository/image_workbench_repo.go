package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
)

type imageWorkbenchRepository struct{ db *sql.DB }

func NewImageWorkbenchRepository(db *sql.DB) service.ImageWorkbenchRepository {
	return &imageWorkbenchRepository{db: db}
}

const workbenchJobColumns = `id,api_key_id,input,status,deleting,created_at,updated_at`
const workbenchAssetColumns = `id,filename,mime_type,size,width,height,draft,storage_backend,object_key,deleting`

func scanWorkbenchJob(row interface{ Scan(...any) error }) (service.WorkbenchJob, error) {
	j := service.WorkbenchJob{Items: []service.WorkbenchItem{}, Assets: []service.WorkbenchAsset{}}
	var raw []byte
	err := row.Scan(&j.ID, &j.APIKeyID, &raw, &j.Status, &j.Deleting, &j.CreatedAt, &j.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return j, service.ErrWorkbenchNotFound
	}
	if err != nil {
		return j, err
	}
	err = json.Unmarshal(raw, &j.Input)
	return j, err
}
func scanWorkbenchAsset(row interface{ Scan(...any) error }) (service.WorkbenchAsset, error) {
	var a service.WorkbenchAsset
	err := row.Scan(&a.ID, &a.Filename, &a.MimeType, &a.Size, &a.Width, &a.Height, &a.Draft, &a.StorageBackend, &a.ObjectKey, &a.Deleting)
	if errors.Is(err, sql.ErrNoRows) {
		err = service.ErrWorkbenchNotFound
	}
	return a, err
}
func workbenchUserLock(ctx context.Context, tx *sql.Tx, uid int64) error {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, uid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrWorkbenchNotFound
	}
	return err
}
func workbenchUsage(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, uid int64) (service.WorkbenchUsage, error) {
	var u service.WorkbenchUsage
	err := q.QueryRowContext(ctx, `SELECT COALESCE((SELECT SUM(size+metadata_bytes) FROM image_workbench_assets WHERE user_id=$1),0)+COALESCE((SELECT SUM(metadata_bytes) FROM image_workbench_jobs WHERE user_id=$1),0),COALESCE((SELECT SUM(reserved_bytes) FROM image_workbench_jobs WHERE user_id=$1),0),COALESCE((SELECT storage_bytes FROM image_workbench_quotas WHERE user_id=$1),100000000)`, uid).Scan(&u.UsedBytes, &u.ReservedBytes, &u.StorageBytes)
	return u, err
}
func (r *imageWorkbenchRepository) Usage(ctx context.Context, uid int64) (service.WorkbenchUsage, error) {
	return workbenchUsage(ctx, r.db, uid)
}

func (r *imageWorkbenchRepository) List(ctx context.Context, uid int64, page int) ([]service.WorkbenchJob, error) {
	// 一页只读一次快照，返回结果及其公开元数据。复用参数时再取参考图详情。
	rows, err := r.db.QueryContext(ctx, `SELECT `+workbenchJobColumns+`,
		COALESCE((SELECT json_agg(i ORDER BY position) FROM image_workbench_items i WHERE i.job_id=j.id),'[]'),
		COALESCE((SELECT json_agg(json_build_object('id',a.id,'filename',a.filename,'mime_type',a.mime_type,
			'size',a.size,'width',a.width,'height',a.height,'draft',a.draft,'deleting',a.deleting))
			FROM image_workbench_items i JOIN image_workbench_assets a ON a.id=i.asset_id
			WHERE i.job_id=j.id AND a.user_id=j.user_id),'[]')
		FROM image_workbench_jobs j WHERE user_id=$1 ORDER BY created_at DESC,id LIMIT 30 OFFSET $2`, uid, (page-1)*30)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	jobs := []service.WorkbenchJob{}
	for rows.Next() {
		var j service.WorkbenchJob
		var input, items, assets []byte
		if err := rows.Scan(&j.ID, &j.APIKeyID, &input, &j.Status, &j.Deleting, &j.CreatedAt, &j.UpdatedAt, &items, &assets); err != nil {
			return nil, err
		}
		if err := errors.Join(json.Unmarshal(input, &j.Input), json.Unmarshal(items, &j.Items), json.Unmarshal(assets, &j.Assets)); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}
func (r *imageWorkbenchRepository) Get(ctx context.Context, uid int64, id string) (service.WorkbenchJob, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return service.WorkbenchJob{}, err
	}
	defer func() { _ = tx.Rollback() }()
	j, err := scanWorkbenchJob(tx.QueryRowContext(ctx, `SELECT `+workbenchJobColumns+` FROM image_workbench_jobs WHERE id=$1 AND user_id=$2`, id, uid))
	if err != nil {
		return j, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT position,status,asset_id,error,duration_ms FROM image_workbench_items WHERE job_id=$1 ORDER BY position`, id)
	if err != nil {
		return j, err
	}
	for rows.Next() {
		var item service.WorkbenchItem
		if err = rows.Scan(&item.Position, &item.Status, &item.AssetID, &item.Error, &item.DurationMS); err != nil {
			_ = rows.Close()
			return j, err
		}
		j.Items = append(j.Items, item)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return j, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets WHERE user_id=$1 AND id IN (SELECT asset_id FROM image_workbench_items WHERE job_id=$2 UNION SELECT asset_id FROM image_workbench_references WHERE job_id=$2) ORDER BY created_at,id`, uid, id)
	if err != nil {
		return j, err
	}
	for rows.Next() {
		a, err := scanWorkbenchAsset(rows)
		if err != nil {
			_ = rows.Close()
			return j, err
		}
		j.Assets = append(j.Assets, a)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return j, err
	}
	return j, tx.Commit()
}
func (r *imageWorkbenchRepository) Drafts(ctx context.Context, uid int64) ([]service.WorkbenchAsset, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets WHERE user_id=$1 AND draft ORDER BY created_at,id`, uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	assets := []service.WorkbenchAsset{}
	for rows.Next() {
		a, err := scanWorkbenchAsset(rows)
		if err != nil {
			return nil, err
		}
		assets = append(assets, a)
	}
	return assets, rows.Err()
}
func (r *imageWorkbenchRepository) Asset(ctx context.Context, uid int64, id string) (service.WorkbenchAsset, error) {
	return scanWorkbenchAsset(r.db.QueryRowContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets WHERE id=$1 AND user_id=$2`, id, uid))
}

func workbenchAssetMetadataBytes(a service.WorkbenchAsset) int64 {
	raw, _ := json.Marshal(a)
	return int64(len(raw))
}

func updateWorkbenchAssetDraft(ctx context.Context, tx *sql.Tx, uid int64, id string, draft bool) error {
	a, err := scanWorkbenchAsset(tx.QueryRowContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, uid))
	if err != nil {
		return err
	}
	a.Draft = draft
	_, err = tx.ExecContext(ctx, `UPDATE image_workbench_assets SET draft=$3,metadata_bytes=$4 WHERE id=$1 AND user_id=$2`, id, uid, draft, workbenchAssetMetadataBytes(a))
	return err
}

func insertWorkbenchAsset(ctx context.Context, tx *sql.Tx, uid int64, a service.WorkbenchAsset) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO image_workbench_assets(id,user_id,filename,mime_type,size,width,height,draft,storage_backend,object_key,metadata_bytes) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, a.ID, uid, a.Filename, a.MimeType, a.Size, a.Width, a.Height, a.Draft, workbenchStorageBackend(a), a.ObjectKey, workbenchAssetMetadataBytes(a))
	return err
}
func (r *imageWorkbenchRepository) AddAsset(ctx context.Context, uid int64, a service.WorkbenchAsset, write func() error) error {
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
	if u.UsedBytes+u.ReservedBytes+a.Size+workbenchAssetMetadataBytes(a) > u.StorageBytes {
		return service.ErrWorkbenchQuota
	}
	if err = insertWorkbenchAsset(ctx, tx, uid, a); err != nil {
		return err
	}
	if err = write(); err != nil {
		return err
	}
	return tx.Commit()
}
func (r *imageWorkbenchRepository) DeleteAsset(ctx context.Context, uid int64, id string, remove func(service.WorkbenchAsset) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return err
	}
	a, err := scanWorkbenchAsset(tx.QueryRowContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets WHERE id=$1 AND user_id=$2`, id, uid))
	if err != nil {
		return err
	}
	if !a.Draft {
		return service.ErrWorkbenchBusy
	}
	// 未确认意图已提交时绝不删除对象。失败的草稿保留在列表，可显式重试。
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_assets SET deleting=true WHERE id=$1 AND user_id=$2`, id, uid); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = remove(a); err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `DELETE FROM image_workbench_assets WHERE id=$1 AND user_id=$2 AND draft AND deleting`, id, uid)
	return err
}

func (r *imageWorkbenchRepository) Create(ctx context.Context, uid int64, in service.WorkbenchInput) (service.WorkbenchJob, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.WorkbenchJob{}, false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return service.WorkbenchJob{}, false, err
	}
	previous, err := scanWorkbenchJob(tx.QueryRowContext(ctx, `SELECT `+workbenchJobColumns+` FROM image_workbench_jobs WHERE user_id=$1 AND request_id=$2`, uid, in.RequestID))
	if err == nil {
		a, marshalErr := json.Marshal(previous.Input)
		if marshalErr != nil {
			return previous, false, marshalErr
		}
		b, marshalErr := json.Marshal(in)
		if marshalErr != nil {
			return previous, false, marshalErr
		}
		if string(a) != string(b) {
			return previous, false, service.ErrWorkbenchConflict
		}
		return previous, true, tx.Commit()
	}
	if !errors.Is(err, service.ErrWorkbenchNotFound) {
		return previous, false, err
	}
	var busy bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM image_workbench_jobs WHERE user_id=$1 AND status='running')`, uid).Scan(&busy); err != nil {
		return previous, false, err
	}
	if busy {
		return previous, false, service.ErrWorkbenchBusy
	}
	var owned bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM api_keys WHERE id=$1 AND user_id=$2 AND status='active' AND deleted_at IS NULL)`, in.APIKeyID, uid).Scan(&owned); err != nil {
		return previous, false, err
	}
	if !owned {
		return previous, false, service.ErrWorkbenchNotFound
	}
	u, err := workbenchUsage(ctx, tx, uid)
	if err != nil {
		return previous, false, err
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return previous, false, err
	}
	reserve := int64(in.Count) * service.WorkbenchItemReservation
	if u.UsedBytes+u.ReservedBytes+reserve+int64(len(raw)) > u.StorageBytes {
		return previous, false, service.ErrWorkbenchQuota
	}
	id := uuid.NewString()
	j, err := scanWorkbenchJob(tx.QueryRowContext(ctx, `INSERT INTO image_workbench_jobs(id,user_id,request_id,api_key_id,input,status,reserved_bytes,metadata_bytes) VALUES($1,$2,$3,$4,$5,'running',$6,$7) RETURNING `+workbenchJobColumns, id, uid, in.RequestID, in.APIKeyID, raw, reserve, len(raw)))
	if err != nil {
		return j, false, err
	}
	for i := 0; i < in.Count; i++ {
		if _, err = tx.ExecContext(ctx, `INSERT INTO image_workbench_items(job_id,position,status) VALUES($1,$2,'pending')`, id, i); err != nil {
			return j, false, err
		}
		j.Items = append(j.Items, service.WorkbenchItem{Position: i, Status: "pending"})
	}
	for i, aid := range in.ReferenceIDs {
		a, err := scanWorkbenchAsset(tx.QueryRowContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets WHERE id=$1 AND user_id=$2 AND NOT deleting`, aid, uid))
		if err != nil {
			return j, false, err
		}
		var deleting bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM image_workbench_jobs j WHERE j.deleting AND j.id IN (SELECT job_id FROM image_workbench_items WHERE asset_id=$1 UNION SELECT job_id FROM image_workbench_references WHERE asset_id=$1))`, aid).Scan(&deleting); err != nil {
			return j, false, err
		}
		if deleting {
			return j, false, service.ErrWorkbenchBusy
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO image_workbench_references(job_id,asset_id,position) VALUES($1,$2,$3)`, id, aid, i); err != nil {
			return j, false, err
		}
		if err = updateWorkbenchAssetDraft(ctx, tx, uid, aid, false); err != nil {
			return j, false, err
		}
		a.Draft = false
		j.Assets = append(j.Assets, a)
	}
	// 引用转为非草稿时，其逻辑元数据长度也可能增加。
	if len(in.ReferenceIDs) > 0 {
		after, err := workbenchUsage(ctx, tx, uid)
		if err != nil {
			return j, false, err
		}
		if after.UsedBytes+after.ReservedBytes > after.StorageBytes {
			return j, false, service.ErrWorkbenchQuota
		}
	}
	return j, false, tx.Commit()
}

func (r *imageWorkbenchRepository) SaveItem(ctx context.Context, uid int64, id string, item service.WorkbenchItem, asset *service.WorkbenchAsset, write func() error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return err
	}
	var status string
	var reserved int64
	if err = tx.QueryRowContext(ctx, `SELECT status,reserved_bytes FROM image_workbench_jobs WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, uid).Scan(&status, &reserved); err != nil {
		return err
	}
	if status != "running" || reserved < service.WorkbenchItemReservation {
		return service.ErrWorkbenchBusy
	}
	var pending string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM image_workbench_items WHERE job_id=$1 AND position=$2`, id, item.Position).Scan(&pending); err != nil {
		return err
	}
	if pending != "pending" {
		return service.ErrWorkbenchConflict
	}
	if asset != nil {
		if asset.Size+workbenchAssetMetadataBytes(*asset) > service.WorkbenchItemReservation {
			return service.ErrWorkbenchQuota
		}
		if err = insertWorkbenchAsset(ctx, tx, uid, *asset); err != nil {
			return err
		}
		if err = write(); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_items SET status=$3,asset_id=$4,error=$5,duration_ms=$6 WHERE job_id=$1 AND position=$2`, id, item.Position, item.Status, item.AssetID, item.Error, item.DurationMS); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_jobs SET reserved_bytes=reserved_bytes-$2,updated_at=NOW() WHERE id=$1`, id, service.WorkbenchItemReservation); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *imageWorkbenchRepository) Finish(ctx context.Context, uid int64, id, status string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return err
	}
	var current string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM image_workbench_jobs WHERE id=$1 AND user_id=$2 FOR UPDATE`, id, uid).Scan(&current); errors.Is(err, sql.ErrNoRows) {
		return service.ErrWorkbenchNotFound
	} else if err != nil {
		return err
	}
	if current != "running" {
		return nil
	}
	pendingStatus := "failed"
	if status == "cancelled" || status == "interrupted" {
		pendingStatus = status
	}
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_items SET status=$2,error=CASE WHEN error='' THEN '生成未完成，请查看任务状态；不会自动重复调用模型' ELSE error END WHERE job_id=$1 AND status='pending'`, id, pendingStatus); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_jobs SET status=$3,reserved_bytes=0,updated_at=NOW() WHERE id=$1 AND user_id=$2 AND status='running'`, id, uid, status); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *imageWorkbenchRepository) Interrupt(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_items SET status='interrupted',error='服务重启中断了生成；未自动重试，上游可能已经计费' WHERE status='pending' AND job_id IN (SELECT id FROM image_workbench_jobs WHERE status='running')`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_jobs SET status='interrupted',reserved_bytes=0,updated_at=NOW() WHERE status='running'`); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *imageWorkbenchRepository) Delete(ctx context.Context, uid int64, id string, remove func(service.WorkbenchAsset) error) error {
	// 先持久化删除标记；文件清理失败时保留记录及配额，允许明确重试。
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		_ = tx.Rollback()
		return err
	}
	j, err := scanWorkbenchJob(tx.QueryRowContext(ctx, `SELECT `+workbenchJobColumns+` FROM image_workbench_jobs WHERE id=$1 AND user_id=$2`, id, uid))
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	if j.Status == "running" {
		_ = tx.Rollback()
		return service.ErrWorkbenchBusy
	}
	if _, err = tx.ExecContext(ctx, `UPDATE image_workbench_jobs SET deleting=TRUE WHERE id=$1`, id); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	tx, err = r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = workbenchUserLock(ctx, tx, uid); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+workbenchAssetColumns+` FROM image_workbench_assets a WHERE a.user_id=$1 AND NOT a.draft AND a.id IN (SELECT asset_id FROM image_workbench_items WHERE job_id=$2 UNION SELECT asset_id FROM image_workbench_references WHERE job_id=$2) AND NOT EXISTS(SELECT 1 FROM image_workbench_references r WHERE r.asset_id=a.id AND r.job_id<>$2) AND NOT EXISTS(SELECT 1 FROM image_workbench_items i WHERE i.asset_id=a.id AND i.job_id<>$2)`, uid, id)
	if err != nil {
		return err
	}
	assets := []service.WorkbenchAsset{}
	for rows.Next() {
		a, err := scanWorkbenchAsset(rows)
		if err != nil {
			_ = rows.Close()
			return err
		}
		assets = append(assets, a)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return err
	}
	for _, a := range assets {
		if err = remove(a); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM image_workbench_jobs WHERE id=$1 AND user_id=$2`, id, uid); err != nil {
		return err
	}
	for _, a := range assets {
		if _, err = tx.ExecContext(ctx, `DELETE FROM image_workbench_assets WHERE id=$1`, a.ID); err != nil {
			return err
		}
	}
	rows, err = tx.QueryContext(ctx, `SELECT a.id FROM image_workbench_assets a WHERE a.user_id=$1 AND NOT a.draft AND NOT EXISTS(SELECT 1 FROM image_workbench_items WHERE asset_id=a.id) AND NOT EXISTS(SELECT 1 FROM image_workbench_references WHERE asset_id=a.id)`, uid)
	if err != nil {
		return err
	}
	var draftIDs []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		draftIDs = append(draftIDs, id)
	}
	err = errors.Join(rows.Err(), rows.Close())
	if err != nil {
		return err
	}
	for _, assetID := range draftIDs {
		if err = updateWorkbenchAssetDraft(ctx, tx, uid, assetID, true); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func workbenchStorageBackend(a service.WorkbenchAsset) string {
	if a.StorageBackend == "" {
		return "local"
	}
	return a.StorageBackend
}
