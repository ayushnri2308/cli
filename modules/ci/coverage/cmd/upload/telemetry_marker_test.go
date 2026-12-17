// Copyright © 2026 Harness Inc.
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

func TestWriteTelemetryMarker(t *testing.T) {
	params := &uploadParams{provider: "GitHub", owner: "o", identifier: "r", commitID: "abc"}
	path := filepath.Join(t.TempDir(), "sub", "m.json")

	t.Setenv(telemetryFileEnv, path)
	writeTelemetryMarker(params, 0)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("marker written with zero uploads")
	}

	t.Chdir(t.TempDir())
	t.Setenv(telemetryFileEnv, "relative.json")
	writeTelemetryMarker(params, 1)
	if _, err := os.Stat("relative.json"); err == nil {
		t.Fatal("marker written to relative path")
	}

	t.Setenv(telemetryFileEnv, path)
	writeTelemetryMarker(params, 2)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m telemetryMarker
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if !m.Uploaded || len(m.Targets) != 1 {
		t.Fatalf("unexpected marker %+v", m)
	}
	if got := m.Targets[0]; got.ReportCount != 2 || got.Provider != "github" || got.Owner != "o" ||
		got.Identifier != "r" || got.Commit != "abc" || got.UploadedAt == 0 {
		t.Fatalf("unexpected target %+v", got)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("marker mode = %v, want 0644 so the reader in another container can open it", info.Mode().Perm())
		}
	}
	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".coverage-telemetry-*.tmp"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v (err %v)", leftovers, err)
	}
}

func TestWriteTelemetryMarkerAccumulates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.json")
	t.Setenv(telemetryFileEnv, path)
	read := func() telemetryMarker {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var m telemetryMarker
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	writeTelemetryMarker(&uploadParams{provider: "github", owner: "o", identifier: "r", commitID: "a"}, 2)
	writeTelemetryMarker(&uploadParams{provider: "GitHub", owner: "o", identifier: "r", commitID: "b"}, 1)
	writeTelemetryMarker(&uploadParams{provider: "github", owner: "o", identifier: "r", commitID: "a"}, 4)
	m := read()
	if len(m.Targets) != 2 {
		t.Fatalf("want one target per repo commit, got %+v", m.Targets)
	}
	if a, b := m.Targets[0], m.Targets[1]; a.Commit != "a" || a.ReportCount != 6 || b.Commit != "b" || b.ReportCount != 1 {
		t.Fatalf("uploads of the same commit must merge and others stay separate: %+v", m.Targets)
	}
	if m.Targets[0].UploadedAt < m.Targets[1].UploadedAt {
		t.Fatalf("merged target must keep its latest upload time: %+v", m.Targets)
	}

	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeTelemetryMarker(&uploadParams{provider: "github"}, 1)
	if m := read(); len(m.Targets) != 1 || m.Targets[0].ReportCount != 1 {
		t.Fatalf("corrupt previous marker must be ignored: %+v", m)
	}
}

func TestWriteTelemetryMarkerNormalizesPreviousMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.json")
	t.Setenv(telemetryFileEnv, path)
	prev := `{"uploaded":true,"targets":[` +
		`{"provider":"GitHub","owner":"o","identifier":"r","commit":"a","report_count":1},` +
		`{"provider":"github","owner":"o","identifier":"r","commit":"a","report_count":2},` +
		`{"provider":"github","owner":"o","identifier":"r","commit":"zero","report_count":0},` +
		`{"provider":"github","owner":"o","identifier":"r","commit":"neg","report_count":-3}]}`
	if err := os.WriteFile(path, []byte(prev), 0o600); err != nil {
		t.Fatal(err)
	}

	writeTelemetryMarker(&uploadParams{provider: "github", owner: "o", identifier: "r", commitID: "a"}, 1)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m telemetryMarker
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Targets) != 1 || m.Targets[0].ReportCount != 4 {
		t.Fatalf("previous entries must be normalized and merged, invalid ones dropped: %+v", m.Targets)
	}
}

func TestWriteTelemetryMarkerCapsTargets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "m.json")
	t.Setenv(telemetryFileEnv, path)
	for i := 0; i <= maxTelemetryTargets; i++ {
		writeTelemetryMarker(&uploadParams{provider: "github", commitID: strconv.Itoa(i)}, 1)
	}
	writeTelemetryMarker(&uploadParams{provider: "github", commitID: "0"}, 1)

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m telemetryMarker
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Targets) != maxTelemetryTargets || m.Targets[0].ReportCount != 2 {
		t.Fatalf("full marker must drop new targets but still merge known ones: len=%d first=%+v", len(m.Targets), m.Targets[0])
	}
}
