//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

type chatStorageRepository struct {
	ChatRepository
	attachments      map[string]ChatAttachment
	addError         error
	lookupError      error
	committedError   error
	lookupContextErr error
	lookupDeadline   time.Time
	deleted          bool
}

func (r *chatStorageRepository) AddAttachment(ctx context.Context, uid int64, a ChatAttachment, persist func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if uid != 7 {
		return ErrChatNotFound
	}
	if r.addError != nil {
		return r.addError
	}
	if err := persist(); err != nil {
		return err
	}
	if r.committedError != nil {
		r.attachments[a.ID] = a
		return r.committedError
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.attachments[a.ID] = a
	return nil
}
func (r *chatStorageRepository) Attachment(ctx context.Context, uid int64, id string) (ChatAttachment, error) {
	r.lookupContextErr = ctx.Err()
	r.lookupDeadline, _ = ctx.Deadline()
	if r.lookupContextErr != nil {
		return ChatAttachment{}, r.lookupContextErr
	}
	if r.lookupError != nil {
		return ChatAttachment{}, r.lookupError
	}
	a, ok := r.attachments[id]
	if uid != 7 || !ok {
		return ChatAttachment{}, ErrChatNotFound
	}
	return a, nil
}
func (r *chatStorageRepository) DeleteAttachment(ctx context.Context, uid int64, id string, remove func(ChatAttachment) error) error {
	a, err := r.Attachment(ctx, uid, id)
	if err != nil {
		return err
	}
	if err = remove(a); err != nil {
		return err
	}
	delete(r.attachments, id)
	return nil
}
func (r *chatStorageRepository) MarkDeleting(_ context.Context, uid int64, _ string) error {
	if uid != 7 {
		return ErrChatNotFound
	}
	return nil
}
func (r *chatStorageRepository) Get(_ context.Context, _ int64, _ string) (ChatDetail, error) {
	d := ChatDetail{}
	for _, a := range r.attachments {
		d.Attachments = append(d.Attachments, a)
	}
	return d, nil
}
func (r *chatStorageRepository) Delete(_ context.Context, _ int64, _ string) error {
	r.deleted = true
	return nil
}
func chatStorageFixture(t *testing.T) (*ChatService, *chatStorageRepository) {
	t.Helper()
	repo := &chatStorageRepository{attachments: map[string]ChatAttachment{}}
	return &ChatService{repo: repo, dir: t.TempDir(), storage: workbenchTestStorage(t)}, repo
}
func TestChatS3AttachmentLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, repo := chatStorageFixture(t)
	cid := uuid.NewString()
	a, err := svc.Upload(ctx, 7, cid, "../../notes.txt", "", strings.NewReader("私有文件"))
	require.NoError(t, err)
	require.Equal(t, "notes.txt", a.Filename)
	require.Equal(t, "s3", a.StorageBackend)
	require.Equal(t, "chat/7/"+cid+"/"+a.ID, a.ObjectKey)
	_, err = os.Stat(svc.path(a))
	require.True(t, os.IsNotExist(err), "新附件不得写入本地")
	_, _, err = svc.OpenAttachment(ctx, 8, a.ID)
	require.ErrorIs(t, err, ErrChatNotFound)
	_, f, err := svc.OpenAttachment(ctx, 7, a.ID)
	require.NoError(t, err)
	data, err := io.ReadAll(f)
	require.NoError(t, err)
	require.Equal(t, "私有文件", string(data))
	require.NoError(t, f.Close())
	require.NoError(t, svc.DeleteAttachment(ctx, 7, a.ID))
	require.Empty(t, repo.attachments)
	_, err = svc.storage.readObject(a.ObjectKey, a.Size, ChatFileLimit)
	require.ErrorIs(t, err, ErrWorkbenchStorage)
}
func TestChatS3MissingConfigurationAndNoLocalFallback(t *testing.T) {
	for _, key := range []string{"BUCKET", "REGION", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY"} {
		t.Setenv("MEDIA_S3_"+key, "")
	}
	svc := NewChatService(nil, &config.Config{Chat: config.ChatConfig{AttachmentDir: t.TempDir()}})
	_, err := svc.Upload(context.Background(), 7, uuid.NewString(), "notes.txt", "", strings.NewReader("private"))
	require.ErrorIs(t, err, ErrWorkbenchStorage)
	files, err := os.ReadDir(svc.dir)
	require.NoError(t, err)
	require.Empty(t, files)
}
func TestChatS3FailureDoesNotRetryOrDeleteCommittedAttachment(t *testing.T) {
	ctx := context.Background()
	svc, repo := chatStorageFixture(t)
	repo.committedError = errors.New("commit acknowledgement lost")
	a, err := svc.Upload(ctx, 7, uuid.NewString(), "notes.txt", "", strings.NewReader("private"))
	require.ErrorIs(t, err, repo.committedError)
	_, f, err := svc.OpenAttachment(ctx, 7, a.ID)
	require.NoError(t, err, "已登记对象不能因提交确认丢失而被删除")
	require.NoError(t, f.Close())
	options := svc.storage.client.Options()
	calls := map[string]int{}
	options.HTTPClient = &http.Client{Transport: workbenchRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls[r.Method]++
		return nil, errors.New("synthetic storage failure")
	})}
	svc.storage.client = s3.New(options)
	repo.committedError = nil
	_, err = svc.Upload(ctx, 7, uuid.NewString(), "notes.txt", "", strings.NewReader("private"))
	require.ErrorIs(t, err, ErrWorkbenchStorage)
	require.Equal(t, 1, calls[http.MethodPut], "对象失败不重试")
	require.Equal(t, 1, calls[http.MethodDelete], "仅回收确认未登记的新对象")
	require.NoError(t, svc.repo.MarkDeleting(ctx, 7, a.ConversationID))
	require.ErrorIs(t, svc.Delete(ctx, 7, a.ConversationID), ErrWorkbenchStorage)
	require.False(t, repo.deleted, "清理失败保留记录与配额，允许重试")
}
func TestChatS3OwnershipAndQuotaRejectBeforeObjectWrite(t *testing.T) {
	svc, repo := chatStorageFixture(t)
	options := svc.storage.client.Options()
	calls := 0
	options.HTTPClient = &http.Client{Transport: workbenchRoundTripper(func(*http.Request) (*http.Response, error) { calls++; return nil, errors.New("unexpected request") })}
	svc.storage.client = s3.New(options)
	_, err := svc.Upload(context.Background(), 8, uuid.NewString(), "notes.txt", "", strings.NewReader("private"))
	require.ErrorIs(t, err, ErrChatNotFound)
	repo.addError = ErrChatStorage
	_, err = svc.Upload(context.Background(), 7, uuid.NewString(), "notes.txt", "", strings.NewReader("private"))
	require.ErrorIs(t, err, ErrChatStorage)
	require.Zero(t, calls)
}
func TestChatLegacyLocalAttachmentStillReadableAndConversationDeletion(t *testing.T) {
	ctx := context.Background()
	svc, repo := chatStorageFixture(t)
	cid := uuid.NewString()
	a := ChatAttachment{ID: uuid.NewString(), ConversationID: cid, StorageBackend: "local", Size: 3}
	repo.attachments[a.ID] = a
	require.NoError(t, os.MkdirAll(filepath.Join(svc.dir, cid), 0700))
	require.NoError(t, os.WriteFile(svc.path(a), []byte("old"), 0600))
	_, f, err := svc.OpenAttachment(ctx, 7, a.ID)
	require.NoError(t, err)
	b, err := io.ReadAll(f)
	require.NoError(t, err)
	require.Equal(t, "old", string(b))
	require.NoError(t, f.Close())
	uploaded, err := svc.Upload(ctx, 7, cid, "new.txt", "", strings.NewReader("new"))
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, 7, cid))
	require.True(t, repo.deleted)
	_, err = os.Stat(svc.path(a))
	require.True(t, os.IsNotExist(err))
	_, err = svc.storage.readObject(uploaded.ObjectKey, uploaded.Size, ChatFileLimit)
	require.ErrorIs(t, err, ErrWorkbenchStorage)
}

func TestChatS3UploadCancellationCompensation(t *testing.T) {
	for _, tc := range []struct {
		name            string
		committed       bool
		lookupUncertain bool
		deleteFails     bool
		wantObject      bool
		wantDiagnostic  bool
	}{
		{name: "rolled back attachment is removed"},
		{name: "committed attachment survives lost acknowledgement", committed: true, wantObject: true},
		{name: "uncertain lookup preserves object with diagnostic", lookupUncertain: true, wantObject: true, wantDiagnostic: true},
		{name: "failed removal preserves object with diagnostic", deleteFails: true, wantObject: true, wantDiagnostic: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo := chatStorageFixture(t)
			core, logs := observer.New(zap.ErrorLevel)
			ctx, cancel := context.WithCancel(logger.IntoContext(context.Background(), zap.New(core)))
			defer cancel()
			if tc.committed {
				// 模拟数据库已提交，但客户端因取消丢失提交确认。
				repo.committedError = context.Canceled
			}
			if tc.lookupUncertain {
				repo.lookupError = errors.New("synthetic database error with private details")
			}
			options := svc.storage.client.Options()
			original := options.HTTPClient
			deletes := 0
			options.HTTPClient = &http.Client{Transport: workbenchRoundTripper(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodDelete {
					deletes++
					if tc.deleteFails {
						return nil, errors.New("synthetic deletion error with private details")
					}
				}
				response, err := original.Do(r)
				if r.Method == http.MethodPut {
					// 对象已写入，响应返回前取消请求；fake 事务必须尊重 ctx 回滚。
					cancel()
				}
				return response, err
			})}
			svc.storage.client = s3.New(options)
			started := time.Now()
			a, err := svc.Upload(ctx, 7, uuid.NewString(), "private-filename.txt", "", strings.NewReader("private content"))
			require.ErrorIs(t, err, context.Canceled)
			require.ErrorIs(t, ctx.Err(), context.Canceled)
			require.NoError(t, repo.lookupContextErr, "补偿核查不能继承请求取消")
			require.WithinRange(t, repo.lookupDeadline, started.Add(9*time.Second), time.Now().Add(10*time.Second))
			require.Len(t, repo.attachments, map[bool]int{false: 0, true: 1}[tc.committed])
			if tc.committed || tc.lookupUncertain {
				require.Zero(t, deletes, "未确认记录不存在时不能删除")
			} else {
				require.Equal(t, 1, deletes, "确认回滚后只清理一次对象")
			}
			data, readErr := svc.storage.readObject(a.ObjectKey, a.Size, ChatFileLimit)
			if tc.wantObject {
				require.NoError(t, readErr)
				require.Equal(t, "private content", string(data))
			} else {
				require.ErrorIs(t, readErr, ErrWorkbenchStorage)
			}
			if tc.wantDiagnostic {
				entries := logs.All()
				require.Len(t, entries, 1)
				require.Equal(t, "聊天附件登记或清理结果待核对", entries[0].Message)
				require.Equal(t, map[string]any{"attachment_id": a.ID}, entries[0].ContextMap(), "日志仅记录附件ID，不泄露对象键、内容或原始错误")
			} else {
				require.Zero(t, logs.Len())
			}
		})
	}
}
