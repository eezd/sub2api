package service

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

const WorkbenchMaximumStorage int64 = 1 << 40

type WorkbenchNode struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Text    *string `json:"text,omitempty"`
	AssetID *string `json:"asset_id,omitempty"`
}
type WorkbenchCanvas struct {
	ID       string          `json:"id"`
	Revision int64           `json:"revision"`
	Name     string          `json:"name"`
	Nodes    []WorkbenchNode `json:"nodes"`
}
type WorkbenchCanvasInput struct {
	Revision int64           `json:"revision"`
	Name     string          `json:"name"`
	Nodes    []WorkbenchNode `json:"nodes"`
}
type WorkbenchKey struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type WorkbenchQuota struct {
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
	WorkbenchUsage
}
type WorkbenchQuotaList struct {
	Items []WorkbenchQuota `json:"items"`
	Total int64            `json:"total"`
}

type WorkbenchCanvasSummary struct {
	ID        string    `json:"id"`
	Revision  int64     `json:"revision"`
	Name      string    `json:"name"`
	UpdatedAt time.Time `json:"updated_at"`
}

type WorkbenchCanvasRepository interface {
	Canvases(context.Context, int64, int) ([]WorkbenchCanvasSummary, error)
	Canvas(context.Context, int64, string) (WorkbenchCanvas, error)
	SaveCanvas(context.Context, int64, string, WorkbenchCanvasInput) (WorkbenchCanvas, error)
	DeleteCanvas(context.Context, int64, string, int64) error
	WorkbenchKeys(context.Context, int64) ([]WorkbenchKey, error)
	CanvasQuotas(context.Context, int, string) (WorkbenchQuotaList, error)
	SetCanvasQuota(context.Context, int64, int64, int64) error
}

func ValidateWorkbenchCanvas(in *WorkbenchCanvasInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || !utf8.ValidString(in.Name) || strings.ContainsRune(in.Name, 0) || utf8.RuneCountInString(in.Name) > 100 || in.Nodes == nil || len(in.Nodes) > 500 {
		return infraerrors.BadRequest("CANVAS_INPUT", "画布名称或节点无效，名称最多100字，节点最多500个")
	}
	for _, n := range in.Nodes {
		for _, v := range []float64{n.X, n.Y, n.Width, n.Height} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return infraerrors.BadRequest("CANVAS_INPUT", "节点坐标无效")
			}
		}
		if n.Width <= 0 || n.Height <= 0 || (n.Text == nil) == (n.AssetID == nil) {
			return infraerrors.BadRequest("CANVAS_INPUT", "节点必须包含文本或图片之一且尺寸为正数")
		}
		if n.Text != nil && (!utf8.ValidString(*n.Text) || strings.ContainsRune(*n.Text, 0)) {
			return infraerrors.BadRequest("CANVAS_INPUT", "节点文本无效")
		}
		if n.AssetID != nil {
			id, err := uuid.Parse(*n.AssetID)
			if err != nil || id.String() != *n.AssetID {
				return infraerrors.BadRequest("CANVAS_INPUT", "图片标识无效")
			}
		}
	}
	return nil
}

// CanvasLogicalBytes is the canonical persisted public document size, including metadata.
func CanvasLogicalBytes(c WorkbenchCanvas) (int64, error) {
	b, err := json.Marshal(c)
	return int64(len(b)), err
}
func (s *ImageWorkbenchService) canvasRepo() WorkbenchCanvasRepository {
	return s.repo
}
func (s *ImageWorkbenchService) Canvases(ctx context.Context, uid int64, page int) ([]WorkbenchCanvasSummary, error) {
	return s.canvasRepo().Canvases(ctx, uid, page)
}
func (s *ImageWorkbenchService) CanvasLimits(ctx context.Context, uid int64) (map[string]int64, error) {
	v, err := s.repo.Usage(ctx, uid)
	if err != nil {
		return nil, err
	}
	return map[string]int64{"used_bytes": v.UsedBytes, "reserved_bytes": v.ReservedBytes, "storage_bytes": v.StorageBytes, "file_bytes": WorkbenchFileLimit, "request_bytes": WorkbenchRequestLimit, "item_reservation_bytes": WorkbenchItemReservation}, nil
}
func (s *ImageWorkbenchService) Canvas(ctx context.Context, uid int64, id string) (WorkbenchCanvas, error) {
	return s.canvasRepo().Canvas(ctx, uid, id)
}
func (s *ImageWorkbenchService) SaveCanvas(ctx context.Context, uid int64, id string, in WorkbenchCanvasInput) (WorkbenchCanvas, error) {
	if err := ValidateWorkbenchCanvas(&in); err != nil {
		return WorkbenchCanvas{}, err
	}
	if id != "" && in.Revision < 1 {
		return WorkbenchCanvas{}, ErrWorkbenchConflict
	}
	return s.canvasRepo().SaveCanvas(ctx, uid, id, in)
}
func (s *ImageWorkbenchService) DeleteCanvas(ctx context.Context, uid int64, id string, revision int64) error {
	return s.canvasRepo().DeleteCanvas(ctx, uid, id, revision)
}
func (s *ImageWorkbenchService) WorkbenchKeys(ctx context.Context, uid int64) ([]WorkbenchKey, error) {
	return s.canvasRepo().WorkbenchKeys(ctx, uid)
}
func (s *ImageWorkbenchService) CanvasQuotas(ctx context.Context, page int, search string) (WorkbenchQuotaList, error) {
	return s.canvasRepo().CanvasQuotas(ctx, page, search)
}
func (s *ImageWorkbenchService) SetCanvasQuota(ctx context.Context, actor, uid, limit int64) error {
	if limit < 0 || limit > WorkbenchMaximumStorage {
		return infraerrors.BadRequest("CANVAS_QUOTA", "容量必须为0至1TiB")
	}
	return s.canvasRepo().SetCanvasQuota(ctx, actor, uid, limit)
}
func (s *ImageWorkbenchService) AssetInfo(ctx context.Context, uid int64, id string) (WorkbenchAsset, error) {
	return s.repo.Asset(ctx, uid, id)
}
