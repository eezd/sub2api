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

var ErrWorkbenchStorage = infraerrors.ServiceUnavailable("IMAGE_WORKBENCH_STORAGE", "工作区媒体存储未配置或暂时不可用")

const workbenchStorageTimeout = 60 * time.Second
const workbenchS3Endpoint = "https://s3.134333.xyz"

// Only these dedicated environment variables configure private canvas storage.
// The AWS default credential chain, shared image-storage settings and public URLs are not used.
func newWorkbenchObjectStorageFromEnv() *workbenchObjectStorage {
	bucket := strings.TrimSpace(os.Getenv("CANVAS_S3_BUCKET"))
	region := strings.TrimSpace(os.Getenv("CANVAS_S3_REGION"))
	access := os.Getenv("CANVAS_S3_ACCESS_KEY_ID")
	secret := os.Getenv("CANVAS_S3_SECRET_ACCESS_KEY")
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

func (workbenchMemoryFile) Close() error             { return nil }
func workbenchObjectKey(uid int64, id string) string { return fmt.Sprintf("canvas/%d/%s", uid, id) }
func (s *workbenchObjectStorage) put(a WorkbenchAsset, data []byte) error {
	if s == nil {
		return ErrWorkbenchStorage
	}
	_, err := s.client.PutObject(context.Background(), &s3.PutObjectInput{Bucket: &s.bucket, Key: &a.ObjectKey, ContentType: &a.MimeType, Body: bytes.NewReader(data)})
	if err != nil {
		return ErrWorkbenchStorage
	}
	return nil
}
func (s *workbenchObjectStorage) remove(a WorkbenchAsset) error {
	if s == nil {
		return ErrWorkbenchStorage
	}
	_, err := s.client.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &a.ObjectKey})
	if err != nil {
		return ErrWorkbenchStorage
	}
	return nil
}
func (s *workbenchObjectStorage) open(a WorkbenchAsset) (WorkbenchReadSeekCloser, error) {
	if s == nil {
		return nil, ErrWorkbenchStorage
	}
	out, err := s.client.GetObject(context.Background(), &s3.GetObjectInput{Bucket: &s.bucket, Key: &a.ObjectKey})
	if err != nil {
		return nil, ErrWorkbenchStorage
	}
	defer func() { _ = out.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(out.Body, WorkbenchFileLimit+1))
	if err != nil || int64(len(data)) != a.Size {
		return nil, ErrWorkbenchStorage
	}
	mime, w, h, err := workbenchImageInfo(data)
	if err != nil || mime != a.MimeType || w != a.Width || h != a.Height {
		return nil, errors.New("工作区媒体内容无效")
	}
	return workbenchMemoryFile{bytes.NewReader(data)}, nil
}
