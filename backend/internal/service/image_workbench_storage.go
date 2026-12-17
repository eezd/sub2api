package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

var ErrWorkbenchStorage = infraerrors.ServiceUnavailable("IMAGE_WORKBENCH_STORAGE", "私有媒体存储配置不完整或暂时不可用")

const workbenchStorageTimeout = 60 * time.Second
const workbenchS3Endpoint = "https://s3.134333.xyz"

// 生图和 Chat 共用私有媒体配置；仅整组新配置未设置时兼容旧配置。
// 不使用 AWS 默认凭据链，也不生成公开 URL。
func newWorkbenchObjectStorageFromEnv() *workbenchObjectStorage {
	prefix := "MEDIA_S3_"
	configured := false
	for _, key := range []string{"BUCKET", "REGION", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY"} {
		if _, ok := os.LookupEnv(prefix + key); ok {
			configured = true
		}
	}
	if !configured {
		prefix = "CANVAS_S3_"
	}
	bucket := strings.TrimSpace(os.Getenv(prefix + "BUCKET"))
	region := strings.TrimSpace(os.Getenv(prefix + "REGION"))
	access := os.Getenv(prefix + "ACCESS_KEY_ID")
	secret := os.Getenv(prefix + "SECRET_ACCESS_KEY")
	if bucket == "" || region == "" || access == "" || secret == "" {
		return nil
	}
	client := s3.New(s3.Options{
		Region: region, BaseEndpoint: aws.String(workbenchS3Endpoint), UsePathStyle: true,
		Credentials:      credentials.NewStaticCredentialsProvider(access, secret, ""),
		HTTPClient:       &http.Client{Timeout: workbenchStorageTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		RetryMaxAttempts: 1, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
	})
	return &workbenchObjectStorage{client: client, bucket: bucket}
}

type workbenchObjectStorage struct {
	client *s3.Client
	bucket string
}
type WorkbenchReadSeekCloser interface {
	io.ReadSeeker
	io.Closer
}
type workbenchMemoryFile struct{ *bytes.Reader }

func (workbenchMemoryFile) Close() error { return nil }
func workbenchObjectKey(uid int64, id string) string {
	return fmt.Sprintf("image-workbench/%d/%s", uid, id)
}
func (s *workbenchObjectStorage) put(a WorkbenchAsset, data []byte) error {
	return s.putObject(a.ObjectKey, a.MimeType, data)
}
func (s *workbenchObjectStorage) putObject(key, mimeType string, data []byte) error {
	if s == nil {
		return ErrWorkbenchStorage
	}
	_, err := s.client.PutObject(context.Background(), &s3.PutObjectInput{Bucket: &s.bucket, Key: &key, ContentType: &mimeType, Body: bytes.NewReader(data)})
	if err != nil {
		return ErrWorkbenchStorage
	}
	return nil
}
func (s *workbenchObjectStorage) remove(a WorkbenchAsset) error {
	return s.removeObject(a.ObjectKey)
}
func (s *workbenchObjectStorage) removeObject(key string) error {
	if s == nil {
		return ErrWorkbenchStorage
	}
	_, err := s.client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return ErrWorkbenchStorage
	}
	return nil
}
func (s *workbenchObjectStorage) open(a WorkbenchAsset) (WorkbenchReadSeekCloser, error) {
	data, err := s.readObject(a.ObjectKey, a.Size, WorkbenchFileLimit)
	if err != nil {
		return nil, err
	}
	mime, w, h, err := workbenchImageInfo(data)
	if err != nil || mime != a.MimeType || w != a.Width || h != a.Height {
		return nil, errors.New("工作区媒体内容无效")
	}
	return workbenchMemoryFile{bytes.NewReader(data)}, nil
}

func (s *workbenchObjectStorage) readObject(key string, size, limit int64) ([]byte, error) {
	if s == nil {
		return nil, ErrWorkbenchStorage
	}
	out, err := s.client.GetObject(context.Background(), &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return nil, ErrWorkbenchStorage
	}
	defer func() { _ = out.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(out.Body, limit+1))
	if err != nil || int64(len(data)) != size || int64(len(data)) > limit {
		return nil, ErrWorkbenchStorage
	}
	return data, nil
}
