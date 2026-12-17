//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type workbenchRoundTripper func(*http.Request) (*http.Response, error)

func (f workbenchRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func workbenchTestStorage(t *testing.T) *workbenchObjectStorage {
	t.Helper()
	var mu sync.Mutex
	objects := map[string][]byte{}
	client := s3.New(s3.Options{Region: "test", BaseEndpoint: aws.String(workbenchS3Endpoint), UsePathStyle: true, Credentials: credentials.NewStaticCredentialsProvider("synthetic", "synthetic-secret", ""), RetryMaxAttempts: 1, HTTPClient: &http.Client{Transport: workbenchRoundTripper(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "s3.134333.xyz", r.URL.Host)
		require.Empty(t, r.URL.Query().Get("X-Amz-Signature"))
		require.NotEmpty(t, r.Header.Get("Authorization"))
		mu.Lock()
		defer mu.Unlock()
		status := 200
		body := ""
		switch r.Method {
		case "PUT":
			b, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			objects[r.URL.Path] = b
		case "GET":
			b, ok := objects[r.URL.Path]
			if !ok {
				status = 404
			} else {
				body = string(b)
			}
		case "DELETE":
			delete(objects, r.URL.Path)
			status = 204
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}})
	return &workbenchObjectStorage{client: client, bucket: "private-test"}
}
func TestCanvasValidation(t *testing.T) {
	text := "hello"
	asset := uuid.NewString()
	valid := func() WorkbenchCanvasInput {
		return WorkbenchCanvasInput{Name: "画布", Nodes: []WorkbenchNode{{Width: 10, Height: 10, Text: &text}}}
	}
	in := valid()
	require.NoError(t, ValidateWorkbenchCanvas(&in))
	for _, edit := range []func(*WorkbenchCanvasInput){func(in *WorkbenchCanvasInput) { in.Name = strings.Repeat("图", 101) }, func(in *WorkbenchCanvasInput) { in.Nodes = nil }, func(in *WorkbenchCanvasInput) { in.Nodes = make([]WorkbenchNode, 501) }, func(in *WorkbenchCanvasInput) { in.Nodes[0].AssetID = &asset }, func(in *WorkbenchCanvasInput) { in.Nodes[0].Text = nil }, func(in *WorkbenchCanvasInput) { in.Nodes[0].Width = 0 }} {
		in = valid()
		edit(&in)
		require.Error(t, ValidateWorkbenchCanvas(&in))
	}
	in = valid()
	in.Nodes[0].Text = nil
	in.Nodes[0].AssetID = &asset
	require.NoError(t, ValidateWorkbenchCanvas(&in))
}
func TestCanvasPrivateStorageAndMissingConfiguration(t *testing.T) {
	for _, k := range []string{"CANVAS_S3_BUCKET", "CANVAS_S3_REGION", "CANVAS_S3_ACCESS_KEY_ID", "CANVAS_S3_SECRET_ACCESS_KEY"} {
		t.Setenv(k, "")
	}
	require.Nil(t, newWorkbenchObjectStorageFromEnv())
	s := &ImageWorkbenchService{}
	_, err := s.Upload(context.Background(), 1, "a.png", strings.NewReader("x"))
	require.ErrorIs(t, err, ErrWorkbenchStorage)
	_, _, err = s.Submit(context.Background(), 1, workbenchTestInput(), nil)
	require.ErrorIs(t, err, ErrWorkbenchStorage)
	data := workbenchTestPNG(t)
	a := WorkbenchAsset{ID: uuid.NewString(), StorageBackend: "s3", ObjectKey: workbenchObjectKey(7, uuid.NewString()), Size: int64(len(data)), MimeType: "image/png", Width: 2, Height: 2}
	storage := workbenchTestStorage(t)
	require.NoError(t, storage.put(a, data))
	// 提交确认丢失但记录存在时，清理不得误删对象。
	s.storage = storage
	s.repo = workbenchReferenceStore{asset: a}
	s.cleanupUnregistered(1, a)
	f, err := storage.open(a)
	require.NoError(t, err)
	got, err := io.ReadAll(f)
	require.NoError(t, err)
	require.Equal(t, data, got)
	require.NoError(t, f.Close())
	s.repo = workbenchReferenceStore{}
	s.cleanupUnregistered(1, a)
	_, err = storage.open(a)
	require.ErrorIs(t, err, ErrWorkbenchStorage)
	require.NotContains(t, err.Error(), workbenchS3Endpoint)
}
