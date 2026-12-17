// Copyright © 2026 Harness Inc.
// SPDX-License-Identifier: Apache-2.0

package upload

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/harness/cli/v3/pkg/hlog"
)

const (
	telemetryFileEnv = "HARNESS_COVERAGE_TELEMETRY_FILE"
	// Keeps the marker well under the 64 KiB the lite-engine reader accepts.
	maxTelemetryTargets = 100
)

// telemetryMarker is read by the CI addon and lite-engine and forwarded to
// ci_built; keep the JSON keys in sync with them.
type telemetryMarker struct {
	Uploaded bool              `json:"uploaded"`
	Targets  []telemetryTarget `json:"targets"`
}

type telemetryTarget struct {
	Provider    string `json:"provider"`
	Owner       string `json:"owner"`
	Identifier  string `json:"identifier"`
	Commit      string `json:"commit"`
	ReportCount int    `json:"report_count"`
	UploadedAt  int64  `json:"uploaded_at"`
}

func (t telemetryTarget) sameRepoCommit(o telemetryTarget) bool {
	return t.Provider == o.Provider && t.Owner == o.Owner && t.Identifier == o.Identifier && t.Commit == o.Commit
}

// Best-effort: telemetry must never fail an upload.
func writeTelemetryMarker(params *uploadParams, uploaded int) {
	path := strings.TrimSpace(os.Getenv(telemetryFileEnv))
	if path == "" || uploaded < 1 {
		return
	}
	if !filepath.IsAbs(path) {
		hlog.Warn("failed to write coverage telemetry marker", "path", path, "err", "path must be absolute")
		return
	}
	m := telemetryMarker{Uploaded: true, Targets: previousTargets(path)}
	if !m.add(telemetryTarget{
		Provider:    strings.ToLower(params.provider),
		Owner:       params.owner,
		Identifier:  params.identifier,
		Commit:      params.commitID,
		ReportCount: uploaded,
		UploadedAt:  time.Now().UnixMilli(),
	}) {
		hlog.Warn("coverage telemetry marker is full, not recording this upload", "path", path, "max_targets", maxTelemetryTargets)
		return
	}
	if err := writeMarkerFile(path, m); err != nil {
		hlog.Warn("failed to write coverage telemetry marker", "path", path, "err", err)
	}
}

func (m *telemetryMarker) add(t telemetryTarget) bool {
	for i := range m.Targets {
		if m.Targets[i].sameRepoCommit(t) {
			m.Targets[i].ReportCount += t.ReportCount
			m.Targets[i].UploadedAt = max(m.Targets[i].UploadedAt, t.UploadedAt)
			return true
		}
	}
	if len(m.Targets) >= maxTelemetryTargets {
		return false
	}
	m.Targets = append(m.Targets, t)
	return true
}

func previousTargets(path string) []telemetryTarget {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var prev telemetryMarker
	if json.Unmarshal(data, &prev) != nil {
		return nil
	}
	var valid telemetryMarker
	for _, t := range prev.Targets {
		if t.ReportCount > 0 {
			t.Provider = strings.ToLower(t.Provider)
			valid.add(t)
		}
	}
	return valid.Targets
}

func writeMarkerFile(path string, m telemetryMarker) error {
	payload, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".coverage-telemetry-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// The CLI runs as root in the step container; the addon/lite-engine reads as another user.
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
