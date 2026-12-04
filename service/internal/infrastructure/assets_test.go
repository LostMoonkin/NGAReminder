package infrastructure

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssetsSaveShardedLayout(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	assets := Assets{Path: dir}

	data := []byte("sharded-image-fixture")
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	want := hash[:2] + "/" + hash + ".png"

	got, err := assets.Save(ctx, data, "image/png", "https://img.nga.cn/pic.png")
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if got != want {
		t.Fatalf("Save returned %q, want %q", got, want)
	}
	savedBytes, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(want)))
	if err != nil || string(savedBytes) != string(data) {
		t.Fatalf("saved sharded asset mismatch: %q, err=%v", string(savedBytes), err)
	}
	// Saving identical bytes again deduplicates cleanly.
	again, err := assets.Save(ctx, data, "image/png", "https://img.nga.cn/another.png")
	if err != nil || again != want {
		t.Fatalf("deduplicated Save returned %q, err=%v; want %q", again, err, want)
	}
	// Temporary files must not remain in root.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".download-") {
			t.Fatalf("temporary file remained after Save: %s", entry.Name())
		}
	}

	// Symlink shard directory must be rejected.
	otherData := []byte("symlink-shard-target")
	otherSum := sha256.Sum256(otherData)
	otherHash := hex.EncodeToString(otherSum[:])
	outside := t.TempDir()
	if otherHash[:2] == hash[:2] {
		otherData = []byte("symlink-shard-target-alt-2")
		otherSum = sha256.Sum256(otherData)
		otherHash = hex.EncodeToString(otherSum[:])
	}
	if err = os.Symlink(outside, filepath.Join(dir, otherHash[:2])); err != nil {
		t.Fatal(err)
	}
	if _, err = assets.Save(ctx, otherData, "image/png", "https://img.nga.cn/bad.png"); err == nil {
		t.Fatal("Save accepted a symlink shard directory")
	}

	// Regular file occupying shard directory name must be rejected.
	fileBlockedData := []byte("file-occupied-shard-target")
	fileBlockedHash := hex.EncodeToString(sha256.New().Sum(nil))
	for i := 0; i < 100; i++ {
		cand := []byte(strings.Repeat("z", i+1) + "-file-shard")
		sum := sha256.Sum256(cand)
		h := hex.EncodeToString(sum[:])
		if h[:2] != hash[:2] && h[:2] != otherHash[:2] {
			fileBlockedData = cand
			fileBlockedHash = h
			break
		}
	}
	if err = os.WriteFile(filepath.Join(dir, fileBlockedHash[:2]), []byte("not-a-dir"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = assets.Save(ctx, fileBlockedData, "image/png", "https://img.nga.cn/file-blocked.png"); err == nil {
		t.Fatal("Save accepted a regular file as shard directory")
	}
}

func TestAssetsMigrateFlatCases(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	assets := Assets{Path: dir}

	// 1. Standard 64-hex flat file moves into shard directory.
	stdData := []byte("standard-flat-asset")
	stdSum := sha256.Sum256(stdData)
	stdHash := hex.EncodeToString(stdSum[:])
	stdOld := stdHash + ".jpg"
	stdWant := stdHash[:2] + "/" + stdOld
	if err := os.WriteFile(filepath.Join(dir, stdOld), stdData, 0600); err != nil {
		t.Fatal(err)
	}
	step, err := assets.MigrateFlat(ctx, stdOld, "image/jpeg", "https://img.nga.cn/a.jpg")
	if err != nil || !step.Moved || step.Skipped || step.TargetPath != stdWant {
		t.Fatalf("standard MigrateFlat = %+v, err=%v; want moved to %s", step, err, stdWant)
	}
	if _, err = os.Stat(filepath.Join(dir, stdOld)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("old flat file still exists: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(stdWant))); err != nil || string(got) != string(stdData) {
		t.Fatalf("moved file content mismatch: %q, err=%v", string(got), err)
	}

	// Rollback moves the sharded file back and re-migration moves it again.
	if err := assets.RollbackFlatMove(ctx, stdWant, stdOld); err != nil {
		t.Fatalf("RollbackFlatMove failed: %v", err)
	}
	if _, err = os.Stat(filepath.Join(dir, stdOld)); err != nil {
		t.Fatalf("rolled back file missing: %v", err)
	}
	step, err = assets.MigrateFlat(ctx, stdOld, "image/jpeg", "https://img.nga.cn/a.jpg")
	if err != nil || !step.Moved || step.TargetPath != stdWant {
		t.Fatalf("re-migration after rollback failed: %+v, err=%v", step, err)
	}

	// 2. Non-standard flat filename hashes content and normalizes extension.
	customData := []byte("custom-flat-image")
	customSum := sha256.Sum256(customData)
	customHash := hex.EncodeToString(customSum[:])
	customWant := customHash[:2] + "/" + customHash + ".png"
	if err := os.WriteFile(filepath.Join(dir, "legacy.PNG"), customData, 0600); err != nil {
		t.Fatal(err)
	}
	step, err = assets.MigrateFlat(ctx, "legacy.PNG", "application/octet-stream", "https://img.nga.cn/x")
	if err != nil || !step.Moved || step.TargetPath != customWant {
		t.Fatalf("non-standard MigrateFlat = %+v, err=%v; want %s", step, err, customWant)
	}

	// 3. Target already exists with identical content: requires clean old after DB update.
	dupData := []byte("duplicate-flat-asset")
	dupSum := sha256.Sum256(dupData)
	dupHash := hex.EncodeToString(dupSum[:])
	dupOld := dupHash + ".webp"
	dupWant := dupHash[:2] + "/" + dupOld
	if err := os.MkdirAll(filepath.Join(dir, dupHash[:2]), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, dupOld), dupData, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(dupWant)), dupData, 0600); err != nil {
		t.Fatal(err)
	}
	step, err = assets.MigrateFlat(ctx, dupOld, "image/webp")
	if err != nil || step.Moved || !step.NeedCleanOld || step.Skipped || step.TargetPath != dupWant {
		t.Fatalf("duplicate MigrateFlat = %+v, err=%v", step, err)
	}
	removed, err := assets.RemoveFlatDuplicate(ctx, dupOld)
	if err != nil || !removed {
		t.Fatalf("RemoveFlatDuplicate = %v, err=%v", removed, err)
	}
	if _, err = os.Stat(filepath.Join(dir, dupOld)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("duplicate old file was not removed: %v", err)
	}

	// 4. Target already exists with different content: conflict skip without overwrite.
	conflictOld := strings.Repeat("a", 64) + ".bin"
	conflictTarget := "aa/" + conflictOld
	if err := os.MkdirAll(filepath.Join(dir, "aa"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, conflictOld), []byte("old-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(conflictTarget)), []byte("different-bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	step, err = assets.MigrateFlat(ctx, conflictOld, "application/octet-stream")
	if err != nil || !step.Skipped || !step.Conflict {
		t.Fatalf("conflict MigrateFlat = %+v, err=%v; want conflict skip", step, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(conflictTarget))); err != nil || string(got) != "different-bytes" {
		t.Fatalf("conflict target was modified: %q, err=%v", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, conflictOld)); err != nil || string(got) != "old-bytes" {
		t.Fatalf("conflict source was modified: %q, err=%v", string(got), err)
	}

	// 5. Interrupted migration recovery: source missing, sharded target already exists.
	resumedOld := strings.Repeat("b", 64) + ".png"
	resumedTarget := "bb/" + resumedOld
	if err := os.MkdirAll(filepath.Join(dir, "bb"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(resumedTarget)), []byte("already-moved"), 0600); err != nil {
		t.Fatal(err)
	}
	step, err = assets.MigrateFlat(ctx, resumedOld, "image/png")
	if err != nil || step.Moved || step.Skipped || step.TargetPath != resumedTarget {
		t.Fatalf("resumed MigrateFlat = %+v, err=%v; want target %s", step, err, resumedTarget)
	}

	// 6. Both source and target missing -> skipped cleanly.
	missingOld := strings.Repeat("c", 64) + ".png"
	step, err = assets.MigrateFlat(ctx, missingOld, "image/png")
	if err != nil || !step.Skipped || step.Conflict {
		t.Fatalf("missing MigrateFlat = %+v, err=%v; want skipped", step, err)
	}

	// 7. Symlink legacy file rejected.
	outside := filepath.Join(t.TempDir(), "secret.bin")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "symlink.png")); err != nil {
		t.Fatal(err)
	}
	if _, err := assets.MigrateFlat(ctx, "symlink.png", "image/png"); err == nil {
		t.Fatal("MigrateFlat accepted a symlink source file")
	}

	// 8. Non-standard filenames without valid extension fall back to MIME.
	noExtData := []byte("no-ext-legacy-image")
	noExtSum := sha256.Sum256(noExtData)
	noExtHash := hex.EncodeToString(noExtSum[:])
	noExtWant := noExtHash[:2] + "/" + noExtHash + ".jpg"
	if err := os.WriteFile(filepath.Join(dir, "legacy-no-ext"), noExtData, 0600); err != nil {
		t.Fatal(err)
	}
	step, err = assets.MigrateFlat(ctx, "legacy-no-ext", "image/jpeg")
	if err != nil || !step.Moved || step.TargetPath != noExtWant {
		t.Fatalf("no-ext MIME fallback MigrateFlat = %+v, err=%v; want %s", step, err, noExtWant)
	}

	specialExtData := []byte("special-ext-legacy-image")
	specialExtSum := sha256.Sum256(specialExtData)
	specialExtHash := hex.EncodeToString(specialExtSum[:])
	specialExtWant := specialExtHash[:2] + "/" + specialExtHash + ".png"
	if err := os.WriteFile(filepath.Join(dir, "legacy.---"), specialExtData, 0600); err != nil {
		t.Fatal(err)
	}
	step, err = assets.MigrateFlat(ctx, "legacy.---", "image/png")
	if err != nil || !step.Moved || step.TargetPath != specialExtWant {
		t.Fatalf("special-ext MIME fallback MigrateFlat = %+v, err=%v; want %s", step, err, specialExtWant)
	}
}
