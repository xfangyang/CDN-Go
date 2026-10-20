package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

type reviewService struct {
	Directory   string            `json:"directory"`
	Command     string            `json:"command"`
	Args        []string          `json:"args"`
	Environment map[string]string `json:"environment"`
}

// Save only fixture-owned configuration, never the operator's inherited environment.
func (f *fixture) recordReviewService(name, directory string, env []string, command string, args []string) {
	if !f.preserveDatabases || (filepath.Base(command) != "cdn-master" && filepath.Base(command) != "cdn-license") {
		return
	}
	if f.reviewServices == nil {
		f.reviewServices = make(map[string]reviewService)
	}
	owned := make(map[string]string)
	for _, value := range env {
		key, data, found := strings.Cut(value, "=")
		if found && (strings.HasPrefix(key, "CDN_MASTER_") || strings.HasPrefix(key, "CDN_LICENSE_") || key == "AUDIT_ARCHIVE_DIR") {
			owned[key] = data
		}
	}
	f.reviewServices[name] = reviewService{Directory: directory, Command: command, Args: append([]string{}, args...), Environment: owned}
}

func (f *fixture) saveReviewState() error {
	state := struct {
		Schema     int                      `json:"schema"`
		RunID      string                   `json:"runId"`
		Containers []string                 `json:"containers"`
		Databases  []string                 `json:"databases"`
		Services   map[string]reviewService `json:"services"`
	}{1, f.runID, f.containers, []string{"cdn_go_e2e", "cdn_go_e2e_license"}, f.reviewServices}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(f.temp, "reuse.json"), raw, 0600); err != nil {
		return err
	}
	if f.runtime != "" {
		raw, err = os.ReadFile(f.runtime)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil {
			return os.WriteFile(filepath.Join(f.temp, "runtime.json"), raw, 0600)
		}
	}
	return nil
}
