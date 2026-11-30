// Tests for FileService.Delete. External test package: service/mocks imports service, so an
// internal package service test would form an import cycle.
// FileService.Delete 的测试。使用外部测试包：service/mocks 导入 service，内部测试包会形成导入环。
package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/haierkeys/fast-note-sync-service/internal/domain"
	domainmocks "github.com/haierkeys/fast-note-sync-service/internal/domain/mocks"
	"github.com/haierkeys/fast-note-sync-service/internal/dto"
	"github.com/haierkeys/fast-note-sync-service/internal/service"
	svcmocks "github.com/haierkeys/fast-note-sync-service/internal/service/mocks"
	"github.com/haierkeys/fast-note-sync-service/pkg/code"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"gorm.io/gorm"
)

// newFileSvcForDelete builds a FileService with only the collaborators Delete touches.
// newFileSvcForDelete 只装配 Delete 会用到的协作者。
func newFileSvcForDelete(fileRepo *domainmocks.MockFileRepository, vaultSvc *svcmocks.MockVaultService) service.FileService {
	return service.NewFileService(nil, fileRepo, nil, vaultSvc, nil, nil, nil, nil, nil)
}

// --- FileService.Delete ---

// TestFileService_Delete_NotFoundMapsToFileNotFound pins the mapping the WS layer relies on to ack
// idempotently: a never-stored path must surface as ErrorFileNotFound, not raw gorm.ErrRecordNotFound.
// TestFileService_Delete_NotFoundMapsToFileNotFound 钉住 WS 层幂等 Ack 所依赖的映射：
// 从未存储过的路径必须表现为 ErrorFileNotFound，而不是原始的 gorm.ErrRecordNotFound。
func TestFileService_Delete_NotFoundMapsToFileNotFound(t *testing.T) {
	fileRepo := new(domainmocks.MockFileRepository)
	vaultSvc := new(svcmocks.MockVaultService)

	vaultSvc.On("MustGetID", mock.Anything, int64(7), "MyVault").Return(int64(3), nil)
	fileRepo.On("GetByPathHash", mock.Anything, "h_tmp", int64(3), int64(7)).
		Return(nil, gorm.ErrRecordNotFound)

	svc := newFileSvcForDelete(fileRepo, vaultSvc)
	got, err := svc.Delete(context.Background(), 7, &dto.FileDeleteRequest{Vault: "MyVault", Path: "a.json.tmp", PathHash: "h_tmp"})

	assert.Nil(t, got)
	assert.ErrorIs(t, err, code.ErrorFileNotFound)
	fileRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
	fileRepo.AssertExpectations(t)
	vaultSvc.AssertExpectations(t)
}

// TestFileService_Delete_RepoErrorPassesThrough ensures a genuine DB failure is not disguised as
// not-found: the raw error must reach the caller unchanged so the WS handler still reports 459.
// TestFileService_Delete_RepoErrorPassesThrough 确保真正的数据库故障不会被伪装成「不存在」：
// 原始错误必须原样到达调用方，WS handler 才能继续报 459。
func TestFileService_Delete_RepoErrorPassesThrough(t *testing.T) {
	fileRepo := new(domainmocks.MockFileRepository)
	vaultSvc := new(svcmocks.MockVaultService)

	boom := errors.New("boom: disk I/O error")
	vaultSvc.On("MustGetID", mock.Anything, int64(7), "MyVault").Return(int64(3), nil)
	fileRepo.On("GetByPathHash", mock.Anything, "h1", int64(3), int64(7)).Return(nil, boom)

	svc := newFileSvcForDelete(fileRepo, vaultSvc)
	got, err := svc.Delete(context.Background(), 7, &dto.FileDeleteRequest{Vault: "MyVault", Path: "a.png", PathHash: "h1"})

	assert.Nil(t, got)
	assert.ErrorIs(t, err, boom)
	assert.NotErrorIs(t, err, code.ErrorFileNotFound)
	fileRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
	fileRepo.AssertExpectations(t)
}

// TestFileService_Delete_SuccessMarksSoftDelete pins the happy path around the new branch: the
// record is flagged deleted with the rename flag reset, and nothing is broadcast from the service.
// TestFileService_Delete_SuccessMarksSoftDelete 钉住新分支旁边的主路径：
// 记录被标记为删除且 rename 标志复位。
func TestFileService_Delete_SuccessMarksSoftDelete(t *testing.T) {
	fileRepo := new(domainmocks.MockFileRepository)
	vaultSvc := new(svcmocks.MockVaultService)

	existing := &domain.File{ID: 11, VaultID: 3, Action: domain.FileActionModify, Path: "a.png", PathHash: "h1", Size: 42}
	vaultSvc.On("MustGetID", mock.Anything, int64(7), "MyVault").Return(int64(3), nil)
	fileRepo.On("GetByPathHash", mock.Anything, "h1", int64(3), int64(7)).Return(existing, nil)

	var persisted *domain.File
	fileRepo.On("Update", mock.Anything, mock.AnythingOfType("*domain.File"), int64(7)).
		Run(func(args mock.Arguments) { persisted = args.Get(1).(*domain.File) }).
		Return(existing, nil)

	svc := newFileSvcForDelete(fileRepo, vaultSvc)
	got, err := svc.Delete(context.Background(), 7, &dto.FileDeleteRequest{Vault: "MyVault", Path: "a.png", PathHash: "h1"})

	assert.NoError(t, err)
	if assert.NotNil(t, got) {
		assert.Equal(t, string(domain.FileActionDelete), got.Action)
		assert.Equal(t, "a.png", got.Path)
		assert.Equal(t, "h1", got.PathHash)
	}
	if assert.NotNil(t, persisted) {
		assert.Equal(t, domain.FileActionDelete, persisted.Action)
		assert.Equal(t, int64(0), persisted.Rename)
	}
	fileRepo.AssertExpectations(t)
}
