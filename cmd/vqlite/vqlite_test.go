package vqlite

import (
	"flag"
	"io"
	"os"
	"strings"
	"testing"
)

func captureOutput(t *testing.T, fn func()) (string, string) {
	t.Helper()

	oldStdout := os.Stdout
	oldStderr := os.Stderr
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		t.Fatalf("stderr pipe: %v", err)
	}
	os.Stdout = stdoutWriter
	os.Stderr = stderrWriter

	fn()

	_ = stdoutWriter.Close()
	_ = stderrWriter.Close()
	stdoutBytes, _ := io.ReadAll(stdoutReader)
	stderrBytes, _ := io.ReadAll(stderrReader)
	os.Stdout = oldStdout
	os.Stderr = oldStderr
	return string(stdoutBytes), string(stderrBytes)
}

func TestRunVQlitePrintsUsageWithoutCommand(t *testing.T) {
	_, stderr := captureOutput(t, func() {
		RunVQlite([]string{"vqlite"})
	})

	if !strings.Contains(stderr, "Usage:") {
		t.Fatalf("stderr = %q, want usage", stderr)
	}
}

func TestRunVQliteUsesDefaultCommandForUnknownCommand(t *testing.T) {
	stdout, stderr := captureOutput(t, func() {
		RunVQlite([]string{"vqlite", "unknown"})
	})

	if !strings.Contains(stderr, "unknown command : unknown") {
		t.Fatalf("stderr = %q, want unknown command", stderr)
	}
	if !strings.Contains(stdout, "Usage:") {
		t.Fatalf("stdout = %q, want usage", stdout)
	}
}

func TestRunFormatFlags(t *testing.T) {
	cmd := &run{}
	flags := flag.NewFlagSet("vqlite", flag.ContinueOnError)
	cmd.formatFlags([]string{"vqlite", "run", "-host", "127.0.0.1", "-port", "9999"}, flags)

	if cmd.host != "127.0.0.1" || cmd.port != "9999" {
		t.Fatalf("run flags = host:%q port:%q", cmd.host, cmd.port)
	}
}

func TestTrainFormatFlags(t *testing.T) {
	cmd := &train{}
	flags := flag.NewFlagSet("vqlite", flag.ContinueOnError)
	cmd.formatFlags([]string{"vqlite", "train", "-segmentWorkDir", "/tmp/segment_1", "-numThreads", "4"}, flags)

	if cmd.segmentWorkDir != "/tmp/segment_1" || cmd.numThreads != 4 {
		t.Fatalf("train flags = dir:%q threads:%d", cmd.segmentWorkDir, cmd.numThreads)
	}
}

func TestTrainExecutePrintsUsageWithoutSegmentArgs(t *testing.T) {
	_, stderr := captureOutput(t, func() {
		(&train{}).execute([]string{"vqlite", "train"}, flag.NewFlagSet("vqlite", flag.ContinueOnError))
	})

	if !strings.Contains(stderr, "Usage:") {
		t.Fatalf("stderr = %q, want usage", stderr)
	}
}
