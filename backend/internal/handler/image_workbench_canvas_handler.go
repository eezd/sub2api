package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *ImageWorkbenchHandler) Keys(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	v, err := h.service.WorkbenchKeys(c.Request.Context(), uid)
	workbenchRespond(c, v, err)
}
func (h *ImageWorkbenchHandler) Canvases(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 100000000 {
		response.BadRequest(c, "无效页码")
		return
	}
	v, err := h.service.Canvases(c.Request.Context(), uid, page)
	workbenchRespond(c, v, err)
}
func (h *ImageWorkbenchHandler) Canvas(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "id")
	if !ok {
		return
	}
	v, err := h.service.Canvas(c.Request.Context(), uid, id)
	workbenchRespond(c, v, err)
}
func (h *ImageWorkbenchHandler) SaveCanvas(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id := ""
	if c.Param("id") != "" {
		id, ok = workbenchID(c, "id")
		if !ok {
			return
		}
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	var in service.WorkbenchCanvasInput
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		response.BadRequest(c, "画布格式无效或超过4MiB")
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		response.BadRequest(c, "画布格式无效")
		return
	}
	if id == "" && in.Revision != 0 {
		response.BadRequest(c, "导入或新建画布不能指定版本")
		return
	}
	v, err := h.service.SaveCanvas(c.Request.Context(), uid, id, in)
	workbenchRespond(c, v, err)
}
func (h *ImageWorkbenchHandler) DeleteCanvas(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "id")
	if !ok {
		return
	}
	revision, err := strconv.ParseInt(c.Query("revision"), 10, 64)
	if err != nil || revision < 1 {
		response.BadRequest(c, "请提供有效画布版本")
		return
	}
	workbenchRespond(c, nil, h.service.DeleteCanvas(c.Request.Context(), uid, id, revision))
}
func (h *ImageWorkbenchHandler) AssetInfo(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	id, ok := workbenchID(c, "asset")
	if !ok {
		return
	}
	v, err := h.service.AssetInfo(c.Request.Context(), uid, id)
	workbenchRespond(c, v, err)
}
func canvasAdminCaller(c *gin.Context) (int64, bool) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return 0, false
	}
	role, ok := middleware.GetUserRoleFromContext(c)
	if !ok || role != service.RoleAdmin {
		response.Forbidden(c, "仅管理员可管理画布容量")
		return 0, false
	}
	return uid, true
}
func (h *ImageWorkbenchHandler) CanvasQuotas(c *gin.Context) {
	if _, ok := canvasAdminCaller(c); !ok {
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
	search := strings.TrimSpace(c.Query("search"))
	if len(search) > 255 {
		response.BadRequest(c, "搜索内容过长")
		return
	}
	v, err := h.service.CanvasQuotas(c.Request.Context(), page, search)
	workbenchRespond(c, v, err)
}
func (h *ImageWorkbenchHandler) SetCanvasQuota(c *gin.Context) {
	actor, ok := canvasAdminCaller(c)
	if !ok {
		return
	}
	uid, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || uid <= 0 {
		response.BadRequest(c, "用户标识无效")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	var in struct {
		StorageBytes *int64 `json:"storage_bytes"`
	}
	d := json.NewDecoder(c.Request.Body)
	d.DisallowUnknownFields()
	if err = d.Decode(&in); err != nil || in.StorageBytes == nil {
		response.BadRequest(c, "容量格式无效")
		return
	}
	if err = d.Decode(new(any)); err != io.EOF {
		response.BadRequest(c, "容量格式无效")
		return
	}
	workbenchRespond(c, nil, h.service.SetCanvasQuota(c.Request.Context(), actor, uid, *in.StorageBytes))
}
