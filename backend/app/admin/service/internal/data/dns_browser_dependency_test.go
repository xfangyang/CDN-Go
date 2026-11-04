//go:build integration && m402_review

package data

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type m402BrowserDependencies struct {
	DSN       string `json:"dsn"`
	KeyFile   string `json:"keyFile"`
	OwnerFile string `json:"ownerFile"`
	RunID     string `json:"runId"`
	StubURL   string `json:"stubURL"`
}

type m402BrowserContainer struct {
	RunID   string
	Address string
}

func inspectM402BrowserContainer(name string) (m402BrowserContainer, error) {
	label, err := exec.Command("docker", "inspect", "--format", `{{index .Config.Labels "cdn-go.e2e.run"}}`, name).Output()
	if err != nil {
		return m402BrowserContainer{}, errors.New("browser container owner inspection failed")
	}
	var address []byte
	if strings.HasSuffix(name, "-postgres") {
		address, err = exec.Command("docker", "port", name, "5432/tcp").Output()
		if err != nil {
			return m402BrowserContainer{}, errors.New("browser database endpoint inspection failed")
		}
	}
	return m402BrowserContainer{RunID: strings.TrimSpace(string(label)), Address: strings.TrimSpace(string(address))}, nil
}

func validateM402DailyBrowserDependencies(config m402BrowserDependencies, inspect func(string) (m402BrowserContainer, error)) error {
	fail := errors.New("daily DNS browser dependency ownership mismatch")
	if !regexp.MustCompile(`^[a-f0-9]{24}$`).MatchString(config.RunID) || !filepath.IsAbs(config.OwnerFile) || filepath.Base(config.OwnerFile) != "fixture-owner.json" {
		return fail
	}
	directory := filepath.Dir(config.OwnerFile)
	if filepath.Base(directory) != "browser-dns-"+config.RunID || config.KeyFile != filepath.Join(directory, "master-test-only-keys.json") {
		return fail
	}
	for _, path := range []string{config.OwnerFile, config.KeyFile} {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return fail
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != path {
			return fail
		}
	}
	var owner struct {
		RunID, ParentRunID, Suite, Directory, Database string
		Containers                                     []string
	}
	raw, err := os.ReadFile(config.OwnerFile)
	if err != nil || json.Unmarshal(raw, &owner) != nil || owner.RunID != config.RunID || !regexp.MustCompile(`^[a-f0-9]{24}$`).MatchString(owner.ParentRunID) || owner.Suite != "dns" || owner.Directory != directory || owner.Database != "cdn_go_e2e_dns" || len(owner.Containers) != 2 {
		return fail
	}
	dsn, err := url.Parse(config.DSN)
	if err != nil || dsn.Scheme != "postgres" || dsn.Hostname() != "127.0.0.1" || dsn.Port() == "" || dsn.Path != "/cdn_go_e2e_dns" || dsn.Fragment != "" {
		return fail
	}
	stub, err := url.Parse(config.StubURL)
	if err != nil || stub.Scheme != "http" || stub.Hostname() != "127.0.0.1" || stub.Port() == "" || stub.User != nil || stub.Path != "" || stub.RawQuery != "" || stub.Fragment != "" {
		return fail
	}
	for _, suffix := range []string{"postgres", "redis"} {
		name := "cdn-go-e2e-" + config.RunID + "-" + suffix
		if owner.Containers[0] != name && owner.Containers[1] != name {
			return fail
		}
		actual, err := inspect(name)
		if err != nil || actual.RunID != config.RunID || (suffix == "postgres" && actual.Address != dsn.Host) {
			return fail
		}
	}
	return nil
}

// M4-02 daily gate: a producer can only write its current run's fresh database and local fake provider.
func TestM402DailyBrowserDependencyOwnership(t *testing.T) {
	const runID = "aaaaaaaaaaaaaaaaaaaaaaaa"
	directory := filepath.Join(t.TempDir(), "browser-dns-"+runID)
	require.NoError(t, os.Mkdir(directory, 0700))
	directory, err := filepath.EvalSymlinks(directory)
	require.NoError(t, err)
	ownerFile := filepath.Join(directory, "fixture-owner.json")
	keyFile := filepath.Join(directory, "master-test-only-keys.json")
	owner := map[string]any{"runId": runID, "parentRunId": "bbbbbbbbbbbbbbbbbbbbbbbb", "suite": "dns", "directory": directory, "database": "cdn_go_e2e_dns", "containers": []string{"cdn-go-e2e-" + runID + "-postgres", "cdn-go-e2e-" + runID + "-redis"}}
	raw, err := json.Marshal(owner)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(ownerFile, raw, 0600))
	require.NoError(t, os.WriteFile(keyFile, []byte("FAKE keyring location only; not parsed by the ownership validator"), 0600))
	config := m402BrowserDependencies{DSN: "postgres://e2e:FAKE@127.0.0.1:15432/cdn_go_e2e_dns?sslmode=disable", KeyFile: keyFile, OwnerFile: ownerFile, RunID: runID, StubURL: "http://127.0.0.1:18007"}
	inspect := func(string) (m402BrowserContainer, error) {
		return m402BrowserContainer{RunID: runID, Address: "127.0.0.1:15432"}, nil
	}
	require.NoError(t, validateM402DailyBrowserDependencies(config, inspect))
	for _, kind := range []string{"history-database", "history-key", "foreign-run", "external-dns", "external-database", "foreign-label", "wrong-port"} {
		t.Run(kind, func(t *testing.T) {
			copy := config
			check := inspect
			switch kind {
			case "history-database":
				copy.DSN = strings.ReplaceAll(copy.DSN, "cdn_go_e2e_dns", "cdn_go_m402")
			case "history-key":
				copy.KeyFile = filepath.Join(directory, ".cache/review/M4-02-final/ui/master-test-only-keys.json")
			case "foreign-run":
				copy.RunID = "cccccccccccccccccccccccc"
			case "external-dns":
				copy.StubURL = "https://api.cloudflare.com"
			case "external-database":
				copy.DSN = strings.ReplaceAll(copy.DSN, "127.0.0.1", "192.0.2.1")
			case "foreign-label":
				check = func(string) (m402BrowserContainer, error) { return m402BrowserContainer{RunID: "other"}, nil }
			case "wrong-port":
				check = func(string) (m402BrowserContainer, error) {
					return m402BrowserContainer{RunID: runID, Address: "127.0.0.1:15433"}, nil
				}
			}
			require.Error(t, validateM402DailyBrowserDependencies(copy, check))
		})
	}
	require.NoError(t, os.Chmod(keyFile, 0644))
	require.Error(t, validateM402DailyBrowserDependencies(config, inspect))
	require.NoError(t, os.Chmod(keyFile, 0600))
	require.NoError(t, os.Remove(keyFile))
	require.NoError(t, os.Symlink(ownerFile, keyFile))
	require.Error(t, validateM402DailyBrowserDependencies(config, inspect))
}
