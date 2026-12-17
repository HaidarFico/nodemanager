package logger

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/EdgeNet-project/nodemanager/internal/config"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

type Logger struct {
	zapLogger *zap.Logger
	queue     chan LogEvent

	workerDone chan struct{}
	cancel     context.CancelFunc

	noop bool
}

func Init(cfg Config) (*Logger, error) {
	zapConfig := zap.NewProductionConfig()

	if cfg.Development {
		zapConfig = zap.NewDevelopmentConfig()
	}

	zapConfig.Level = zap.NewAtomicLevelAt(
		parseLevel(cfg.Level),
	)

	l, err := zapConfig.Build()
	if err != nil {
		return nil, err
	}

	return &Logger{
		zapLogger: l,
		queue:     make(chan LogEvent, cfg.BufferSize),
	}, nil
}

func NewNop() *Logger {
	return &Logger{
		zapLogger: zap.NewNop(),
		noop:      true,
	}
}

func (l *Logger) StartWorker(ctx context.Context, cfg *config.Config) error {
	if l.workerDone != nil {
		return fmt.Errorf("worker already started")
	}

	workerCtx, cancel := context.WithCancel(ctx)

	l.cancel = cancel
	l.workerDone = make(chan struct{})

	worker, err := NewWorkerFromConfig(cfg)
	if err != nil {
		return errors.New("Failed to create worker")
	}
	go func() {
		defer close(l.workerDone)
		worker.Run(workerCtx, l.queue)
	}()

	return nil
}

func (l *Logger) Shutdown() {
	if l.cancel == nil {
		return
	}

	l.cancel()
	<-l.workerDone
}

func (l *Logger) log(
	level zapcore.Level,
	message string,
	fields ...zap.Field,
) {
	if l == nil || l.noop || l.zapLogger == nil {
		return
	}

	ce := l.zapLogger.Check(level, message)
	if ce == nil {
		return
	}

	event := l.createEvent(level, message, fields...)

	select {
	case l.queue <- event:
	default:
		// Queue is full. Drop the event.
	}

	ce.Write(fields...)
}

func (l *Logger) Info(message string, fields ...zap.Field) {
	l.log(zapcore.InfoLevel, message, fields...)
}

func (l *Logger) Warn(message string, fields ...zap.Field) {
	l.log(zapcore.WarnLevel, message, fields...)
}

func (l *Logger) Error(message string, fields ...zap.Field) {
	l.log(zapcore.ErrorLevel, message, fields...)
}

func (l *Logger) Debug(message string, fields ...zap.Field) {
	l.log(zapcore.DebugLevel, message, fields...)
}

func (l *Logger) createEvent(
	level zapcore.Level,
	message string,
	fields ...zap.Field,
) LogEvent {
	encoder := zapcore.NewMapObjectEncoder()

	for _, field := range fields {
		field.AddTo(encoder)
	}

	return LogEvent{
		Timestamp: time.Now(),
		Level:     level.String(),
		Message:   message,
		Fields:    encoder.Fields,
		ID:        pseudo_uuid(),
	}
}

// Special case with the additional os exit
func (l *Logger) Fatal(message string, fields ...zap.Field) {
	event := l.createEvent(zapcore.FatalLevel, message, fields...)

	l.zapLogger.Error(message, fields...)

	ack := make(chan error, 1)
	event.Ack = ack

	l.queue <- event
	<-ack
	os.Exit(1)
}

func (l *Logger) Sync() error {
	return l.zapLogger.Sync()
}

func parseLevel(level string) zapcore.Level {
	switch level {
	case "debug":
		return zapcore.DebugLevel
	case "warn":
		return zapcore.WarnLevel
	case "error":
		return zapcore.ErrorLevel
	case "fatal":
		return zapcore.FatalLevel
	default:
		return zapcore.InfoLevel
	}
}

// Helper function for logging ID
func pseudo_uuid() (uuid string) {

	b := make([]byte, 16)
	_, err := rand.Read(b)
	if err != nil {
		fmt.Println("Error: ", err)
		return
	}

	uuid = fmt.Sprintf("%X-%X-%X-%X-%X", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])

	return
}
