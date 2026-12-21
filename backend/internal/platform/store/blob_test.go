package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"car-rental-go/backend/internal/platform/apperr"
)

func newTestBlob(t *testing.T) *LocalBlob {
	t.Helper()
	root := filepath.Join(t.TempDir(), "uploads")
	blob, err := NewLocalBlob(root)
	if err != nil {
		t.Fatalf("NewLocalBlob: %v", err)
	}
	return blob
}

func assertBiz(t *testing.T, err error, wantMsg string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected BizError %q, got nil", wantMsg)
	}
	var biz *apperr.BizError
	if !errors.As(err, &biz) {
		t.Fatalf("error type = %T (%v), want *apperr.BizError", err, err)
	}
	if biz.Code != apperr.CodeBizError || biz.Msg != wantMsg {
		t.Fatalf("error = {%d %q}, want {5001 %q}", biz.Code, biz.Msg, wantMsg)
	}
}

func TestBlob_Resolve(t *testing.T) {
	blob := newTestBlob(t)

	invalid := []string{
		"",
		"   ",
		"../secret.txt",
		"a/../b.txt",
		"a/../../etc/passwd",
		"..",
		"a..b.txt",
		"foo..bar/baz",
		"/etc/passwd",
		`\Windows\win.ini`,
	}
	for _, key := range invalid {
		if _, err := blob.resolve(key); err == nil {
			t.Errorf("resolve(%q) should be rejected", key)
		} else {
			assertBiz(t, err, "非法文件路径")
		}
	}

	valid := []string{
		"a.txt",
		"contracts/ORD202612190001/v1-2.pdf",
		"inspection-staging/3/abc.jpg",
		"dir/sub/file.bin",
		"kb/2026/12/文档.pdf",
	}
	for _, key := range valid {
		target, err := blob.resolve(key)
		if err != nil {
			t.Errorf("resolve(%q) failed: %v", key, err)
			continue
		}
		rel, err := filepath.Rel(blob.root, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Errorf("resolve(%q) = %q, escaped root %q", key, target, blob.root)
		}
	}
}

func TestBlob_SaveLoad(t *testing.T) {
	blob := newTestBlob(t)
	ctx := context.Background()

	if err := blob.Save(ctx, "dir/hello.txt", []byte("hello-世界")); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := blob.Load(ctx, "dir/hello.txt")
	if err != nil || string(got) != "hello-世界" {
		t.Fatalf("Load = %q err=%v", got, err)
	}

	// 覆盖已有文件
	if err := blob.Save(ctx, "dir/hello.txt", []byte("v2")); err != nil {
		t.Fatalf("Save overwrite: %v", err)
	}
	got, err = blob.Load(ctx, "dir/hello.txt")
	if err != nil || string(got) != "v2" {
		t.Fatalf("Load after overwrite = %q err=%v", got, err)
	}

	// 嵌套目录自动创建
	if err := blob.Save(ctx, "a/b/c.bin", []byte{0, 1, 2}); err != nil {
		t.Fatalf("Save nested: %v", err)
	}
	if got, err := blob.Load(ctx, "a/b/c.bin"); err != nil || len(got) != 3 {
		t.Fatalf("Load nested = %v err=%v", got, err)
	}

	// 非法路径
	assertBiz(t, blob.Save(ctx, "../x.txt", []byte("x")), "非法文件路径")
	if _, err := blob.Load(ctx, "../x.txt"); err == nil {
		t.Fatal("Load invalid key should fail")
	} else {
		assertBiz(t, err, "非法文件路径")
	}
	// 文件不存在
	if _, err := blob.Load(ctx, "missing.txt"); err == nil {
		t.Fatal("Load missing should fail")
	} else {
		assertBiz(t, err, "文件不存在或已损坏")
	}

	// 保存失败：父路径是文件 → 目录创建失败
	if err := os.WriteFile(filepath.Join(blob.root, "blocker"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertBiz(t, blob.Save(ctx, "blocker/x.txt", []byte("x")), "文件保存失败，请检查存储目录权限")

	// 保存失败：目标是已存在的目录 → rename 失败，且临时文件必须清理
	if err := os.MkdirAll(filepath.Join(blob.root, "dir2", "target.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	assertBiz(t, blob.Save(ctx, "dir2/target.txt", []byte("x")), "文件保存失败，请检查存储目录权限")

	tempFiles := 0
	err = filepath.WalkDir(blob.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasPrefix(d.Name(), ".upload-") {
			tempFiles++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if tempFiles != 0 {
		t.Fatalf("temporary upload files left behind: %d", tempFiles)
	}
}

func TestBlob_Delete(t *testing.T) {
	blob := newTestBlob(t)
	ctx := context.Background()

	if err := blob.Save(ctx, "x/y.txt", []byte("data")); err != nil {
		t.Fatal(err)
	}
	if err := blob.DeleteStrict(ctx, "x/y.txt"); err != nil {
		t.Fatalf("DeleteStrict existing: %v", err)
	}
	if _, err := blob.Load(ctx, "x/y.txt"); err == nil {
		t.Fatal("file should be gone after DeleteStrict")
	}
	// 文件不存在视为成功
	if err := blob.DeleteStrict(ctx, "x/y.txt"); err != nil {
		t.Fatalf("DeleteStrict missing should succeed: %v", err)
	}
	// 非法路径向上抛
	assertBiz(t, blob.DeleteStrict(ctx, "../evil"), "非法文件路径")

	// DeleteQuietly：存在则删除，不存在或非法路径都吞掉
	if err := blob.Save(ctx, "q.txt", []byte("q")); err != nil {
		t.Fatal(err)
	}
	blob.DeleteQuietly(ctx, "q.txt")
	if _, err := blob.Load(ctx, "q.txt"); err == nil {
		t.Fatal("file should be gone after DeleteQuietly")
	}
	blob.DeleteQuietly(ctx, "q.txt")
	blob.DeleteQuietly(ctx, "../evil")
}

func TestNewLocalBlob(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "uploads")
	blob, err := NewLocalBlob(dir)
	if err != nil {
		t.Fatalf("NewLocalBlob: %v", err)
	}
	info, err := os.Stat(blob.root)
	if err != nil || !info.IsDir() {
		t.Fatalf("root dir not created: %v", err)
	}

	// 路径已被文件占用 → 启动失败
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocalBlob(blocker); err == nil || !strings.Contains(err.Error(), "无法创建文件存储目录") {
		t.Fatalf("NewLocalBlob on file path error = %v", err)
	}
}
