package config

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"ngareminder/service/internal/logging"
)

const (
	DefaultMaxDownloadBytes     int64 = 10 * 1024 * 1024
	DefaultAsyncExportThreshold int64 = 10000
	DefaultExportRetentionDays  int   = 7
)

type Config struct {
	MaxDownloadBytes     int64  `json:"max_download_bytes"`
	AsyncExportThreshold int64  `json:"async_export_threshold"`
	ExportRetentionDays  int    `json:"export_retention_days"`
	StoreRawPayload      bool   `json:"store_raw_payload"`
	ListenAddress        string `json:"listen_address"`
	DatabasePath         string `json:"database_path"`
	AssetsPath           string `json:"assets_path"`
	LogsPath             string `json:"logs_path"`
	LogLevel             string `json:"log_level"`
	APIToken             string `json:"api_token"`
	EncryptionKey        string `json:"encryption_key"`
	Timezone             string `json:"timezone"`
	NGAUserAgent         string `json:"nga_user_agent"`
	BackgroundEnabled    bool   `json:"background_enabled"`
}

// Public 是管理页/API 的允许字段；新增凭据不会因序列化 Config 而泄露。
type Public struct {
	MaxDownloadBytes     int64  `json:"max_download_bytes"`
	AsyncExportThreshold int64  `json:"async_export_threshold"`
	ExportRetentionDays  int    `json:"export_retention_days"`
	StoreRawPayload      bool   `json:"store_raw_payload"`
	ListenAddress        string `json:"listen_address"`
	DatabasePath         string `json:"database_path"`
	AssetsPath           string `json:"assets_path"`
	LogsPath             string `json:"logs_path"`
	LogLevel             string `json:"log_level"`
	Timezone             string `json:"timezone"`
	BackgroundEnabled    bool   `json:"background_enabled"`
}

func (c Config) Public() Public {
	threshold := c.AsyncExportThreshold
	if threshold <= 0 {
		threshold = DefaultAsyncExportThreshold
	}
	retention := c.ExportRetentionDays
	if retention <= 0 {
		retention = DefaultExportRetentionDays
	}
	level := strings.ToLower(strings.TrimSpace(c.LogLevel))
	if level == "" {
		level = "info"
	}
	return Public{
		ListenAddress:        c.ListenAddress,
		DatabasePath:         c.DatabasePath,
		AssetsPath:           c.AssetsPath,
		LogsPath:             c.LogsPath,
		LogLevel:             level,
		Timezone:             c.Timezone,
		BackgroundEnabled:    c.BackgroundEnabled,
		MaxDownloadBytes:     c.MaxDownloadBytes,
		AsyncExportThreshold: threshold,
		ExportRetentionDays:  retention,
		StoreRawPayload:      c.StoreRawPayload,
	}
}

func (c Config) Secrets() []string { return []string{c.APIToken, c.EncryptionKey} }

func Load(ctx context.Context, filename string) (cfg Config, err error) {
	_, span := logging.Start(ctx, "config.load")
	defer span.End(&err)
	cfg = Config{
		MaxDownloadBytes:     DefaultMaxDownloadBytes,
		AsyncExportThreshold: DefaultAsyncExportThreshold,
		ExportRetentionDays:  DefaultExportRetentionDays,
		ListenAddress:        "0.0.0.0:8989",
		DatabasePath:         "data/nga-reminder.db",
		AssetsPath:           "data/assets",
		LogsPath:             "data/logs",
		LogLevel:             "info",
		Timezone:             "Asia/Shanghai",
		NGAUserAgent:         "Mozilla/5.0 (compatible; NGA-Reminder/0.1)",
		BackgroundEnabled:    true,
	}
	base := "."
	if filename != "" {
		var file *os.File
		file, err = os.Open(filename)
		if err != nil {
			return cfg, logging.Wrap(err, "read configuration file")
		}
		defer file.Close()
		decoder := json.NewDecoder(file)
		if err = decoder.Decode(&cfg); err != nil {
			return cfg, logging.Wrap(err, "decode configuration file")
		}
		if err = decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
			return cfg, logging.WithStack(errors.New("configuration file must contain exactly one JSON object"))
		}
		err = nil
		base = filepath.Dir(filename)
	}
	for name, target := range map[string]*string{
		"LISTEN_ADDRESS": &cfg.ListenAddress, "DATABASE_PATH": &cfg.DatabasePath, "ASSETS_PATH": &cfg.AssetsPath,
		"LOGS_PATH":      &cfg.LogsPath,
		"LOG_LEVEL":      &cfg.LogLevel,
		"API_TOKEN":      &cfg.APIToken,
		"ENCRYPTION_KEY": &cfg.EncryptionKey, "TIMEZONE": &cfg.Timezone,
		"NGA_USER_AGENT": &cfg.NGAUserAgent,
	} {
		if value, ok := os.LookupEnv("NGA_REMINDER_" + name); ok {
			*target = value
		}
	}
	if value, ok := os.LookupEnv("NGA_REMINDER_BACKGROUND_ENABLED"); ok {
		cfg.BackgroundEnabled, err = strconv.ParseBool(value)
		if err != nil {
			return cfg, logging.WithStack(errors.New("NGA_REMINDER_BACKGROUND_ENABLED must be true or false"))
		}
	}
	if value, ok := os.LookupEnv("NGA_REMINDER_STORE_RAW_PAYLOAD"); ok {
		cfg.StoreRawPayload, err = strconv.ParseBool(value)
		if err != nil {
			return cfg, logging.WithStack(errors.New("NGA_REMINDER_STORE_RAW_PAYLOAD must be true or false"))
		}
	}
	if value, ok := os.LookupEnv("NGA_REMINDER_MAX_DOWNLOAD_BYTES"); ok {
		cfg.MaxDownloadBytes, err = strconv.ParseInt(value, 10, 64)
		if err != nil {
			return cfg, logging.WithStack(errors.New("NGA_REMINDER_MAX_DOWNLOAD_BYTES must be an integer"))
		}
	}
	if value, ok := os.LookupEnv("NGA_REMINDER_ASYNC_EXPORT_THRESHOLD"); ok {
		cfg.AsyncExportThreshold, err = strconv.ParseInt(value, 10, 64)
		if err != nil {
			return cfg, logging.WithStack(errors.New("NGA_REMINDER_ASYNC_EXPORT_THRESHOLD must be an integer"))
		}
	}
	if value, ok := os.LookupEnv("NGA_REMINDER_EXPORT_RETENTION_DAYS"); ok {
		cfg.ExportRetentionDays, err = strconv.Atoi(value)
		if err != nil {
			return cfg, logging.WithStack(errors.New("NGA_REMINDER_EXPORT_RETENTION_DAYS must be an integer"))
		}
	}
	if err = cfg.validate(); err != nil {
		return cfg, err
	}
	_, cfg.LogLevel, _ = logging.ParseLevel(cfg.LogLevel)
	for _, path := range []*string{&cfg.DatabasePath, &cfg.AssetsPath, &cfg.LogsPath} {
		if !filepath.IsAbs(*path) {
			*path = filepath.Join(base, *path)
		}
		*path, err = filepath.Abs(*path)
		if err != nil {
			return cfg, logging.Wrap(err, "resolve data paths")
		}
	}
	return cfg, nil
}

func (c Config) validate() error {
	if c.MaxDownloadBytes <= 0 || c.MaxDownloadBytes == int64(^uint64(0)>>1) {
		return logging.WithStack(errors.New("max_download_bytes must be positive and allow a one-byte overflow check"))
	}
	if c.AsyncExportThreshold <= 0 {
		return logging.WithStack(errors.New("async_export_threshold must be a positive integer"))
	}
	if c.ExportRetentionDays <= 0 {
		return logging.WithStack(errors.New("export_retention_days must be a positive integer"))
	}
	_, port, err := net.SplitHostPort(c.ListenAddress)
	if err != nil {
		return logging.WithStack(errors.New("listen_address must use the host:port format"))
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 0 || portNumber > 65535 {
		return logging.WithStack(errors.New("listen_address port must be between 0 and 65535"))
	}
	if c.DatabasePath == "" || c.DatabasePath == ":memory:" || c.AssetsPath == "" {
		return logging.WithStack(errors.New("database_path and assets_path must be non-empty local persistent paths"))
	}
	if strings.TrimSpace(c.LogsPath) == "" {
		return logging.WithStack(errors.New("logs_path must be a non-empty local directory"))
	}
	if _, _, err := logging.ParseLevel(c.LogLevel); err != nil {
		return err
	}
	if strings.TrimSpace(c.APIToken) == "" {
		return logging.WithStack(errors.New("api_token must not be empty or contain only whitespace"))
	}
	key, err := base64.StdEncoding.DecodeString(c.EncryptionKey)
	if err != nil || len(key) != 32 {
		return logging.WithStack(errors.New("encryption_key must be standard Base64 encoding of 32 bytes"))
	}
	if c.Timezone == "" {
		return logging.WithStack(errors.New("timezone must not be empty"))
	}
	if _, err = time.LoadLocation(c.Timezone); err != nil {
		return logging.Wrap(err, "invalid timezone")
	}
	return nil
}
