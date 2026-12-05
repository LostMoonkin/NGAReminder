package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestConsoleLogsPreserveFieldsAndRedaction(t *testing.T) {
	var output bytes.Buffer
	log := NewConsole(&output)
	log.SetLevel(zerolog.DebugLevel)
	log.SetSecrets("fake-secret", ":")
	ctx, span := Start(log.WithContext(context.Background()), "test.console")
	zerolog.Ctx(ctx).Info().Str("event", "server_started").Str("listen_address", "127.0.0.1:8989").Msg("HTTP server started")
	err := WithStack(errors.New("credential fake-secret: rejected"))
	Error(ctx, err, "request failed", zerolog.ErrorLevel)
	span.End(&err)

	text := output.String()
	if strings.Contains(text, "fake-secret") || strings.Contains(text, "\x1b[") {
		t.Fatalf("console output contains a credential or ANSI escape: %s", text)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected four text events, got %d: %s", len(lines), text)
	}
	for _, line := range lines {
		if json.Valid([]byte(line)) || len(line) < 26 {
			t.Fatalf("expected a timestamped text event: %s", line)
		}
		if _, err := time.Parse("2006-01-02 15:04:05 -07:00", line[:26]); err != nil {
			t.Fatalf("console timestamp is missing its date, time, or offset: %s", line)
		}
		for _, field := range []string{"trace_id=" + span.TraceID, "span_id=" + span.ID, "parent_span_id=", "operation=test.console"} {
			if !strings.Contains(line, field) {
				t.Fatalf("console event lost %q: %s", field, line)
			}
		}
	}
	for _, value := range []string{"INF HTTP server started listen_address=127.0.0.1:8989", "event=server_started", "ERR request failed", `error="credential [REDACTED][REDACTED] rejected"`, "causes=", "stack=", "TestConsoleLogsPreserveFieldsAndRedaction", "logging_test.go", "line", "event=end", "result=error", "duration_ms="} {
		if !strings.Contains(text, value) {
			t.Fatalf("console output lost %q: %s", value, text)
		}
	}
}

func TestShortSecretsPreserveLogStructure(t *testing.T) {
	for _, secret := range []string{":", "1", `"`} {
		t.Run(secret, func(t *testing.T) {
			var output bytes.Buffer
			log := New(&output)
			log.SetSecrets(secret)
			l := log.With().Str("trace_id", "trace:1").Int("status", 201).Logger()
			Error(l.WithContext(context.Background()), WithStack(errors.New("credential "+secret)), "request failed", zerolog.ErrorLevel)
			var event map[string]any
			if err := json.Unmarshal(output.Bytes(), &event); err != nil {
				t.Fatalf("short tokens must not corrupt JSON: %v", err)
			}
			if event["trace_id"] != "trace:1" || event["status"] != float64(201) || event["level"] != "error" {
				t.Fatal("redaction modified trace fields, numbers, or log level")
			}
			if event["error"] != "credential [REDACTED]" || !strings.Contains(event["causes"].([]any)[0].(string), "[REDACTED]") {
				t.Fatal("credentials in errors were not redacted")
			}
		})
	}
}

func TestLogLevelFilteringCausesDedupAndReasonRedaction(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"debug", "debug"},
		{" INFO ", "info"},
		{"Warn", "warn"},
		{"ERROR", "error"},
	} {
		lvl, norm, err := ParseLevel(tc.raw)
		if err != nil || norm != tc.want || lvl == zerolog.NoLevel {
			t.Fatalf("ParseLevel(%q) = (%v, %q, %v)", tc.raw, lvl, norm, err)
		}
	}
	for _, bad := range []string{"", " ", "trace", "verbose"} {
		if _, _, err := ParseLevel(bad); err == nil {
			t.Fatalf("expected ParseLevel(%q) to fail", bad)
		}
	}

	var output bytes.Buffer
	log := New(&output)
	log.SetSecrets("secret-token")
	ctx, span := Start(log.WithContext(context.Background()), "test.root")
	zerolog.Ctx(ctx).Debug().Msg("hidden-debug")
	zerolog.Ctx(ctx).Warn().Str("reason", "secret-token rejected").Msg("warning-summary")
	err := Wrap(WithStack(errors.New("root failure")), "outer")
	Error(ctx, err, "boundary failure", zerolog.ErrorLevel)
	span.End(&err)

	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected only warn and error in info mode, got %d: %s", len(lines), output.String())
	}
	if strings.Contains(output.String(), "secret-token") {
		t.Fatalf("reason field was not redacted: %s", output.String())
	}
	var errEvent map[string]any
	if e := json.Unmarshal([]byte(lines[1]), &errEvent); e != nil {
		t.Fatal(e)
	}
	causesList, _ := errEvent["causes"].([]any)
	if len(causesList) != 2 || causesList[0] == causesList[1] {
		t.Fatalf("expected deduplicated causes, got %v", causesList)
	}

	// WithLevel 更新已存在 Span 上下文，Quiet 在 ErrorLevel 下不降级。
	output.Reset()
	log.SetLevel(zerolog.ErrorLevel)
	ctx2, span2 := Start(log.WithContext(context.Background()), "test.late_level")
	ctx2 = WithLevel(ctx2, zerolog.DebugLevel)
	zerolog.Ctx(ctx2).Debug().Msg("enabled-after-start")
	zerolog.Ctx(Quiet(ctx2)).Info().Msg("suppressed-by-quiet")
	span2.End(nil)
	errCtx := WithLevel(log.WithContext(context.Background()), zerolog.ErrorLevel)
	zerolog.Ctx(Quiet(errCtx)).Warn().Msg("must-stay-error")
	text := output.String()
	if !strings.Contains(text, "enabled-after-start") || !strings.Contains(text, `"event":"end"`) {
		t.Fatalf("WithLevel did not update span logger: %s", text)
	}
	if strings.Contains(text, "suppressed-by-quiet") || strings.Contains(text, "must-stay-error") {
		t.Fatalf("Quiet did not preserve warn/error filtering: %s", text)
	}
}
