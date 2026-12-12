package logging

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const timestampFlags = log.Ldate | log.Ltime | log.Lmicroseconds

type DailyWriter struct {
	directory string
	clock     func() time.Time
	mu        sync.Mutex
	date      string
	file      *os.File
}

func NewDailyWriter(directory string) (*DailyWriter, error) {
	if directory == "" {
		return nil, fmt.Errorf("log directory is required")
	}
	if err := os.MkdirAll(directory, 0o750); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	return &DailyWriter{directory: directory, clock: time.Now}, nil
}

func (w *DailyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	date := w.clock().Format("2006-01-02")
	if w.file == nil || w.date != date {
		if w.file != nil {
			if err := w.file.Close(); err != nil {
				w.file = nil
				return 0, fmt.Errorf("close previous daily log: %w", err)
			}
			w.file = nil
		}
		path := filepath.Join(w.directory, "aaptha-"+date+".log")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, fmt.Errorf("open daily log: %w", err)
		}
		w.file, w.date = file, date
	}
	return w.file.Write(p)
}

func (w *DailyWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file, w.date = nil, ""
	return err
}

var state = struct {
	sync.RWMutex
	writer *DailyWriter
	logger *log.Logger
}{logger: log.New(os.Stderr, "", timestampFlags)}

func Init(directory string) error {
	if directory == "" {
		directory = os.Getenv("AAPTHA_LOG_DIR")
	}
	if directory == "" {
		directory = "logs"
	}
	writer, err := NewDailyWriter(directory)
	if err != nil {
		return err
	}
	if _, err := writer.Write(nil); err != nil {
		_ = writer.Close()
		return err
	}
	logger := log.New(writer, "", timestampFlags)

	state.Lock()
	previous := state.writer
	state.writer, state.logger = writer, logger
	state.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
	log.SetOutput(writer)
	log.SetFlags(timestampFlags)
	return nil
}

func Close() error {
	state.RLock()
	writer := state.writer
	state.RUnlock()
	if writer == nil {
		return nil
	}
	return writer.Close()
}

func Infof(format string, args ...any) { output("INFO "+format, args...) }

func Warnf(format string, args ...any) { output("WARN "+format, args...) }

func Errorf(format string, args ...any) {
	state.RLock()
	logger := state.logger
	state.RUnlock()
	_ = logger.Output(2, fmt.Sprintf("ERROR "+format, args...))
	for _, line := range strings.Split(strings.TrimSuffix(string(debug.Stack()), "\n"), "\n") {
		if line != "" {
			_ = logger.Output(2, "TRACE "+line)
		}
	}
}

func output(format string, args ...any) {
	state.RLock()
	logger := state.logger
	state.RUnlock()
	_ = logger.Output(2, fmt.Sprintf(format, args...))
}

// Writer adapts direct writers such as Gin's middleware to timestamped log lines.
func Writer() io.Writer {
	state.RLock()
	logger := state.logger
	state.RUnlock()
	return lineWriter{logger: logger}
}

type lineWriter struct{ logger *log.Logger }

func (w lineWriter) Write(p []byte) (int, error) {
	written := len(p)
	start := 0
	for i, value := range p {
		if value != '\n' {
			continue
		}
		if i > start {
			if err := w.logger.Output(2, string(p[start:i])); err != nil {
				return 0, err
			}
		}
		start = i + 1
	}
	if start < len(p) {
		if err := w.logger.Output(2, string(p[start:])); err != nil {
			return 0, err
		}
	}
	return written, nil
}
