package handler

import (
	"bytes"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ImageWorkbenchHandler struct {
	service *service.ImageWorkbenchService
}

func NewImageWorkbenchHandler(svc *service.ImageWorkbenchService) *ImageWorkbenchHandler {
	return &ImageWorkbenchHandler{service: svc}
}
func (h *ImageWorkbenchHandler) BindGateway(gateway http.Handler) { h.service.BindGateway(gateway) }

func workbenchCaller(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "请先登录")
		return 0, false
	}
	c.Header("Cache-Control", "private, no-store")
	return subject.UserID, true
}
func workbenchID(c *gin.Context, param string) (string, bool) {
	id, err := uuid.Parse(c.Param(param))
	if err != nil {
		response.BadRequest(c, "生图任务或图片标识无效")
		return "", false
	}
	return id.String(), true
}
func workbenchRespond(c *gin.Context, data any, err error) {
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, data)
}

func (h *ImageWorkbenchHandler) Limits(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	usage, err := h.service.Usage(c.Request.Context(), uid)
	workbenchRespond(c, gin.H{"used_bytes": usage.UsedBytes, "reserved_bytes": usage.ReservedBytes, "storage_bytes": usage.StorageBytes, "item_reservation_bytes": service.WorkbenchItemReservation, "file_bytes": service.WorkbenchFileLimit, "request_bytes": h.service.RequestLimit()}, err)
}
func (h *ImageWorkbenchHandler) Models(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Query("api_key_id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "请选择 API 密钥")
		return
	}
	models, err := h.service.Models(c.Request.Context(), uid, id, c.Query("protocol"), c.Request)
	workbenchRespond(c, models, err)
}
func (h *ImageWorkbenchHandler) List(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	page := 1
	if raw := c.Query("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100000 {
			response.BadRequest(c, "页码无效")
			return
		}
		page = n
	}
	jobs, err := h.service.List(c.Request.Context(), uid, page)
	workbenchRespond(c, jobs, err)
}
func (h *ImageWorkbenchHandler) Get(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "id")
	if !ok {
		return
	}
	job, err := h.service.Get(c.Request.Context(), uid, id)
	workbenchRespond(c, job, err)
}
func (h *ImageWorkbenchHandler) Submit(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	var in service.WorkbenchInput
	if err := c.ShouldBindJSON(&in); err != nil {
		response.BadRequest(c, "生图参数格式无效")
		return
	}
	job, existing, err := h.service.Submit(c.Request.Context(), uid, in, c.Request)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"code": 0, "data": gin.H{"job": job, "existing": existing}})
}
func (h *ImageWorkbenchHandler) Cancel(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "id")
	if !ok {
		return
	}
	workbenchRespond(c, nil, h.service.Cancel(c.Request.Context(), uid, id))
}
func (h *ImageWorkbenchHandler) Delete(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "id")
	if !ok {
		return
	}
	removed, err := h.service.Delete(c.Request.Context(), uid, id)
	workbenchRespond(c, gin.H{"removed_asset_ids": removed}, err)
}
func (h *ImageWorkbenchHandler) Drafts(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	assets, err := h.service.Drafts(c.Request.Context(), uid)
	workbenchRespond(c, assets, err)
}
func (h *ImageWorkbenchHandler) Upload(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.WorkbenchFileLimit+(1<<20))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"code": 413, "message": "图片请求过大，单张最多 20 MiB"})
		} else {
			response.BadRequest(c, "图片上传请求无效")
		}
		return
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	files := c.Request.MultipartForm.File["file"]
	if len(files) != 1 || len(c.Request.MultipartForm.File) != 1 {
		response.BadRequest(c, "每次只能上传一张图片")
		return
	}
	f, err := files[0].Open()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			log.Printf("关闭生图上传文件失败: %v", err)
		}
	}()
	a, err := h.service.Upload(c.Request.Context(), uid, files[0].Filename, f)
	workbenchRespond(c, a, err)
}
func (h *ImageWorkbenchHandler) Download(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "asset")
	if !ok {
		return
	}
	h.serveAsset(c, uid, id)
}

func (h *ImageWorkbenchHandler) serveAsset(c *gin.Context, uid int64, id string) {
	a, f, err := h.service.Open(c.Request.Context(), uid, id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	defer func() {
		if err := f.Close(); err != nil {
			log.Printf("关闭生图图片失败: %v", err)
		}
	}()
	serveWorkbenchImage(c, a, f)
}

func serveWorkbenchImage(c *gin.Context, a service.WorkbenchAsset, f io.Reader) {
	// 旧本地文件可直接 Seek。仅 S3 范围请求需要缓冲后交由标准库处理。
	seekable, ok := f.(io.ReadSeeker)
	if !ok && c.GetHeader("Range") != "" {
		data, err := io.ReadAll(io.LimitReader(f, a.Size+1))
		if err != nil || int64(len(data)) != a.Size {
			response.ErrorFrom(c, service.ErrWorkbenchStorage)
			return
		}
		seekable = bytes.NewReader(data)
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": a.Filename}))
	c.Header("Content-Type", a.MimeType)
	if seekable != nil {
		http.ServeContent(c.Writer, c.Request, a.Filename, time.Time{}, seekable)
		return
	}
	c.Header("Accept-Ranges", "bytes")
	c.Header("Content-Length", strconv.FormatInt(a.Size, 10))
	c.Writer.Flush()
	// 确认对象恰好结束后再写最后一字节。中途出错时保持响应短于 Content-Length，
	// 让浏览器拒绝不完整的图片，避免把错误 JSON 拼入已经开始的响应。
	_, err := io.CopyN(c.Writer, f, a.Size-1)
	if err == nil {
		tail, readErr := io.ReadAll(io.LimitReader(f, 2))
		if len(tail) == 1 && readErr == nil {
			_, err = c.Writer.Write(tail)
		} else {
			err = service.ErrWorkbenchStorage
		}
	}
	if err != nil && c.Request.Context().Err() == nil {
		log.Print("生图图片传输未完成")
	}
}
func (h *ImageWorkbenchHandler) DeleteResult(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	jobID, ok := workbenchID(c, "id")
	if !ok {
		return
	}
	id, ok := workbenchID(c, "asset")
	if !ok {
		return
	}
	retained, err := h.service.DeleteResult(c.Request.Context(), uid, jobID, id)
	workbenchRespond(c, gin.H{"retained": retained}, err)
}

func workbenchAdmin(c *gin.Context) bool {
	if _, ok := workbenchCaller(c); !ok {
		return false
	}
	role, _ := middleware.GetUserRoleFromContext(c)
	if role != service.RoleAdmin || c.GetString("auth_method") != "jwt" {
		response.Forbidden(c, "仅限登录管理员查看图片")
		return false
	}
	return true
}

func (h *ImageWorkbenchHandler) AdminImages(c *gin.Context) {
	if !workbenchAdmin(c) {
		return
	}
	var cursor *service.WorkbenchImageCursor
	if raw := c.Query("cursor"); raw != "" {
		stamp, id, ok := strings.Cut(raw, ",")
		created, timeErr := time.Parse(time.RFC3339Nano, stamp)
		asset, idErr := uuid.Parse(id)
		if !ok || timeErr != nil || idErr != nil {
			response.BadRequest(c, "图片分页游标无效")
			return
		}
		cursor = &service.WorkbenchImageCursor{CreatedAt: created, ID: asset.String()}
	}
	uid, err := strconv.ParseInt(c.DefaultQuery("user_id", "0"), 10, 64)
	kind := c.Query("kind")
	if err != nil || uid < 0 || (kind != "" && kind != "generated" && kind != "reference") {
		response.BadRequest(c, "图片筛选条件无效")
		return
	}
	images, err := h.service.AdminImages(c.Request.Context(), uid, kind, cursor)
	workbenchRespond(c, images, err)
}

func (h *ImageWorkbenchHandler) AdminDownload(c *gin.Context) {
	if !workbenchAdmin(c) {
		return
	}
	id, ok := workbenchID(c, "asset")
	if !ok {
		return
	}
	uid, err := h.service.AdminImageOwner(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.serveAsset(c, uid, id)
}

func (h *ImageWorkbenchHandler) DeleteAsset(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "asset")
	if !ok {
		return
	}
	workbenchRespond(c, nil, h.service.DeleteAsset(c.Request.Context(), uid, id))
}
