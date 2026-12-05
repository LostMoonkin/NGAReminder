package repository

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"gorm.io/gorm"
	"ngareminder/service/internal/logging"
)

func TestSQLFilesPreserveErrorsAndOmitParameters(t *testing.T) {
	if slowSQLThreshold != 100*time.Millisecond {
		t.Fatalf("unexpected default slowSQLThreshold: %v", slowSQLThreshold)
	}
	prevThreshold := slowSQLThreshold
	slowSQLThreshold = time.Hour
	t.Cleanup(func() { slowSQLThreshold = prevThreshold })

	var stdout bytes.Buffer
	log := logging.NewConsole(&stdout)
	dir := t.TempDir()
	if err := log.EnableFiles(filepath.Join(dir, "logs"), "UTC"); err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	ctx, span := logging.Start(log.WithContext(context.Background()), "test.sql_files")
	defer span.End(nil)
	store, err := Open(ctx, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	db := store.db.WithContext(ctx)
	if err := db.Exec("CREATE TABLE logging_probe (id INTEGER PRIMARY KEY, value TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO logging_probe VALUES (?, ?)", 1, "must-never-be-logged").Error; err != nil {
		t.Fatal(err)
	}
	var absent struct{ ID int }
	if err := db.Table("logging_probe").Where("id = ?", 2).First(&absent).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("expected missing record")
	}
	if strings.Contains(stdout.String(), "log_type=sql") {
		t.Fatal("successful or missing-record SQL leaked to stdout")
	}
	date := time.Now().UTC().Format(time.DateOnly)
	sqlPath := filepath.Join(dir, "logs", "sql-"+date+".log")
	fastRaw, err := os.ReadFile(sqlPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(fastRaw) != 0 {
		t.Fatalf("info mode must not log fast successful SQL, got: %s", string(fastRaw))
	}

	// 慢查询（>= slowSQLThreshold）以 warn 写入 SQL 文件，不输出到 stdout。
	slowSQLThreshold = 0
	if err := db.Exec("SELECT 42").Error; err != nil {
		t.Fatal(err)
	}
	slowSQLThreshold = time.Hour
	if strings.Contains(stdout.String(), "SELECT 42") {
		t.Fatal("slow SQL leaked to stdout")
	}
	slowRaw, err := os.ReadFile(sqlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(slowRaw), "WRN Slow SQL query") || !strings.Contains(string(slowRaw), "SELECT 42") {
		t.Fatalf("slow SQL was not recorded as warning in SQL file: %s", string(slowRaw))
	}

	if err := db.Exec("INSERT INTO logging_probe VALUES (?, ?)", 1, "must-never-be-logged").Error; err == nil {
		t.Fatal("expected unique constraint failure")
	}
	raw, err := os.ReadFile(sqlPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{string(raw), stdout.String()} {
		if strings.Contains(text, "must-never-be-logged") {
			t.Fatal("SQL bound parameter was logged")
		}
		for _, value := range []string{"ERR SQL query failed", "trace_id=" + span.TraceID, "causes=", "stack=", "duration_ms=", "rows="} {
			if !strings.Contains(text, value) {
				t.Fatalf("SQL error lost %s", value)
			}
		}
	}

	// 开启 debug 后记录快速 SQL，Quiet 仍静默。
	debugCtx := logging.WithLevel(ctx, zerolog.DebugLevel)
	if err := store.db.WithContext(debugCtx).Exec("INSERT INTO logging_probe VALUES (?, ?)", 2, "must-never-be-logged").Error; err != nil {
		t.Fatal(err)
	}
	debugRaw, err := os.ReadFile(sqlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(debugRaw), "VALUES (?, ?)") || !strings.Contains(string(debugRaw), "DBG") {
		t.Fatalf("debug mode omitted fast parameterized SQL: %s", string(debugRaw))
	}
	before := len(debugRaw)
	if err := store.db.WithContext(logging.Quiet(debugCtx)).Exec("SELECT 1").Error; err != nil {
		t.Fatal(err)
	}
	quiet, err := os.ReadFile(sqlPath)
	if err != nil || len(quiet) != before {
		t.Fatal("quiet background query wrote SQL logs")
	}
}
