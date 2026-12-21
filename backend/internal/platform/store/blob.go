package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"car-rental-go/backend/internal/platform/apperr"
)

const (
	msgIllegalBlobPath = "非法文件路径"
	msgBlobSaveFailed  = "文件保存失败，请检查存储目录权限"
	msgBlobLoadFailed  = "文件不存在或已损坏"
	msgBlobDeleteFail  = "文件删除失败，请稍后重试"
)

// BlobStore 对应 StorageService：按相对 objectKey 读写，数据库只保存 objectKey。
// 接口与 MinIO/S3 对象键保持同一语义，后续替换为对象存储时只换实现。
type BlobStore interface {
	Save(ctx context.Context, objectKey string, content []byte) error
	Load(ctx context.Context, objectKey string) ([]byte, error)
	DeleteQuietly(ctx context.Context, objectKey string)
	DeleteStrict(ctx context.Context, objectKey string) error
}

// LocalBlob 是本地目录实现：原子落盘（同目录临时文件 + rename）与三道路径穿越防护。
type LocalBlob struct {
	root string
}

// NewLocalBlob 创建根目录（对应 StorageService.init），失败返回 "无法创建文件存储目录"。
func NewLocalBlob(dir string) (*LocalBlob, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "./data/uploads"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, errors.New("无法创建文件存储目录: " + dir)
	}
	root := filepath.Clean(abs)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, errors.New("无法创建文件存储目录: " + root)
	}
	return &LocalBlob{root: root}, nil
}

// resolve 复刻 StorageService.resolve 的三道检查：
//  1. 空键、纯空白键 → 非法文件路径；
//  2. 键中任何位置出现连续两个点号 → 非法文件路径；
//  3. 绝对路径，或规范化后逃出根目录 → 非法文件路径。
func (b *LocalBlob) resolve(objectKey string) (string, error) {
	if strings.TrimSpace(objectKey) == "" || strings.Contains(objectKey, "..") {
		return "", apperr.Biz(msgIllegalBlobPath)
	}
	// Java Path.resolve 遇到绝对路径会替换根路径；这里显式拒绝，效果等价于 startsWith(root) 失败。
	if filepath.IsAbs(objectKey) || filepath.VolumeName(objectKey) != "" ||
		strings.HasPrefix(objectKey, "/") || strings.HasPrefix(objectKey, `\`) {
		return "", apperr.Biz(msgIllegalBlobPath)
	}
	target := filepath.Join(b.root, filepath.FromSlash(objectKey))
	rel, err := filepath.Rel(b.root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", apperr.Biz(msgIllegalBlobPath)
	}
	return target, nil
}

// Save 原子落盘：同目录写临时文件，完成后 rename 到目标；任一步失败都清理临时文件。
func (b *LocalBlob) Save(_ context.Context, objectKey string, content []byte) error {
	target, err := b.resolve(objectKey)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return apperr.Biz(msgBlobSaveFailed)
	}
	tmp, err := os.CreateTemp(dir, ".upload-*.tmp")
	if err != nil {
		return apperr.Biz(msgBlobSaveFailed)
	}
	tmpName := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return apperr.Biz(msgBlobSaveFailed)
	}
	if err := tmp.Close(); err != nil {
		return apperr.Biz(msgBlobSaveFailed)
	}
	if err := os.Rename(tmpName, target); err != nil {
		return apperr.Biz(msgBlobSaveFailed)
	}
	cleanupTmp = false
	return nil
}

func (b *LocalBlob) Load(_ context.Context, objectKey string) ([]byte, error) {
	target, err := b.resolve(objectKey)
	if err != nil {
		return nil, err // 非法路径保持"非法文件路径"，不吞成"文件不存在或已损坏"
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil, apperr.Biz(msgBlobLoadFailed)
	}
	return data, nil
}

// DeleteQuietly 任何失败都吞掉（用于失败回滚刚写入的文件）。
func (b *LocalBlob) DeleteQuietly(_ context.Context, objectKey string) {
	target, err := b.resolve(objectKey)
	if err != nil {
		return
	}
	_ = os.Remove(target)
}

// DeleteStrict 文件不存在视为成功，其他 I/O 错误向上抛（用于"先删文件、成功后才删数据库引用"）。
func (b *LocalBlob) DeleteStrict(_ context.Context, objectKey string) error {
	target, err := b.resolve(objectKey)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return apperr.Biz(msgBlobDeleteFail)
	}
	return nil
}
