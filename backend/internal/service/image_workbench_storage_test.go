//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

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
func TestWorkbenchPrivateStorageAndMissingConfiguration(t *testing.T) {
	for _, k := range []string{"MEDIA_S3_BUCKET", "MEDIA_S3_REGION", "MEDIA_S3_ACCESS_KEY_ID", "MEDIA_S3_SECRET_ACCESS_KEY", "CANVAS_S3_BUCKET", "CANVAS_S3_REGION", "CANVAS_S3_ACCESS_KEY_ID", "CANVAS_S3_SECRET_ACCESS_KEY"} {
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
	f, err := storage.open(context.Background(), a)
	require.NoError(t, err)
	got, err := io.ReadAll(f)
	require.NoError(t, err)
	require.Equal(t, data, got)
	require.NoError(t, f.Close())
	s.repo = workbenchReferenceStore{}
	s.cleanupUnregistered(1, a)
	_, err = storage.open(context.Background(), a)
	require.ErrorIs(t, err, ErrWorkbenchStorage)
	require.NotContains(t, err.Error(), workbenchS3Endpoint)
}

type workbenchTestBody struct {
	*bytes.Reader
	closed bool
}

func (b *workbenchTestBody) Close() error { b.closed = true; return nil }

func TestWorkbenchStreamHidesStorageErrors(t *testing.T) {
	stream := &workbenchImageStream{reader: iotest.ErrReader(io.ErrUnexpectedEOF)}
	_, err := io.ReadAll(stream)
	require.ErrorIs(t, err, ErrWorkbenchStorage)
}

type workbenchBlockedBody struct{ ctx context.Context }

func (b workbenchBlockedBody) Read([]byte) (int, error) {
	<-b.ctx.Done()
	return 0, b.ctx.Err()
}

func (workbenchBlockedBody) Close() error { return nil }

func TestWorkbenchStreamTimeouts(t *testing.T) {
	for _, scenario := range []string{"slow consumer", "headers", "body", "total"} {
		t.Run(scenario, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				data := append(workbenchTestPNG(t), make([]byte, 128<<10)...)
				a := WorkbenchAsset{ObjectKey: "private/image", Size: int64(len(data)), MimeType: "image/png", Width: 2, Height: 2}
				storage := workbenchTestStorage(t)
				options := storage.client.Options()
				var requestCtx context.Context
				client := &http.Client{Timeout: workbenchStorageTimeout, Transport: workbenchRoundTripper(func(r *http.Request) (*http.Response, error) {
					requestCtx = r.Context()
					if scenario == "headers" {
						<-requestCtx.Done()
						return nil, requestCtx.Err()
					}
					var body io.ReadCloser = io.NopCloser(bytes.NewReader(data))
					if scenario == "body" {
						body = workbenchBlockedBody{ctx: requestCtx}
					}
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: body, Request: r}, nil
				})}
				options.HTTPClient = client
				storage.client = s3.New(options)
				start := time.Now()
				f, err := storage.open(context.Background(), a)
				require.Equal(t, workbenchStorageTimeout, client.Timeout)
				if scenario == "headers" || scenario == "body" {
					require.Error(t, err)
					require.Equal(t, workbenchStorageTimeout, time.Since(start))
					return
				}
				require.NoError(t, err)
				defer func() { require.NoError(t, f.Close()) }()
				if scenario == "total" {
					<-requestCtx.Done()
					require.Equal(t, workbenchStreamTimeout, time.Since(start))
					return
				}
				var received bytes.Buffer
				_, err = io.CopyN(&received, f, 32<<10)
				require.NoError(t, err)
				time.Sleep(84 * time.Second)
				require.NoError(t, requestCtx.Err())
				_, err = io.Copy(&received, f)
				require.NoError(t, err)
				require.Equal(t, data, received.Bytes())
			})
		})
	}
}

func TestWorkbenchStorageStreamsValidatedHeader(t *testing.T) {
	data := append(workbenchTestPNG(t), make([]byte, 128<<10)...)
	a := WorkbenchAsset{ObjectKey: "private/image", Size: int64(len(data)), MimeType: "image/png", Width: 2, Height: 2}
	var requestCtx context.Context
	var body *workbenchTestBody
	var headers http.Header
	storage := workbenchTestStorage(t)
	options := storage.client.Options()
	options.HTTPClient = &http.Client{Transport: workbenchRoundTripper(func(r *http.Request) (*http.Response, error) {
		requestCtx = r.Context()
		body = &workbenchTestBody{Reader: bytes.NewReader(data)}
		return &http.Response{StatusCode: 200, Header: headers, Body: body, Request: r}, nil
	})}
	storage.client = s3.New(options)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f, err := storage.open(ctx, a)
	require.NoError(t, err)
	require.Greater(t, body.Len(), len(data)/2, "打开图片不应提前读完整个对象")
	require.False(t, body.closed)
	got, err := io.ReadAll(f)
	require.NoError(t, err)
	require.Equal(t, data, got)
	require.NoError(t, f.Close())
	require.True(t, body.closed)
	f, err = storage.open(ctx, a)
	require.NoError(t, err)
	require.NoError(t, requestCtx.Err())
	cancel()
	require.ErrorIs(t, requestCtx.Err(), context.Canceled)
	require.NoError(t, f.Close())
	invalid := a
	invalid.Width++
	_, err = storage.open(context.Background(), invalid)
	require.Error(t, err)
	require.True(t, body.closed)
	headers = http.Header{"Content-Length": {"123"}}
	_, err = storage.open(context.Background(), a)
	require.ErrorIs(t, err, ErrWorkbenchStorage)
	require.True(t, body.closed)
}

func TestPrivateMediaConfigurationPrecedence(t *testing.T) {
	keys := []string{"BUCKET", "REGION", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY"}
	for _, key := range keys {
		old, exists := os.LookupEnv("MEDIA_S3_" + key)
		require.NoError(t, os.Unsetenv("MEDIA_S3_"+key))
		key := key
		t.Cleanup(func() {
			if exists {
				_ = os.Setenv("MEDIA_S3_"+key, old)
			} else {
				_ = os.Unsetenv("MEDIA_S3_" + key)
			}
		})
		t.Setenv("CANVAS_S3_"+key, "synthetic-old")
	}
	legacy := newWorkbenchObjectStorageFromEnv()
	require.NotNil(t, legacy)
	require.Equal(t, "synthetic-old", legacy.bucket)
	t.Setenv("MEDIA_S3_BUCKET", "new-private")
	require.Nil(t, newWorkbenchObjectStorageFromEnv(), "部分配置不能混用旧凭据")
	for _, key := range keys[1:] {
		t.Setenv("MEDIA_S3_"+key, "synthetic-new")
	}
	shared := newWorkbenchObjectStorageFromEnv()
	require.NotNil(t, shared)
	require.Equal(t, "new-private", shared.bucket)
	t.Setenv("MEDIA_S3_REGION", "")
	require.Nil(t, newWorkbenchObjectStorageFromEnv(), "显式空配置不能回落旧配置")
}
func TestWorkbenchLegacyS3KeyStillReadable(t *testing.T) {
	storage := workbenchTestStorage(t)
	data := workbenchTestPNG(t)
	a := WorkbenchAsset{ObjectKey: "canvas/7/legacy", Size: int64(len(data)), MimeType: "image/png", Width: 2, Height: 2}
	require.NoError(t, storage.put(a, data))
	f, err := storage.open(context.Background(), a)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	require.Equal(t, "image-workbench/7/new", workbenchObjectKey(7, "new"))
}
