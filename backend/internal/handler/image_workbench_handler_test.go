//go:build unit

package handler

import (
	"bytes"
	"context"
	"github.com/google/uuid"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type workbenchHandlerRepository struct {
	service.ImageWorkbenchRepository
	asset  service.WorkbenchAsset
	cursor *service.WorkbenchImageCursor
}

func (r *workbenchHandlerRepository) Interrupt(context.Context) error { return nil }
func (r *workbenchHandlerRepository) AddAsset(_ context.Context, _ int64, a service.WorkbenchAsset, write func() error) error {
	r.asset = a
	return write()
}
func (r *workbenchHandlerRepository) Asset(_ context.Context, uid int64, id string) (service.WorkbenchAsset, error) {
	if uid != 1 || id != r.asset.ID {
		return service.WorkbenchAsset{}, service.ErrWorkbenchNotFound
	}
	return r.asset, nil
}
func (r *workbenchHandlerRepository) AdminImageOwner(_ context.Context, id string) (int64, error) {
	if id != r.asset.ID {
		return 0, service.ErrWorkbenchNotFound
	}
	return 1, nil
}
func (r *workbenchHandlerRepository) AdminImages(_ context.Context, _ int64, _ string, cursor *service.WorkbenchImageCursor) ([]service.WorkbenchAdminImage, error) {
	r.cursor = cursor
	return []service.WorkbenchAdminImage{{WorkbenchAsset: r.asset, UserID: 1, Reference: true}}, nil
}

type workbenchCleanupRepo struct {
	workbenchHandlerRepository
	exclusive []service.WorkbenchAsset
	commitErr error
}

func (r *workbenchCleanupRepo) Delete(_ context.Context, _ int64, _ string, remove func(service.WorkbenchAsset) error) error {
	for _, a := range r.exclusive {
		if err := remove(a); err != nil {
			return err
		}
	}
	return r.commitErr
}

func TestWorkbenchDeleteReportsCommittedAssetsOnly(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	repo := &workbenchCleanupRepo{}
	svc, err := service.NewImageWorkbenchService(repo, nil, nil, &config.Config{})
	require.NoError(t, err)
	h := NewImageWorkbenchHandler(svc)
	r := gin.New()
	r.DELETE("/tasks/:id", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		h.Delete(c)
	})
	remove := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/tasks/"+uuid.NewString(), nil))
		return w
	}
	w := remove()
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"removed_asset_ids":[]`)
	id := uuid.NewString()
	repo.exclusive = []service.WorkbenchAsset{{ID: id}}
	w = remove()
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"removed_asset_ids":["`+id+`"]`)
	repo.commitErr = service.ErrWorkbenchBusy
	w = remove()
	require.Equal(t, http.StatusConflict, w.Code)
	require.NotContains(t, w.Body.String(), "removed_asset_ids")
}

type workbenchReadFunc func([]byte) (int, error)

func (fn workbenchReadFunc) Read(p []byte) (int, error) { return fn(p) }

func TestWorkbenchForwardsBytesBeforeNextRead(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/image", nil)
	a := service.WorkbenchAsset{Filename: "result.png", MimeType: "image/png", Size: 6}
	first := true
	remaining := bytes.NewBufferString("def")
	reader := workbenchReadFunc(func(p []byte) (int, error) {
		if first {
			first = false
			return copy(p, "abc"), nil
		}
		require.True(t, w.Flushed)
		require.True(t, bytes.HasPrefix(w.Body.Bytes(), []byte("abc")))
		return remaining.Read(p)
	})
	serveWorkbenchImage(c, a, reader)
	require.Equal(t, "abcdef", w.Body.String())
}

func TestWorkbenchStreamDownload(t *testing.T) {
	a := service.WorkbenchAsset{Filename: "result.png", MimeType: "image/png", Size: 6}
	for _, tc := range []struct {
		name, input, byteRange, expected string
		status                           int
	}{
		{"complete", "abcdef", "", "abcdef", 200},
		{"short", "abcd", "", "abcd", 200},
		{"long", "abcdefg", "", "abcde", 200},
		{"range", "abcdef", "bytes=1-3", "bcd", 206},
		{"bad range", "abcdef", "bytes=8-9", "", 416},
		{"truncated range", "abc", "bytes=1-2", "", 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/image", nil)
			c.Request.Header.Set("Range", tc.byteRange)
			serveWorkbenchImage(c, a, io.NopCloser(bytes.NewBufferString(tc.input)))
			require.Equal(t, tc.status, w.Code)
			if tc.status < 400 {
				require.Equal(t, tc.expected, w.Body.String())
			}
			if tc.byteRange == "" {
				require.Equal(t, "6", w.Header().Get("Content-Length"))
				require.True(t, w.Flushed)
			}
		})
	}
}

func TestWorkbenchPrivateImages(t *testing.T) {
	t.Setenv("CANVAS_S3_BUCKET", "")
	t.Setenv("DATA_DIR", t.TempDir())
	repo := &workbenchHandlerRepository{}
	svc, err := service.NewImageWorkbenchService(repo, nil, nil, &config.Config{})
	require.NoError(t, err)
	h := NewImageWorkbenchHandler(svc)
	router := func(uid int64) *gin.Engine {
		r := gin.New()
		if uid > 0 {
			r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: uid}) })
		}
		r.POST("/assets", h.Upload)
		r.GET("/assets/:asset", h.Download)
		return r
	}
	var imageData bytes.Buffer
	require.NoError(t, png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "private.png")
	require.NoError(t, err)
	_, err = part.Write(imageData.Bytes())
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	req := httptest.NewRequest("POST", "/assets", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	router(1).ServeHTTP(w, req)
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	repo.asset = service.WorkbenchAsset{ID: uuid.NewString(), Filename: "legacy.png", MimeType: "image/png", Size: int64(imageData.Len()), Width: 2, Height: 2, Draft: true}
	dir := filepath.Join(os.Getenv("DATA_DIR"), "image-workbench", "1")
	require.NoError(t, os.MkdirAll(dir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, repo.asset.ID), imageData.Bytes(), 0600))
	for _, tc := range []struct {
		uid    int64
		status int
	}{{0, 401}, {2, 404}, {1, 200}} {
		w = httptest.NewRecorder()
		router(tc.uid).ServeHTTP(w, httptest.NewRequest("GET", "/assets/"+repo.asset.ID, nil))
		require.Equal(t, tc.status, w.Code)
		if tc.status == 200 {
			require.Equal(t, imageData.Bytes(), w.Body.Bytes())
			require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
			require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
			require.Contains(t, w.Header().Get("Content-Disposition"), "attachment;")
		}
	}
	for _, tc := range []struct {
		role, method string
		status       int
	}{
		{service.RoleUser, "jwt", 403}, {service.RoleObserver, "jwt", 403}, {service.RoleAdmin, "admin_api_key", 403}, {service.RoleAdmin, "jwt", 200},
	} {
		r := router(2)
		r.Use(func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUserRole), tc.role)
			c.Set("auth_method", tc.method)
		})
		r.GET("/admin/images", h.AdminImages)
		r.GET("/admin/images/:asset", h.AdminDownload)
		if tc.status == 200 {
			for _, invalid := range []string{"bad", "bad," + repo.asset.ID, "2026-12-18T10:20:00Z,bad"} {
				w = httptest.NewRecorder()
				r.ServeHTTP(w, httptest.NewRequest("GET", "/admin/images?cursor="+invalid, nil))
				require.Equal(t, http.StatusBadRequest, w.Code)
			}
			w = httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/admin/images?cursor=2026-12-18T10:20:00.123456Z,"+repo.asset.ID, nil))
			require.Equal(t, http.StatusOK, w.Code)
			require.NotNil(t, repo.cursor)
			require.Equal(t, repo.asset.ID, repo.cursor.ID)
			require.Equal(t, 123456000, repo.cursor.CreatedAt.Nanosecond())
		}
		for _, path := range []string{"/admin/images", "/admin/images/" + repo.asset.ID} {
			w = httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			require.Equal(t, tc.status, w.Code)
			require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
			if tc.status == 200 && path != "/admin/images" {
				require.Equal(t, imageData.Bytes(), w.Body.Bytes())
			}
		}
	}
	w = httptest.NewRecorder()
	router(1).ServeHTTP(w, httptest.NewRequest("GET", "/assets/not-a-uuid", nil))
	require.Equal(t, 400, w.Code)
}
