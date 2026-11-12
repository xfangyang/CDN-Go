package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Daily browser fixtures cannot reinterpret a retained milestone directory/database as a fresh run.
func TestBrowserDependencyOwnerNamespaces(t *testing.T) {
	const runID, parentID = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb"
	for _, suite := range []string{"scoped-monitor", "dns"} {
		t.Run(suite, func(t *testing.T) {
			directory := filepath.Join(t.TempDir(), "browser-"+suite+"-"+runID)
			owner := browserDependencyOwner{RunID: runID, ParentRunID: parentID, Suite: suite, Directory: directory, Database: "cdn_go_e2e_" + strings.ReplaceAll(suite, "-", "_"), Containers: []string{"cdn-go-e2e-" + runID + "-postgres"}}
			require.NoError(t, validateBrowserOwner(owner, directory, runID))
			for _, kind := range []string{"run", "parent", "path", "history", "container", "suite"} {
				t.Run(kind, func(t *testing.T) {
					copy := owner
					switch kind {
					case "run":
						copy.RunID = parentID
					case "parent":
						copy.ParentRunID = ""
					case "path":
						copy.Directory = filepath.Dir(directory)
					case "history":
						copy.Database = "cdn_go_m406_ui"
					case "container":
						copy.Containers = []string{"cdn-go-e2e-" + parentID + "-postgres"}
					case "suite":
						copy.Suite = "M4-02-final"
					}
					require.Error(t, validateBrowserOwner(copy, directory, runID))
				})
			}
		})
	}
}

func TestBrowserDependencyDefaultAlwaysPreparesBothSuites(t *testing.T) {
	for _, value := range []string{"", "all"} {
		suites, err := browserSuites(value)
		require.NoError(t, err)
		require.Equal(t, []string{"scoped-monitor", "dns"}, suites)
	}
	suites, err := browserSuites("none")
	require.NoError(t, err)
	require.Empty(t, suites)
	for _, value := range []string{"dns", "scoped-monitor"} {
		suites, err = browserSuites(value)
		require.NoError(t, err)
		require.Equal(t, []string{value}, suites)
	}
	_, err = browserSuites("M4-02-final")
	require.Error(t, err)
}

func TestBrowserDependencyInvalidSelectionStartsNothing(t *testing.T) {
	t.Setenv("CDN_E2E_BROWSER_SUITES", "M4-02-final")
	build := t.TempDir()
	marker := filepath.Join(build, "helper")
	require.NoError(t, os.WriteFile(marker, []byte("FAKE helper build directory must remain untouched"), 0600))
	require.ErrorContains(t, run(t.Context(), "not-a-repository", build), "must be all, dns, scoped-monitor, or none")
	require.FileExists(t, marker)
}

// Independent runtime identities are initialized from scratch, including the signing/keyring material.
func TestBrowserDependencyIndependentIdentityAndConfiguration(t *testing.T) {
	var fixtures []*fixture
	var environments [][]string
	for _, suite := range []string{"scoped-monitor", "dns"} {
		f := &fixture{temp: t.TempDir(), databaseName: "cdn_go_e2e_" + strings.ReplaceAll(suite, "-", "_"), licenseCenter: "https://127.0.0.1:18001", jwtSigningKey: "FAKE_JWT_" + suite}
		env, err := f.prepareMasterAuth(nil)
		require.NoError(t, err)
		require.NoError(t, f.writeMasterConfig(filepath.Join(f.temp, "config"), "FAKE_DSN_"+suite, "127.0.0.1:18002", "127.0.0.1:18003", "127.0.0.1:0"))
		config := readFixtureFile(t, filepath.Join(f.temp, "config/fixture.yaml"))
		require.Contains(t, config, f.licenseCenter)
		require.Contains(t, config, f.jwtSigningKey)
		require.NotContains(t, config, fakeSigningKey)
		fixtures = append(fixtures, f)
		environments = append(environments, env)
	}
	for _, name := range []string{"master-test-only-keys.json", "master-test-only-config-signing.pem", "master-test-only-file-url.key", "master-tls/test-only-ca.pem", "license-tls/test-only-ca.pem"} {
		require.NotEqual(t, readFixtureFile(t, filepath.Join(fixtures[0].temp, name)), readFixtureFile(t, filepath.Join(fixtures[1].temp, name)))
	}
	require.NotEqual(t, environments[0], environments[1])
	for _, name := range []string{"cdn_go_e2e", "cdn_go_e2e_dns", "cdn_go_e2e_scoped_monitor"} {
		require.True(t, validBrowserDatabase(name))
	}
	for _, name := range []string{"cdn_go_m402", "cdn_go_m406_ui", "cdn_go_e2e;DROP", "postgres"} {
		require.False(t, validBrowserDatabase(name))
		f := &fixture{databaseName: name}
		_, err := f.prepareDependencies(t.Context(), "not-an-executable", nil)
		require.ErrorContains(t, err, "invalid isolated browser database")
		require.Empty(t, f.containers)
	}
}

func TestBrowserDependencyESCertificateVerification(t *testing.T) {
	_, leaf, _, roots, err := browserESTLS()
	require.NoError(t, err)
	block, _ := pem.Decode(leaf)
	require.NotNil(t, block)
	certificate, err := x509.ParseCertificate(block.Bytes)
	require.NoError(t, err)
	for _, name := range []string{"localhost", "127.0.0.1", "es"} {
		_, err = certificate.Verify(x509.VerifyOptions{Roots: roots, DNSName: name})
		require.NoError(t, err)
	}
	_, err = certificate.Verify(x509.VerifyOptions{Roots: roots, DNSName: "outside.example.invalid"})
	require.Error(t, err)
	_, err = certificate.Verify(x509.VerifyOptions{Roots: x509.NewCertPool(), DNSName: "localhost"})
	require.Error(t, err)
	_, err = certificate.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
	require.NoError(t, err)
}

// Cleanup must fail closed on another run's resource, and keep its owner receipt for diagnosis.
func TestBrowserDependencyCleanupChecksLabelsAndFiles(t *testing.T) {
	const runID, parentID = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb"
	for _, foreign := range []bool{false, true} {
		t.Run(map[bool]string{false: "owned", true: "foreign"}[foreign], func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			require.NoError(t, err)
			commands := filepath.Join(root, "commands")
			require.NoError(t, os.Mkdir(commands, 0700))
			events := filepath.Join(root, "events")
			t.Setenv("E2E_BROWSER_CLEANUP_EVENTS", events)
			t.Setenv("E2E_BROWSER_CLEANUP_LABEL", runID)
			if foreign {
				t.Setenv("E2E_BROWSER_CLEANUP_LABEL", parentID)
			}
			script := "#!/bin/sh\nset -eu\ncase \"$1\" in\n inspect) printf '%s\\n' \"$E2E_BROWSER_CLEANUP_LABEL\";;\n rm) printf '%s\\n' \"$*\" >> \"$E2E_BROWSER_CLEANUP_EVENTS\";;\n *) exit 98;;\nesac\n"
			require.NoError(t, os.WriteFile(filepath.Join(commands, "docker"), []byte(script), 0700))
			t.Setenv("PATH", commands+string(os.PathListSeparator)+os.Getenv("PATH"))
			f := &fixture{runID: runID, temp: filepath.Join(root, "browser-dns-"+runID), databaseName: "cdn_go_e2e_dns", containers: []string{"cdn-go-e2e-" + runID + "-postgres"}}
			require.NoError(t, os.Mkdir(f.temp, 0700))
			require.NoError(t, f.writeBrowserOwner(parentID, "dns"))
			err = f.cleanup()
			if foreign {
				require.ErrorContains(t, err, "foreign container label")
				require.FileExists(t, filepath.Join(f.temp, "fixture-owner.json"))
				_, err = os.Stat(events)
				require.True(t, os.IsNotExist(err))
			} else {
				require.NoError(t, err)
				require.Contains(t, readFixtureFile(t, events), f.containers[0])
				require.NoDirExists(t, f.temp)
			}
		})
	}
}

func TestBrowserDependencyOwnerFileCannotBeReplacedBySymlink(t *testing.T) {
	const runID, parentID = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb"
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	f := &fixture{runID: runID, temp: filepath.Join(root, "browser-dns-"+runID), databaseName: "cdn_go_e2e_dns"}
	require.NoError(t, os.Mkdir(f.temp, 0700))
	require.NoError(t, f.writeBrowserOwner(parentID, "dns"))
	path := filepath.Join(f.temp, "fixture-owner.json")
	require.NoError(t, os.Rename(path, path+".original"))
	require.NoError(t, os.Symlink(path+".original", path))
	require.Error(t, f.refreshBrowserOwner())
	require.Error(t, privateBrowserJSON(path, map[string]string{"runId": runID}))
	require.FileExists(t, path+".original")
}

func TestBrowserDependencyParentKeepsRejectedChildReceipt(t *testing.T) {
	const runID, parentID = "aaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbb"
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	commands := filepath.Join(root, "commands")
	require.NoError(t, os.Mkdir(commands, 0700))
	script := "#!/bin/sh\nset -eu\n[ \"$1\" = inspect ] || exit 98\nprintf 'FAKE_FOREIGN_LABEL\\n'\n"
	require.NoError(t, os.WriteFile(filepath.Join(commands, "docker"), []byte(script), 0700))
	t.Setenv("PATH", commands+string(os.PathListSeparator)+os.Getenv("PATH"))
	parent := &fixture{temp: filepath.Join(root, "parent-run")}
	require.NoError(t, os.Mkdir(parent.temp, 0700))
	child := &fixture{runID: runID, temp: filepath.Join(parent.temp, "browser-dns-"+runID), databaseName: "cdn_go_e2e_dns", containers: []string{"cdn-go-e2e-" + runID + "-postgres"}}
	require.NoError(t, os.Mkdir(child.temp, 0700))
	require.NoError(t, child.writeBrowserOwner(parentID, "dns"))
	parent.dependencyFixtures = []*fixture{child}
	require.ErrorContains(t, parent.cleanup(), "foreign container label")
	require.FileExists(t, filepath.Join(child.temp, "fixture-owner.json"))
}

func TestBrowserDependencyFailedProducerKeepsOnlyDiagnosticLog(t *testing.T) {
	const runID = "aaaaaaaaaaaaaaaaaaaaaaaa"
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	commands := filepath.Join(root, "commands")
	require.NoError(t, os.Mkdir(commands, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(commands, "go"), []byte("#!/bin/sh\nprintf 'FAKE current producer diagnostic\\n'\nexit 1\n"), 0700))
	t.Setenv("PATH", commands+string(os.PathListSeparator)+os.Getenv("PATH"))
	temporary := filepath.Join(root, "browser-scoped-monitor-"+runID)
	require.NoError(t, os.Mkdir(temporary, 0700))
	f := &fixture{root: root, temp: temporary, runID: runID}
	err = f.runBrowserProducer(t.Context(), "monitor-seed.log", "integration", "^TestM311RealPostgresAndES$")
	require.ErrorContains(t, err, "current-run diagnostic")
	require.NoError(t, os.RemoveAll(temporary))
	retained := filepath.Join(root, "frontend/admin/vue-vben/.cache/m0-02/fixture-failures", runID, "monitor-seed.log")
	require.Equal(t, "FAKE current producer diagnostic\n", readFixtureFile(t, retained))
	info, err := os.Stat(retained)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestBrowserDependencyTelemetryInitializationGatesProducerReadiness(t *testing.T) {
	for _, mode := range []string{"success", "ensure-fails", "publish-fails", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if mode == "canceled" {
				cancel()
			}
			failure := errors.New("FAKE telemetry prerequisite failure")
			var events []string
			manifest := filepath.Join(t.TempDir(), "es.json")
			err := ensureBrowserTelemetry(ctx, func(context.Context) error {
				events = append(events, "ensure-tsds-templates-no-delete-ilm")
				if mode == "ensure-fails" {
					return failure
				}
				return nil
			}, func() error {
				events = append(events, "publish-producer-connection")
				if mode == "publish-fails" {
					return failure
				}
				return privateBrowserJSON(manifest, map[string]string{"ready": "FAKE producer connection"})
			})
			switch mode {
			case "success":
				require.NoError(t, err)
				require.Equal(t, []string{"ensure-tsds-templates-no-delete-ilm", "publish-producer-connection"}, events)
				require.FileExists(t, manifest)
			case "ensure-fails":
				require.ErrorIs(t, err, failure)
				require.Equal(t, []string{"ensure-tsds-templates-no-delete-ilm"}, events)
				require.NoFileExists(t, manifest)
			case "publish-fails":
				require.ErrorIs(t, err, failure)
				require.Equal(t, []string{"ensure-tsds-templates-no-delete-ilm", "publish-producer-connection"}, events)
				require.NoFileExists(t, manifest)
			case "canceled":
				require.ErrorIs(t, err, context.Canceled)
				require.Empty(t, events)
				require.NoFileExists(t, manifest)
			}
		})
	}
}
