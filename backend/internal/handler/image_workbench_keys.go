package handler

import "github.com/gin-gonic/gin"

func (h *ImageWorkbenchHandler) Keys(c *gin.Context) {
	uid, ok := workbenchCaller(c)
	if !ok {
		return
	}
	v, err := h.service.WorkbenchKeys(c.Request.Context(), uid)
	workbenchRespond(c, v, err)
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
