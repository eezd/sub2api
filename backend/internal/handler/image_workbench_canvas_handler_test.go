//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type canvasHandlerRepository struct {
	service.ImageWorkbenchRepository
	saves                int
	actor, target, limit int64
}

func (r *canvasHandlerRepository) Interrupt(context.Context) error { return nil }
func (r *canvasHandlerRepository) SaveCanvas(_ context.Context, uid int64, id string, in service.WorkbenchCanvasInput) (service.WorkbenchCanvas, error) {
	r.saves++
	if uid != 7 {
		return service.WorkbenchCanvas{}, service.ErrWorkbenchNotFound
	}
	if id == "" {
		id = uuid.NewString()
	}
	return service.WorkbenchCanvas{ID: id, Revision: in.Revision + 1, Name: in.Name, Nodes: in.Nodes}, nil
}
func (r *canvasHandlerRepository) SetCanvasQuota(_ context.Context, actor, target, limit int64) error {
	r.actor = actor
	r.target = target
	r.limit = limit
	return nil
}
func TestCanvasHandlerValidationAndImport(t *testing.T) {
	repo := &canvasHandlerRepository{}
	svc, err := service.NewImageWorkbenchService(repo, nil, nil, &config.Config{})
	require.NoError(t, err)
	h := NewImageWorkbenchHandler(svc)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7}) })
	r.POST("/canvases", h.SaveCanvas)
	r.PUT("/canvases/:id", h.SaveCanvas)
	for _, body := range []string{`{"name":"x","nodes":[],"user_id":9}`, `{"name":"x","nodes":[],"revision":2}`, `{"name":"x","nodes":[]} {}`, `{"name":"x","nodes":[{"x":0,"y":0,"width":1,"height":1,"text":"t","asset_id":"` + uuid.NewString() + `"}]}`, `{"name":"x","nodes":[],"id":"` + uuid.NewString() + `"}`} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("POST", "/canvases", strings.NewReader(body)))
		require.Equal(t, 400, w.Code)
	}
	require.Zero(t, repo.saves)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/canvases", strings.NewReader(`{"name":"import","nodes":[]}`)))
	require.Equal(t, 200, w.Code)
	var result struct {
		Data service.WorkbenchCanvas `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	require.NotEmpty(t, result.Data.ID)
	require.EqualValues(t, 1, result.Data.Revision)
	require.NotNil(t, result.Data.Nodes)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("PUT", "/canvases/"+result.Data.ID, strings.NewReader(`{"name":"updated","nodes":[],"revision":1}`)))
	require.Equal(t, 200, w.Code)
}
func TestCanvasQuotaHandlerAdminPermissionAndRange(t *testing.T) {
	repo := &canvasHandlerRepository{}
	svc, err := service.NewImageWorkbenchService(repo, nil, nil, &config.Config{})
	require.NoError(t, err)
	h := NewImageWorkbenchHandler(svc)
	router := func(role string) *gin.Engine {
		r := gin.New()
		r.Use(func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
			c.Set(string(middleware.ContextKeyUserRole), role)
		})
		r.PUT("/quotas/:id", h.SetCanvasQuota)
		r.GET("/quotas", h.CanvasQuotas)
		return r
	}
	for _, role := range []string{"user", "observer", ""} {
		for _, method := range []string{"PUT", "GET"} {
			path := "/quotas"
			if method == "PUT" {
				path += "/9"
			}
			w := httptest.NewRecorder()
			router(role).ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(`{"storage_bytes":0}`)))
			require.Equal(t, 403, w.Code)
		}
	}
	for _, body := range []string{`{}`, `{"storage_bytes":-1}`, `{"storage_bytes":1099511627777}`, `{"storage_bytes":1.5}`, `{"storage_bytes":0,"user_id":3}`} {
		w := httptest.NewRecorder()
		router(service.RoleAdmin).ServeHTTP(w, httptest.NewRequest("PUT", "/quotas/9", strings.NewReader(body)))
		require.Equal(t, 400, w.Code)
	}
	w := httptest.NewRecorder()
	router(service.RoleAdmin).ServeHTTP(w, httptest.NewRequest("PUT", "/quotas/9", strings.NewReader(`{"storage_bytes":0}`)))
	require.Equal(t, 200, w.Code)
	require.EqualValues(t, 7, repo.actor)
	require.EqualValues(t, 9, repo.target)
	require.Zero(t, repo.limit)
}
