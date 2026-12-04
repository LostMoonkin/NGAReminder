package infrastructure

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"ngareminder/service/internal/logging"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type Assets struct{ Path string }
type AssetFile struct {
	Path      string    `json:"path"`
	Size      int64     `json:"size"`
	Modified  time.Time `json:"modified"`
	Temporary bool      `json:"temporary"`
}

func (a *Assets) root() (*os.Root, error) {
	info, err := os.Lstat(a.Path)
	if err != nil {
		return nil, logging.Wrap(err, "inspect resource directory")
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, logging.WithStack(errors.New("resource root must be an ordinary directory"))
	}
	root, err := os.OpenRoot(a.Path)
	return root, logging.Wrap(err, "open resource directory")
}

type AssetMigrationStep struct {
	TargetPath   string
	Moved        bool
	NeedCleanOld bool
	Skipped      bool
	Conflict     bool
}

func isLowerHex(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'f'
}

// IsFlatAssetPath 判断数据库中的资源路径是否位于根目录（待按 hash 前两位分片）。
func IsFlatAssetPath(name string) bool {
	return name != "" && !strings.Contains(name, "/") && !strings.Contains(name, "\\") && !strings.HasPrefix(name, ".") && fs.ValidPath(name)
}

// ShardedAssetPath 对标准 64 位小写 SHA-256 扁平文件名直接推导目标分片路径。
func ShardedAssetPath(flatPath string) (string, bool) {
	if !IsFlatAssetPath(flatPath) {
		return "", false
	}
	stem := flatPath
	if dot := strings.IndexByte(flatPath, '.'); dot >= 0 {
		stem = flatPath[:dot]
	}
	if len(stem) != 64 {
		return "", false
	}
	for i := 0; i < len(stem); i++ {
		if !isLowerHex(stem[i]) {
			return "", false
		}
	}
	return stem[:2] + "/" + flatPath, true
}

func sanitizeAssetExtension(filename string) (ext string, hasOriginal bool) {
	original := strings.TrimPrefix(path.Ext(filename), ".")
	if original == "" {
		return "", false
	}
	for _, c := range original {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			ext += string(c)
		}
		if len(ext) == 10 {
			break
		}
	}
	return ext, true
}

func resolveAssetExtension(mime string, source ...string) string {
	ext := ""
	if len(source) > 0 {
		if u, e := url.Parse(source[0]); e == nil {
			filename := path.Base(u.Path)
			if len(source) > 1 && source[1] != "" {
				filename = source[1]
			}
			var hasOriginal bool
			ext, hasOriginal = sanitizeAssetExtension(filename)
			if hasOriginal && ext == "" {
				ext = "bin"
			}
		}
	}
	if ext == "" {
		ext = map[string]string{"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp", "audio/mpeg": "mp3", "video/mp4": "mp4"}[strings.TrimSpace(strings.Split(mime, ";")[0])]
	}
	if ext == "" {
		ext = "bin"
	}
	return "." + strings.ToLower(ext)
}

func ensureShardDir(root *os.Root, prefix string) error {
	if len(prefix) != 2 || !isLowerHex(prefix[0]) || !isLowerHex(prefix[1]) {
		return logging.WithStack(errors.New("invalid asset shard prefix"))
	}
	info, err := root.Lstat(prefix)
	if errors.Is(err, fs.ErrNotExist) {
		if mkErr := root.Mkdir(prefix, 0755); mkErr != nil && !errors.Is(mkErr, fs.ErrExist) {
			return logging.Wrap(mkErr, "create resource shard directory")
		}
		info, err = root.Lstat(prefix)
	}
	if err != nil {
		return logging.Wrap(err, "inspect resource shard directory")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return logging.WithStack(errors.New("resource shard path is not an ordinary directory"))
	}
	return nil
}

// 内容摘要作为文件名，按 SHA-256 前两位分目录保存，仅采用清洗后的扩展名，远端路径不会进入本地目录。
func (a *Assets) Save(ctx context.Context, data []byte, mime string, source ...string) (name string, err error) {
	_, span := logging.Start(ctx, "infrastructure.save_asset")
	defer span.End(&err)
	ext := resolveAssetExtension(mime, source...)
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	prefix := hash[:2]
	name = prefix + "/" + hash + ext
	root, err := a.root()
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err = ensureShardDir(root, prefix); err != nil {
		return "", err
	}
	if info, e := root.Lstat(name); e == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return "", logging.WithStack(errors.New("resource destination is not an ordinary file"))
		}
		return name, nil
	} else if !errors.Is(e, fs.ErrNotExist) {
		return "", logging.Wrap(e, "inspect resource destination")
	}
	temp := ".download-" + rand.Text()
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", logging.Wrap(err, "create resource temporary file")
	}
	defer func() {
		if e := root.Remove(temp); e != nil && !errors.Is(e, fs.ErrNotExist) {
			err = errors.Join(err, logging.Wrap(e, "remove resource temporary file"))
		}
	}()
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return "", logging.Wrap(errors.Join(writeErr, closeErr), "write resource file")
	}
	if err = ctx.Err(); err != nil {
		return "", logging.WithStack(err)
	}
	if err = root.Rename(temp, name); err != nil {
		return "", logging.Wrap(err, "publish resource file")
	}
	return name, nil
}

func hashAssetFile(ctx context.Context, root *os.Root, name string) (string, error) {
	file, err := root.Open(name)
	if err != nil {
		return "", logging.Wrap(err, "open asset for hashing")
	}
	defer file.Close()
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	for {
		if err = ctx.Err(); err != nil {
			return "", logging.WithStack(err)
		}
		n, readErr := file.Read(buf)
		if n > 0 {
			_, _ = hasher.Write(buf[:n])
		}
		if errors.Is(readErr, io.EOF) {
			return hex.EncodeToString(hasher.Sum(nil)), nil
		}
		if readErr != nil {
			return "", logging.Wrap(readErr, "read asset for hashing")
		}
	}
}

func assetFilesEqual(ctx context.Context, root *os.Root, firstPath, secondPath string) (bool, error) {
	first, err := root.Open(firstPath)
	if err != nil {
		return false, logging.Wrap(err, "open source asset for comparison")
	}
	defer first.Close()
	second, err := root.Open(secondPath)
	if err != nil {
		return false, logging.Wrap(err, "open target asset for comparison")
	}
	defer second.Close()
	firstInfo, err := first.Stat()
	if err != nil {
		return false, logging.Wrap(err, "stat source asset for comparison")
	}
	secondInfo, err := second.Stat()
	if err != nil {
		return false, logging.Wrap(err, "stat target asset for comparison")
	}
	if firstInfo.Size() != secondInfo.Size() {
		return false, nil
	}
	bufA := make([]byte, 32*1024)
	bufB := make([]byte, 32*1024)
	for {
		if err = ctx.Err(); err != nil {
			return false, logging.WithStack(err)
		}
		nA, errA := io.ReadFull(first, bufA)
		nB, errB := io.ReadFull(second, bufB)
		if errA != nil && !errors.Is(errA, io.EOF) && !errors.Is(errA, io.ErrUnexpectedEOF) {
			return false, logging.Wrap(errA, "read source asset for comparison")
		}
		if errB != nil && !errors.Is(errB, io.EOF) && !errors.Is(errB, io.ErrUnexpectedEOF) {
			return false, logging.Wrap(errB, "read target asset for comparison")
		}
		if nA != nB || !bytes.Equal(bufA[:nA], bufB[:nB]) {
			return false, nil
		}
		if errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF) {
			return errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF), nil
		}
	}
}

// MigrateFlat 将根目录的历史扁平资源迁移到 <hash[:2]>/<hash><ext> 分片路径。
func (a *Assets) MigrateFlat(ctx context.Context, oldPath, mime string, source ...string) (step AssetMigrationStep, err error) {
	_, span := logging.Start(ctx, "infrastructure.migrate_flat_asset")
	defer span.End(&err)
	if !IsFlatAssetPath(oldPath) {
		return AssetMigrationStep{Skipped: true}, nil
	}
	root, err := a.root()
	if err != nil {
		return step, err
	}
	defer root.Close()
	info, statErr := root.Lstat(oldPath)
	if errors.Is(statErr, fs.ErrNotExist) {
		target, ok := ShardedAssetPath(oldPath)
		if !ok {
			return AssetMigrationStep{Skipped: true}, nil
		}
		if e := validateAssetPath(root, target); e == nil {
			return AssetMigrationStep{TargetPath: target}, nil
		} else if errors.Is(e, fs.ErrNotExist) {
			return AssetMigrationStep{Skipped: true}, nil
		} else {
			return step, e
		}
	}
	if statErr != nil {
		return step, logging.Wrap(statErr, "inspect legacy resource file")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return step, logging.WithStack(errors.New("legacy resource is not an ordinary file"))
	}
	target, ok := ShardedAssetPath(oldPath)
	if !ok {
		hash, hashErr := hashAssetFile(ctx, root, oldPath)
		if hashErr != nil {
			return step, hashErr
		}
		ext, _ := sanitizeAssetExtension(oldPath)
		if ext != "" {
			ext = "." + strings.ToLower(ext)
		} else {
			ext = resolveAssetExtension(mime, source...)
		}
		target = hash[:2] + "/" + hash + ext
	}
	if err = ensureShardDir(root, target[:2]); err != nil {
		return step, err
	}
	targetInfo, targetErr := root.Lstat(target)
	if errors.Is(targetErr, fs.ErrNotExist) {
		if err = ctx.Err(); err != nil {
			return step, logging.WithStack(err)
		}
		if err = root.Rename(oldPath, target); err != nil {
			return step, logging.Wrap(err, "move legacy resource into shard directory")
		}
		return AssetMigrationStep{TargetPath: target, Moved: true}, nil
	}
	if targetErr != nil {
		return step, logging.Wrap(targetErr, "inspect sharded resource target")
	}
	if targetInfo.Mode()&os.ModeSymlink != 0 || !targetInfo.Mode().IsRegular() {
		return step, logging.WithStack(errors.New("sharded resource target is not an ordinary file"))
	}
	same, err := assetFilesEqual(ctx, root, oldPath, target)
	if err != nil {
		return step, err
	}
	if !same {
		return AssetMigrationStep{Skipped: true, Conflict: true}, nil
	}
	return AssetMigrationStep{TargetPath: target, NeedCleanOld: true}, nil
}

// RollbackFlatMove 在数据库路径更新失败时尝试将已移入分片目录的文件移回原扁平路径。
func (a *Assets) RollbackFlatMove(ctx context.Context, shardedPath, flatPath string) (err error) {
	_, span := logging.Start(ctx, "infrastructure.rollback_flat_asset_move")
	defer span.End(&err)
	if !IsFlatAssetPath(flatPath) {
		return logging.WithStack(errors.New("invalid rollback flat resource path"))
	}
	root, err := a.root()
	if err != nil {
		return err
	}
	defer root.Close()
	if err = validateAssetPath(root, shardedPath); err != nil {
		return err
	}
	if _, e := root.Lstat(flatPath); e == nil {
		return logging.WithStack(errors.New("rollback destination already exists"))
	} else if !errors.Is(e, fs.ErrNotExist) {
		return logging.Wrap(e, "inspect rollback destination")
	}
	return logging.Wrap(root.Rename(shardedPath, flatPath), "rollback moved resource file")
}

// RemoveFlatDuplicate 在数据库已指向同内容分片文件后删除冗余的根目录旧文件。
func (a *Assets) RemoveFlatDuplicate(ctx context.Context, oldPath string) (removed bool, err error) {
	_, span := logging.Start(ctx, "infrastructure.remove_flat_duplicate_asset")
	defer span.End(&err)
	if !IsFlatAssetPath(oldPath) {
		return false, logging.WithStack(errors.New("invalid duplicate resource path"))
	}
	root, err := a.root()
	if err != nil {
		return false, err
	}
	defer root.Close()
	info, err := root.Lstat(oldPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, logging.Wrap(err, "inspect duplicate legacy resource")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false, logging.WithStack(errors.New("duplicate legacy resource is not an ordinary file"))
	}
	if err = root.Remove(oldPath); err != nil {
		return false, logging.Wrap(err, "remove duplicate legacy resource")
	}
	return true, nil
}

type AssetReader struct{ root *os.Root }

func (a *Assets) OpenReader(ctx context.Context) (reader *AssetReader, err error) {
	_, span := logging.Start(ctx, "infrastructure.open_asset_reader")
	defer span.End(&err)
	root, err := a.root()
	if err != nil {
		return nil, err
	}
	return &AssetReader{root: root}, nil
}

func (r *AssetReader) Close() error {
	if r == nil || r.root == nil {
		return nil
	}
	return logging.Wrap(r.root.Close(), "close resource directory")
}

func validateAssetPath(root *os.Root, name string) error {
	if !fs.ValidPath(name) || strings.Contains(name, "\\") {
		return logging.WithStack(errors.New("invalid resource file name"))
	}
	// 兼容 Rust 的分层资源路径；每一级都拒绝隐藏路径和符号链接。
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ".") {
			return logging.WithStack(errors.New("invalid resource file name"))
		}
		info, e := root.Lstat(strings.Join(parts[:i+1], "/"))
		if e != nil {
			return logging.Wrap(e, "inspect resource path")
		}
		if info.Mode()&os.ModeSymlink != 0 || (i < len(parts)-1 && !info.IsDir()) {
			return logging.WithStack(errors.New("resource path contains a symbolic link or non-directory"))
		}
	}
	info, err := root.Lstat(name)
	if err != nil {
		return logging.Wrap(err, "inspect resource file")
	}
	if !info.Mode().IsRegular() {
		return logging.WithStack(errors.New("resource is not an ordinary file"))
	}
	return nil
}

func (r *AssetReader) Check(name string) error {
	return validateAssetPath(r.root, name)
}

func (r *AssetReader) Open(name string) (*os.File, error) {
	if err := validateAssetPath(r.root, name); err != nil {
		return nil, err
	}
	file, err := r.root.Open(name)
	return file, logging.Wrap(err, "open resource file")
}

func (a *Assets) Open(ctx context.Context, name string) (file *os.File, err error) {
	_, span := logging.Start(ctx, "infrastructure.open_asset")
	defer span.End(&err)
	root, err := a.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err = validateAssetPath(root, name); err != nil {
		return nil, err
	}
	file, err = root.Open(name)
	return file, logging.Wrap(err, "open resource file")
}
func (a *Assets) Temp(ctx context.Context, extension string) (file *os.File, err error) {
	_, span := logging.Start(ctx, "infrastructure.create_export_file")
	defer span.End(&err)
	root, err := a.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	file, err = root.OpenFile(".export-"+rand.Text()+extension, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	return file, logging.Wrap(err, "create export temporary file")
}
func (a *Assets) RemoveTemp(ctx context.Context, file *os.File) (err error) {
	_, span := logging.Start(ctx, "infrastructure.remove_export_file")
	defer span.End(&err)
	name := filepath.Base(file.Name())
	closeErr := file.Close()
	if !strings.HasPrefix(name, ".export-") {
		return logging.WithStack(errors.New("invalid export temporary file name"))
	}
	root, err := a.root()
	if err != nil {
		return errors.Join(err, logging.Wrap(closeErr, "close export temporary file"))
	}
	defer root.Close()
	return logging.Wrap(errors.Join(closeErr, root.Remove(name)), "remove export temporary file")
}
func (a *Assets) Scan(ctx context.Context) (items []AssetFile, err error) {
	_, span := logging.Start(ctx, "infrastructure.scan_assets")
	defer span.End(&err)
	root, err := a.root()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	items = []AssetFile{}
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		if entry.Type()&os.ModeSymlink != 0 || entry.IsDir() {
			return nil
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		items = append(items, AssetFile{path, info.Size(), info.ModTime().UTC(), strings.HasPrefix(entry.Name(), ".export-") || strings.HasPrefix(entry.Name(), ".download-") || strings.HasPrefix(path, ".tmp/")})
		return nil
	})
	return items, logging.Wrap(err, "scan resource files")
}
func (a *Assets) RemoveUnreferenced(ctx context.Context, name string, olderThan time.Time) (removed bool, err error) {
	_, span := logging.Start(ctx, "infrastructure.remove_unreferenced_asset")
	defer span.End(&err)
	if !fs.ValidPath(name) || name == "." {
		return false, logging.WithStack(fmt.Errorf("invalid resource cleanup path"))
	}
	root, err := a.root()
	if err != nil {
		return false, err
	}
	defer root.Close()
	// 每个路径分量均拒绝符号链接；删除前重新检查类型和时间。
	parts := strings.Split(name, "/")
	for i := range parts {
		info, e := root.Lstat(strings.Join(parts[:i+1], "/"))
		if errors.Is(e, fs.ErrNotExist) {
			return false, nil
		}
		if e != nil {
			return false, logging.Wrap(e, "inspect cleanup path")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return false, nil
		}
		if i == len(parts)-1 && (!info.Mode().IsRegular() || !info.ModTime().Before(olderThan)) {
			return false, nil
		}
	}
	err = root.Remove(name)
	return err == nil, logging.Wrap(err, "remove unreferenced resource file")
}
