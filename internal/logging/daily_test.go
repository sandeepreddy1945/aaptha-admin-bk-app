package logging

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestDailyWriterAppendsAndRotatesByDate(t *testing.T) {
	directory := t.TempDir()
	current := time.Date(2026, time.December, 1, 23, 59, 0, 0, time.UTC)
	writer, err := NewDailyWriter(directory)
	if err != nil {
		t.Fatalf("NewDailyWriter() error = %v", err)
	}
	writer.clock = func() time.Time { return current }
	logger := log.New(writer, "", timestampFlags)
	logger.Print("first day")

	current = current.Add(2 * time.Minute)
	logger.Print("second day")
	if err := writer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	firstPath := filepath.Join(directory, "aaptha-2026-12-01.log")
	secondPath := filepath.Join(directory, "aaptha-2026-12-02.log")
	first, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatalf("read first daily file: %v", err)
	}
	second, err := os.ReadFile(secondPath)
	if err != nil {
		t.Fatalf("read second daily file: %v", err)
	}
	timestamp := regexp.MustCompile(`(?m)^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}\.\d{6} `)
	if !timestamp.Match(first) || !strings.Contains(string(first), "first day") {
		t.Fatalf("first log lacks timestamp or entry: %q", first)
	}
	if !timestamp.Match(second) || !strings.Contains(string(second), "second day") {
		t.Fatalf("second log lacks timestamp or entry: %q", second)
	}

	appendWriter, err := NewDailyWriter(directory)
	if err != nil {
		t.Fatalf("NewDailyWriter() for append error = %v", err)
	}
	appendWriter.clock = func() time.Time { return current }
	if _, err := appendWriter.Write([]byte("appended\n")); err != nil {
		t.Fatalf("append daily log: %v", err)
	}
	if err := appendWriter.Close(); err != nil {
		t.Fatalf("Close() after append error = %v", err)
	}
	second, err = os.ReadFile(secondPath)
	if err != nil {
		t.Fatalf("read appended daily file: %v", err)
	}
	if !strings.Contains(string(second), "second day\nappended\n") {
		t.Fatalf("daily file was not appended: %q", second)
	}
}

func TestErrorfWritesErrorAndStackTrace(t *testing.T) {
	directory := t.TempDir()
	if err := Init(directory); err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	defer Close()

	Errorf("database request failed: %v", errors.New("connection refused"))
	path := filepath.Join(directory, "aaptha-"+time.Now().Format("2006-01-02")+".log")
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read error log: %v", err)
	}
	if !strings.Contains(string(contents), "ERROR database request failed: connection refused") {
		t.Fatalf("error message missing from log: %q", contents)
	}
	if !strings.Contains(string(contents), "TRACE goroutine") {
		t.Fatalf("stack trace missing from log: %q", contents)
	}
}
