// Package history records every step locally: one JSONL log line per action
// plus a PNG screenshot per step. Nothing leaves the machine.
//
// Layout: ~/.local/share/yousjphone/runs/<YYYYMMDD-HHMMSS>/steps.jsonl
// and screenshots <step>-<tool>.png next to it.
package history

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultRunsDir returns ~/.local/share/yousjphone/runs.
func DefaultRunsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "yousjphone", "runs"), nil
}

// Run is one recording session.
type Run struct {
	Dir     string
	logPath string
	f       *os.File
	mu      sync.Mutex
	steps   int
}

// NewRun creates runs/<timestamp>/ and opens steps.jsonl inside it.
func NewRun(baseDir string) (*Run, error) {
	if baseDir == "" {
		var err error
		baseDir, err = DefaultRunsDir()
		if err != nil {
			return nil, err
		}
	}
	dir := filepath.Join(baseDir, time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.Create(filepath.Join(dir, "steps.jsonl"))
	if err != nil {
		return nil, err
	}
	return &Run{Dir: dir, logPath: f.Name(), f: f}, nil
}

// Log appends one JSON line: {ts, step, tool, params, result, ...extra}.
func (r *Run) Log(tool string, params map[string]any, result string, extra map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps++
	entry := map[string]any{
		"ts":     time.Now().Format(time.RFC3339),
		"step":   r.steps,
		"tool":   tool,
		"params": params,
		"result": result,
	}
	for k, v := range extra {
		entry[k] = v
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	if _, err := r.f.Write(append(raw, '\n')); err != nil {
		return err
	}
	return r.f.Sync()
}

// SaveScreenshot writes png bytes as <step>-<name>.png and returns its path.
func (r *Run) SaveScreenshot(name string, png []byte) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steps++
	p := filepath.Join(r.Dir, fmt.Sprintf("%03d-%s.png", r.steps, name))
	if err := os.WriteFile(p, png, 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// Steps returns how many log/screenshot entries have been recorded.
func (r *Run) Steps() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.steps
}

// Close closes the log file.
func (r *Run) Close() error { return r.f.Close() }
