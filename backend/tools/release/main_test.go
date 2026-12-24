package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cdn-go/pkg/nodeartifacts"

	"github.com/stretchr/testify/require"
)

var mainPackages = map[string]string{
	"cdn-master":  "cdn-go/app/admin/service/cmd/server",
	"cdn-agent":   "cdn-go/agent/cmd/cdn-agent",
	"cdn-monitor": "cdn-go/monitor/cmd/cdn-monitor",
}

// fakeBuilds stands in for Go build information; tags lets a test break one.
func fakeBuilds(t *testing.T, tags map[string]string) {
	t.Helper()
	original := inspect
	t.Cleanup(func() { inspect = original })
	inspect = func(file string) (string, map[string]string, error) {
		name := filepath.Base(file)
		tag, ok := tags[name]
		if !ok {
			tag = "production"
		}
		return mainPackages[name], map[string]string{"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0", "-tags": tag}, nil
	}
}

func write(t *testing.T, path, content string, mode os.FileMode) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	return path
}

func keyPair(t *testing.T, directory string) (private, public string) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	private = write(t, filepath.Join(directory, "signing.pem"), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), 0o600)
	der, err = x509.MarshalPKIXPublicKey(pub)
	require.NoError(t, err)
	public = write(t, filepath.Join(directory, "public.pem"), string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), 0o600)
	return private, public
}

func fixture(t *testing.T) (options, string) {
	t.Helper()
	root := t.TempDir()
	private, public := keyPair(t, filepath.Join(root, "keys"))
	in := filepath.Join(root, "in")
	o := options{
		Version: "1.0.0", PublishedAt: "2026-01-02T03:04:05Z", LicenseURL: "https://license.example.invalid:8443",
		Master:    write(t, filepath.Join(in, "cdn-master"), "TEST ONLY master", 0o700),
		Agent:     write(t, filepath.Join(in, "cdn-agent"), "TEST ONLY agent", 0o700),
		Monitor:   write(t, filepath.Join(in, "cdn-monitor"), "TEST ONLY monitor", 0o700),
		OpenResty: write(t, filepath.Join(in, "cdn-openresty-test-linux-amd64.tar.gz"), "TEST ONLY runtime", 0o600),
		Filebeat:  write(t, filepath.Join(in, "filebeat-test-linux-x86_64.tar.gz"), "TEST ONLY filebeat", 0o600),
		Installer: write(t, filepath.Join(in, "install.sh"), "#!/bin/sh\nKEY='@CDN_RELEASE_PUBLIC_KEY@'\nURL='@CDN_LICENSE_URL@'\n", 0o700),
		Share:     filepath.Join(in, "share"), Licenses: filepath.Join(in, "licenses"),
		KeyFile: private, Output: filepath.Join(root, "out", "1.0.0"),
	}
	write(t, filepath.Join(o.Share, "systemd/cdn-master-api.service"), "[Unit]\n", 0o600)
	write(t, filepath.Join(o.Licenses, "THIRD-PARTY.txt"), "TEST ONLY list", 0o600)
	return o, public
}

// M9-05 / §14.5 / U-039: a release is a signed manifest, the stamped installer and
// a package whose node and monitor components carry their own signed manifests.
func TestM905BuildProducesAVerifiableRelease(t *testing.T) {
	fakeBuilds(t, nil)
	o, public := fixture(t)
	require.NoError(t, build(o))
	require.NoError(t, verify(o.Output, public, ""))
	script, err := os.ReadFile(filepath.Join(o.Output, "install-master.sh"))
	require.NoError(t, err)
	require.NotContains(t, string(script), "@CDN_")
	require.Contains(t, string(script), "URL='https://license.example.invalid:8443'")

	// The package's node directory is what the master serves to nodes.
	extracted := t.TempDir()
	unpack(t, filepath.Join(o.Output, packageName(o.Version)), extracted)
	key, err := nodeartifacts.LoadPublicKey(public)
	require.NoError(t, err)
	catalog, err := nodeartifacts.Load(filepath.Join(extracted, "node/catalog.json"), key)
	require.NoError(t, err)
	release, err := catalog.Get("1.0.0")
	require.NoError(t, err)
	require.Len(t, release.Files, 3)
	require.Equal(t, "trial", release.Channel)
	for _, name := range []string{"bin/cdn-master", "share/systemd/cdn-master-api.service", "licenses/THIRD-PARTY.txt", "release-public.pem"} {
		require.FileExists(t, filepath.Join(extracted, name))
	}
	// The private key never enters a deliverable.
	private, err := os.ReadFile(o.KeyFile)
	require.NoError(t, err)
	secret := strings.Split(string(private), "\n")[1]
	require.NoError(t, filepath.WalkDir(extracted, func(file string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(file)
		require.NotContains(t, string(content), secret, file)
		return err
	}))
	require.ErrorContains(t, build(o), "already exists")
}

func unpack(t *testing.T, archive, destination string) {
	t.Helper()
	f, err := os.Open(archive)
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	compressed, err := gzip.NewReader(f)
	require.NoError(t, err)
	for reader := tar.NewReader(compressed); ; {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return
		}
		require.NoError(t, err)
		content, err := io.ReadAll(reader)
		require.NoError(t, err)
		write(t, filepath.Join(destination, header.Name), string(content), 0o600)
	}
}

// M9-05 / §15.7: a tampered, incomplete, padded or foreign release is refused.
func TestM905VerifyRefusesChangedReleases(t *testing.T) {
	fakeBuilds(t, nil)
	for name, change := range map[string]func(t *testing.T, o options, public string) string{
		"tampered installer": func(t *testing.T, o options, public string) string {
			write(t, filepath.Join(o.Output, "install-master.sh"), "changed", 0o700)
			return public
		},
		"tampered manifest": func(t *testing.T, o options, public string) string {
			path := filepath.Join(o.Output, manifestName)
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			write(t, path, strings.Replace(string(raw), "1.0.0", "9.0.0", 1), 0o600)
			return public
		},
		"missing package": func(t *testing.T, o options, public string) string {
			require.NoError(t, os.Remove(filepath.Join(o.Output, packageName(o.Version))))
			return public
		},
		"extra file": func(t *testing.T, o options, public string) string {
			write(t, filepath.Join(o.Output, "extra"), "x", 0o600)
			return public
		},
		"another seller key": func(t *testing.T, _ options, _ string) string {
			_, other := keyPair(t, t.TempDir())
			return other
		},
	} {
		t.Run(name, func(t *testing.T) {
			o, public := fixture(t)
			require.NoError(t, build(o))
			public = change(t, o, public)
			require.Error(t, verify(o.Output, public, ""))
		})
	}
}

// M9-05 / §15.7: nothing is written when an input is unfit to ship.
func TestM905BuildRefusesUnfitInputs(t *testing.T) {
	for name, tc := range map[string]struct {
		tags   map[string]string
		change func(t *testing.T, o *options)
		want   string
	}{
		"development master":        {tags: map[string]string{"cdn-master": "development"}, want: "-tags"},
		"test build agent":          {tags: map[string]string{"cdn-agent": "production,integration"}, want: "-tags"},
		"wrong program":             {change: func(_ *testing.T, o *options) { o.Agent = o.Monitor }, want: "built from"},
		"key readable by others":    {change: func(t *testing.T, o *options) { require.NoError(t, os.Chmod(o.KeyFile, 0o640)) }, want: "0600"},
		"plain http license center": {change: func(_ *testing.T, o *options) { o.LicenseURL = "http://license.example.invalid" }, want: "license-url"},
		"address with a quote":      {change: func(_ *testing.T, o *options) { o.LicenseURL = "https://a'b" }, want: "license-url"},
		"unmarked installer":        {change: func(t *testing.T, o *options) { write(t, o.Installer, "#!/bin/sh\n", 0o700) }, want: "marker"},
		"no license list":           {change: func(t *testing.T, o *options) { o.Licenses = t.TempDir() }, want: "holds no files"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeBuilds(t, tc.tags)
			o, _ := fixture(t)
			if tc.change != nil {
				tc.change(t, &o)
			}
			require.ErrorContains(t, build(o), tc.want)
			require.NoDirExists(t, o.Output)
		})
	}
}

// M9-02 / §15.4: the release manifest carries the upgrade floor; components keep theirs.
func TestM902MinimumUpgradeVersion(t *testing.T) {
	fakeBuilds(t, nil)
	o, public := fixture(t)
	o.MinimumUpgrade = "0.9.1"
	require.NoError(t, build(o))
	key, err := nodeartifacts.LoadPublicKey(public)
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(o.Output, manifestName))
	require.NoError(t, err)
	manifest, err := readSigned(raw, key, o.Version)
	require.NoError(t, err)
	require.Equal(t, "0.9.1", manifest.MinimumUpgradeVersion)
	for _, bad := range [][2]string{{"1.0.0", "1.0.0"}, {"1.0.0", "2.0.0"}, {"1.0.0", "dev"}, {"2026-01", ""}} {
		o, _ := fixture(t)
		o.Version, o.MinimumUpgrade = bad[0], bad[1]
		require.Error(t, build(o), bad)
		require.NoDirExists(t, o.Output)
	}
}

// The real inspector refuses a file that is not a Go program.
func TestM905InspectRefusesNonGoFiles(t *testing.T) {
	file := write(t, filepath.Join(t.TempDir(), "cdn-master"), "#!/bin/sh\n", 0o700)
	require.ErrorContains(t, productionBinary(file, mainPackages["cdn-master"]), "not a Go program")
}
