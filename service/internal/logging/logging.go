package logging

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// Logger 统一脱敏和日志出口；业务代码从 context 取得原生 zerolog。
type Logger struct {
	zerolog.Logger
	writer *redactingWriter
	files  *dailyWriter
}

func New(out io.Writer) *Logger {
	w := &redactingWriter{out: out, replacements: strings.NewReplacer()}
	return &Logger{Logger: zerolog.New(w).Level(zerolog.InfoLevel).With().Timestamp().Logger(), writer: w}
}

// NewConsole 在结构化字段脱敏后输出文本，供命令行入口使用。
func NewConsole(out io.Writer) *Logger {
	return New(consoleWriter(out, nil))
}

func consoleWriter(out io.Writer, location *time.Location) zerolog.ConsoleWriter {
	return zerolog.ConsoleWriter{
		Out: out, NoColor: true, TimeFormat: "2006-01-02 15:04:05 -07:00",
		TimeLocation: location,
		FieldsOrder:  []string{"listen_address", "event", "operation", "trace_id", "span_id", "parent_span_id"},
	}
}

func (l *Logger) SetSecrets(secrets ...string) {
	pairs := make([]string, 0, len(secrets)*2)
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		pairs = append(pairs, secret, "[REDACTED]")
	}
	l.writer.mu.Lock()
	defer l.writer.mu.Unlock()
	l.writer.replacements = strings.NewReplacer(pairs...)
}

type redactingWriter struct {
	mu           sync.Mutex
	out          io.Writer
	replacements *strings.Replacer
}

func (w *redactingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// 只处理可能包含外部文本的字段，短 token 不能改写 JSON 标点、数字或关联 ID。
	decoder := json.NewDecoder(bytes.NewReader(p))
	decoder.UseNumber()
	var event map[string]any
	if err := decoder.Decode(&event); err != nil {
		return 0, err
	}
	for _, key := range []string{"message", "error", "causes", "reason"} {
		switch value := event[key].(type) {
		case string:
			event[key] = w.replacements.Replace(value)
		case []any:
			for i, item := range value {
				if text, ok := item.(string); ok {
					value[i] = w.replacements.Replace(text)
				}
			}
		}
	}
	encoded, err := json.Marshal(event)
	if err != nil {
		return 0, err
	}
	_, err = w.out.Write(append(encoded, '\n'))
	if err != nil {
		if files, ok := w.out.(*dailyWriter); ok {
			// 独立终端出口避免递归写入故障文件，并保留脱敏、调用链和完整错误栈。
			fallback := New(consoleWriter(files.console, files.location))
			fallback.writer.replacements = w.replacements
			fields := fallback.With()
			for _, key := range []string{"trace_id", "span_id", "parent_span_id", "operation"} {
				if value, ok := event[key].(string); ok {
					fields = fields.Str(key, value)
				}
			}
			logger := fields.Logger()
			Error(logger.WithContext(context.Background()), err, "Log file output failed", zerolog.ErrorLevel)
			return len(p), nil
		}
		return 0, err
	}
	return len(p), nil
}

type spanKey struct{}

// ParseLevel 校验并规范化日志级别（忽略大小写和首尾空白）。
func ParseLevel(raw string) (zerolog.Level, string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	switch normalized {
	case "debug":
		return zerolog.DebugLevel, normalized, nil
	case "info":
		return zerolog.InfoLevel, normalized, nil
	case "warn":
		return zerolog.WarnLevel, normalized, nil
	case "error":
		return zerolog.ErrorLevel, normalized, nil
	default:
		return zerolog.NoLevel, "", WithStack(errors.New("log_level must be one of debug, info, warn, error"))
	}
}

func (l *Logger) SetLevel(level zerolog.Level) {
	l.Logger = l.Logger.Level(level)
}

// WithLevel 同步更新 context 中的 logger 与当前 Span，确保后续派生 Span 与回退 SQL 日志使用新级别。
func WithLevel(ctx context.Context, level zerolog.Level) context.Context {
	if s, ok := ctx.Value(spanKey{}).(*Span); ok && s != nil {
		s.logger = s.logger.Level(level)
		return s.logger.WithContext(ctx)
	}
	l := zerolog.Ctx(ctx).Level(level)
	return l.WithContext(ctx)
}

// Quiet 仅用于后台轮询的只读检查；返回的错误仍由任务边界记录。
// 保留 warning/error（及更严格的当前级别），业务开始后使用原 context 建立调用链。
func Quiet(ctx context.Context) context.Context {
	if zerolog.Ctx(ctx).GetLevel() >= zerolog.WarnLevel {
		return ctx
	}
	l := zerolog.Ctx(ctx).Level(zerolog.WarnLevel)
	return l.WithContext(ctx)
}

type Span struct {
	TraceID string
	ID      string
	started time.Time
	logger  zerolog.Logger
}

func Start(ctx context.Context, operation string) (context.Context, *Span) {
	traceID, parentID := rand.Text(), ""
	if parent, ok := ctx.Value(spanKey{}).(*Span); ok {
		traceID, parentID = parent.TraceID, parent.ID
	}
	id := rand.Text()
	l := zerolog.Ctx(ctx).With().Reset().Str("trace_id", traceID).Str("span_id", id).
		Str("parent_span_id", parentID).Str("operation", operation).Logger()
	s := &Span{TraceID: traceID, ID: id, started: time.Now(), logger: l}
	l.Debug().Str("event", "start").Msg(operation)
	return l.WithContext(context.WithValue(ctx, spanKey{}, s)), s
}

func (s *Span) Elapsed() time.Duration {
	if s == nil {
		return 0
	}
	return time.Since(s.started)
}

// 直接 defer span.End(&err)，在返回时读取最终错误；panic 在最早的层捕获栈后继续传播。
func (s *Span) End(err *error) {
	result := "ok"
	if value := recover(); value != nil {
		failure := FromPanic(value)
		s.logger.Debug().Str("event", "end").Str("result", "panic").Dur("duration_ms", time.Since(s.started)).Msg("")
		panic(failure)
	}
	if err != nil && *err != nil {
		result = "error"
	}
	s.logger.Debug().Str("event", "end").Str("result", result).Dur("duration_ms", time.Since(s.started)).Msg("")
}

func TraceID(ctx context.Context) string {
	if s, ok := ctx.Value(spanKey{}).(*Span); ok {
		return s.TraceID
	}
	return ""
}

type frame struct {
	Function string `json:"func"`
	File     string `json:"file"`
	Line     int    `json:"line"`
}

type stackError struct {
	err   error
	stack []frame
}

func (e *stackError) Error() string { return e.err.Error() }
func (e *stackError) Unwrap() error { return e.err }

func captureStack() []frame {
	pcs := make([]uintptr, 32)
	for {
		n := runtime.Callers(3, pcs)
		if n < len(pcs) {
			pcs = pcs[:n]
			break
		}
		pcs = make([]uintptr, len(pcs)*2)
	}
	frames := runtime.CallersFrames(pcs)
	var result []frame
	for {
		f, more := frames.Next()
		result = append(result, frame{f.Function, f.File, f.Line})
		if !more {
			return result
		}
	}
}

func WithStack(err error) error {
	if err == nil {
		return nil
	}
	var existing *stackError
	if errors.As(err, &existing) {
		return err
	}
	return &stackError{err: err, stack: captureStack()}
}

func Wrap(err error, message string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", message, WithStack(err))
}

type panicError struct{ *stackError }

func FromPanic(value any) error {
	if existing, ok := value.(*panicError); ok {
		return existing
	}
	err, ok := value.(error)
	if !ok {
		err = fmt.Errorf("%v", value)
	}
	return &panicError{&stackError{err: fmt.Errorf("panic: %w", err), stack: captureStack()}}
}

func collectCauses(err error, out *[]string) {
	if err == nil {
		return
	}
	text := err.Error()
	if len(*out) == 0 || (*out)[len(*out)-1] != text {
		*out = append(*out, text)
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range joined.Unwrap() {
			collectCauses(child, out)
		}
		return
	}
	collectCauses(errors.Unwrap(err), out)
}

func causes(err error) []string {
	if err == nil {
		return nil
	}
	var result []string
	collectCauses(err, &result)
	return result
}

func Error(ctx context.Context, err error, message string, level zerolog.Level) {
	if err == nil {
		return
	}
	err = WithStack(err)
	var captured *stackError
	var panicFailure *panicError
	var stack []frame
	if errors.As(err, &panicFailure) {
		stack = panicFailure.stack
	} else if errors.As(err, &captured) {
		stack = captured.stack
	}
	zerolog.Ctx(ctx).WithLevel(level).Err(err).Strs("causes", causes(err)).Interface("stack", stack).Msg(message)
}

type errorWriter struct{ ctx context.Context }

func (w errorWriter) Write(p []byte) (int, error) {
	Error(w.ctx, WithStack(errors.New(strings.TrimSpace(string(p)))), "http.server", zerolog.ErrorLevel)
	return len(p), nil
}

func StandardErrors(ctx context.Context) io.Writer { return errorWriter{ctx} }
