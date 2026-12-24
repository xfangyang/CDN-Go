// Command release assembles and checks a master release (§14.5, §15.7, U-039).
//
//	release build  -version 1.0.0 ... -output dist/release/1.0.0
//	release verify -dir dist/release/1.0.0 -public release-public.pem
//
// The output directory is what the seller uploads to the license center: the
// signed manifest, the public installer and the program package. The package
// carries the node and monitor components with their own signed manifests.
// Only trial releases are produced until the §15.7 gates all exist. The signing
// key is read from a 0600 file and is never printed or copied.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"cdn-go/pkg/agentupgrade"
	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/masterupgrade"
	"cdn-go/pkg/nodeartifacts"
)

const (
	channel       = "trial"
	agentName     = "cdn-agent-linux-amd64"
	monitorName   = "cdn-monitor-linux-amd64"
	keyMarker     = "@CDN_RELEASE_PUBLIC_KEY@"
	licenseMarker = "@CDN_LICENSE_URL@"
	manifestName  = "manifest.json"
	// Node and monitor components keep their own admission rules (U-046).
	anyVersion = "0.0.0"
)

var licenseURL = regexp.MustCompile(`^https://[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)

type options struct {
	Version, PublishedAt, LicenseURL            string
	MinimumUpgrade                              string
	Master, Agent, Monitor, OpenResty, Filebeat string
	Installer, Share, Licenses, KeyFile, Output string
}

// inspect reports how a Go program was built; tests replace it.
var inspect = func(file string) (string, map[string]string, error) {
	info, err := buildinfo.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	return info.Path, settings, nil
}

// productionBinary refuses development, test and foreign-platform builds. / §15.7
func productionBinary(file, mainPackage string) error {
	got, settings, err := inspect(file)
	if err != nil {
		return fmt.Errorf("%s is not a Go program: %w", filepath.Base(file), err)
	}
	if got != mainPackage {
		return fmt.Errorf("%s is built from %s, want %s", filepath.Base(file), got, mainPackage)
	}
	for key, want := range map[string]string{"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0", "-tags": "production"} {
		if settings[key] != want {
			return fmt.Errorf("%s: build setting %s=%q, want %q", filepath.Base(file), key, settings[key], want)
		}
	}
	return nil
}

// member is one file of the program package: either bytes or a file on disk.
type member struct {
	name, source string
	content      []byte
	mode         int64
}

func (m member) open() (io.ReadCloser, int64, error) {
	if m.source == "" {
		return io.NopCloser(bytes.NewReader(m.content)), int64(len(m.content)), nil
	}
	info, err := os.Lstat(m.source)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, 0, fmt.Errorf("%s must be a non-empty regular file", m.source)
	}
	f, err := os.Open(m.source)
	return f, info.Size(), err
}

func digest(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

func describe(m member) (licenseproto.ReleaseFile, error) {
	r, _, err := m.open()
	if err != nil {
		return licenseproto.ReleaseFile{}, err
	}
	sum, size, err := digest(r)
	return licenseproto.ReleaseFile{Name: path.Base(m.name), SHA256: sum, Size: size}, errors.Join(err, r.Close())
}

// signedManifest signs the description of the given members. minimum is the
// oldest version that may upgrade to this one.
func signedManifest(o options, key ed25519.PrivateKey, minimum string, members ...member) ([]byte, error) {
	manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: o.Version, Channel: channel, PublishedAt: o.PublishedAt, MinimumUpgradeVersion: minimum}
	for _, m := range members {
		file, err := describe(m)
		if err != nil {
			return nil, err
		}
		manifest.Files = append(manifest.Files, file)
	}
	release, err := licenseproto.SignRelease(manifest, key)
	if err != nil {
		return nil, fmt.Errorf("sign manifest: %w", err)
	}
	return json.Marshal(release)
}

// tree lists the regular files below a directory under the given package prefix.
func tree(directory, prefix string) ([]member, error) {
	var out []member
	err := filepath.WalkDir(directory, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", file)
		}
		rel, err := filepath.Rel(directory, file)
		if err != nil {
			return err
		}
		out = append(out, member{name: path.Join(prefix, filepath.ToSlash(rel)), source: file, mode: 0o644})
		return nil
	})
	if err == nil && len(out) == 0 {
		err = fmt.Errorf("%s holds no files", directory)
	}
	return out, err
}

func loadSigningKey(file string) (ed25519.PrivateKey, error) {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return nil, errors.New("the signing key must be a regular file with mode 0600")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != "PRIVATE KEY" || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("the signing key must be one PKCS#8 PEM block")
	}
	defer clear(block.Bytes)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("the signing key must be Ed25519")
	}
	return key, nil
}

// stamp writes the seller public key and license center address into the installer.
func stamp(template []byte, publicDER []byte, center string) ([]byte, error) {
	if bytes.Count(template, []byte(keyMarker)) != 1 || bytes.Count(template, []byte(licenseMarker)) != 1 {
		return nil, errors.New("the installer template must carry each release marker exactly once")
	}
	out := bytes.Replace(template, []byte(keyMarker), []byte(base64.StdEncoding.EncodeToString(publicDER)), 1)
	return bytes.Replace(out, []byte(licenseMarker), []byte(center), 1), nil
}

func writePackage(file string, epoch time.Time, members []member) (err error) {
	slices.SortFunc(members, func(a, b member) int { return strings.Compare(a.name, b.name) })
	out, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	compressed := gzip.NewWriter(out)
	archive := tar.NewWriter(compressed)
	for _, m := range members {
		r, size, e := m.open()
		if e != nil {
			return e
		}
		header := &tar.Header{Typeflag: tar.TypeReg, Name: m.name, Size: size, Mode: m.mode, ModTime: epoch, Format: tar.FormatPAX}
		if e = archive.WriteHeader(header); e == nil {
			_, e = io.Copy(archive, r)
		}
		if e = errors.Join(e, r.Close()); e != nil {
			return fmt.Errorf("package %s: %w", m.name, e)
		}
	}
	return errors.Join(archive.Close(), compressed.Close())
}

func packageName(version string) string { return "cdn-master-" + version + "-linux-amd64.tar.gz" }

func build(o options) (err error) {
	if !licenseproto.ValidReleaseName(o.Version) {
		return errors.New("invalid version")
	}
	if o.MinimumUpgrade == "" {
		o.MinimumUpgrade = anyVersion
	}
	// An installed master upgrades only along SemVer (§15.4).
	if err = masterupgrade.Admit(anyVersion, o.MinimumUpgrade, o.Version); o.MinimumUpgrade != anyVersion && err != nil {
		return errors.New("minimum-upgrade-version must be a SemVer version below the release version")
	}
	if _, err = agentupgrade.Compare(o.Version, anyVersion); err != nil {
		return errors.New("version must be SemVer 2.0.0 without a leading v")
	}
	epoch, err := time.Parse(time.RFC3339, o.PublishedAt)
	if err != nil || epoch.UTC().Format(time.RFC3339) != o.PublishedAt {
		return errors.New("published-at must be UTC RFC3339 to the second")
	}
	if !licenseURL.MatchString(o.LicenseURL) {
		return errors.New("license-url must be https://host[:port]")
	}
	for _, check := range [][2]string{
		{o.Master, "cdn-go/app/admin/service/cmd/server"},
		{o.Agent, "cdn-go/agent/cmd/cdn-agent"},
		{o.Monitor, "cdn-go/monitor/cmd/cdn-monitor"},
	} {
		if err = productionBinary(check[0], check[1]); err != nil {
			return err
		}
	}
	key, err := loadSigningKey(o.KeyFile)
	if err != nil {
		return err
	}
	defer clear(key)
	der, err := x509.MarshalPKIXPublicKey(key.Public())
	if err != nil {
		return err
	}
	public := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})

	components := nodeartifacts.Components{Agent: agentName, OpenResty: filepath.Base(o.OpenResty), Filebeat: filepath.Base(o.Filebeat)}
	node := path.Join("node", o.Version)
	agent := member{name: path.Join(node, components.Agent), source: o.Agent, mode: 0o755}
	openresty := member{name: path.Join(node, components.OpenResty), source: o.OpenResty, mode: 0o644}
	filebeat := member{name: path.Join(node, components.Filebeat), source: o.Filebeat, mode: 0o644}
	monitor := member{name: path.Join("monitor", o.Version, monitorName), source: o.Monitor, mode: 0o755}
	nodeManifest, err := signedManifest(o, key, anyVersion, agent, openresty, filebeat)
	if err != nil {
		return err
	}
	monitorManifest, err := signedManifest(o, key, anyVersion, monitor)
	if err != nil {
		return err
	}
	nodeCatalog, err := json.Marshal(nodeartifacts.Config{Releases: []nodeartifacts.Entry{{Version: o.Version, Components: components}}})
	if err != nil {
		return err
	}
	monitorCatalog, err := json.Marshal(map[string]any{"releases": []map[string]string{{"version": o.Version, "monitor": monitorName}}})
	if err != nil {
		return err
	}
	members := []member{
		{name: "bin/cdn-master", source: o.Master, mode: 0o755},
		agent, openresty, filebeat, monitor,
		{name: path.Join(node, manifestName), content: nodeManifest, mode: 0o644},
		{name: "node/catalog.json", content: nodeCatalog, mode: 0o644},
		{name: path.Join("monitor", o.Version, manifestName), content: monitorManifest, mode: 0o644},
		{name: "monitor/catalog.json", content: monitorCatalog, mode: 0o644},
		{name: "release-public.pem", content: public, mode: 0o644},
	}
	for _, extra := range [][2]string{{o.Share, "share"}, {o.Licenses, "licenses"}} {
		files, e := tree(extra[0], extra[1])
		if e != nil {
			return e
		}
		members = append(members, files...)
	}
	template, err := os.ReadFile(o.Installer)
	if err != nil {
		return err
	}
	installer, err := stamp(template, der, o.LicenseURL)
	if err != nil {
		return err
	}

	if _, e := os.Lstat(o.Output); !errors.Is(e, os.ErrNotExist) {
		return errors.New("the output already exists; a release is never overwritten")
	}
	if err = os.MkdirAll(filepath.Dir(o.Output), 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(o.Output), ".release-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(staging)) }()
	archive := filepath.Join(staging, packageName(o.Version))
	if err = writePackage(archive, epoch, members); err != nil {
		return err
	}
	script := filepath.Join(staging, licenseproto.InstallerName)
	if err = os.WriteFile(script, installer, 0o755); err != nil {
		return err
	}
	manifest, err := signedManifest(o, key, o.MinimumUpgrade, member{name: licenseproto.InstallerName, source: script}, member{name: packageName(o.Version), source: archive})
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(staging, manifestName), manifest, 0o644); err != nil {
		return err
	}
	// Check what was written, not what was meant to be written.
	publicFile := filepath.Join(staging, ".public.pem")
	if err = os.WriteFile(publicFile, public, 0o600); err != nil {
		return err
	}
	if err = verify(staging, publicFile, ".public.pem"); err != nil {
		return fmt.Errorf("self check: %w", err)
	}
	if err = os.Remove(publicFile); err != nil {
		return err
	}
	if err = os.Chmod(staging, 0o755); err != nil {
		return err
	}
	return os.Rename(staging, o.Output)
}

func readSigned(raw []byte, key ed25519.PublicKey, version string) (licenseproto.ReleaseManifest, error) {
	signed, err := licenseproto.DecodeSignedRelease(raw)
	if err != nil {
		return licenseproto.ReleaseManifest{}, err
	}
	manifest, err := licenseproto.VerifyRelease(signed, key)
	if err != nil {
		return manifest, err
	}
	if version != "" && manifest.Version != version {
		return manifest, fmt.Errorf("manifest is for version %s, want %s", manifest.Version, version)
	}
	return manifest, nil
}

// match requires the manifest to describe exactly the files found.
func match(manifest licenseproto.ReleaseManifest, found map[string]licenseproto.ReleaseFile) error {
	if len(found) != len(manifest.Files) {
		return fmt.Errorf("%d files, manifest lists %d", len(found), len(manifest.Files))
	}
	for _, f := range manifest.Files {
		if found[f.Name] != f {
			return fmt.Errorf("%s does not match the signed manifest", f.Name)
		}
	}
	return nil
}

// verify checks a release directory against the seller public key. ignore names
// one file of the directory that is not part of the release.
func verify(directory, publicFile, ignore string) error {
	key, err := nodeartifacts.LoadPublicKey(publicFile)
	if err != nil {
		return fmt.Errorf("public key: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(directory, manifestName))
	if err != nil {
		return err
	}
	manifest, err := readSigned(raw, key, "")
	if err != nil {
		return fmt.Errorf("release manifest: %w", err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	found := map[string]licenseproto.ReleaseFile{}
	for _, entry := range entries {
		if entry.Name() == manifestName || entry.Name() == ignore {
			continue
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", entry.Name())
		}
		if found[entry.Name()], err = describe(member{name: entry.Name(), source: filepath.Join(directory, entry.Name())}); err != nil {
			return err
		}
	}
	if err = match(manifest, found); err != nil {
		return err
	}
	name := packageName(manifest.Version)
	if len(found) != 2 || found[licenseproto.InstallerName].Name == "" || found[name].Name == "" {
		return fmt.Errorf("a release is exactly %s and %s", licenseproto.InstallerName, name)
	}
	return verifyPackage(filepath.Join(directory, name), key, manifest.Version)
}

// verifyPackage checks the node and monitor manifests inside the program package.
func verifyPackage(file string, key ed25519.PublicKey, version string) (err error) {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	compressed, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	node, monitor := "node/"+version+"/", "monitor/"+version+"/"
	found := map[string]map[string]licenseproto.ReleaseFile{node: {}, monitor: {}}
	manifests, seen := map[string][]byte{}, map[string]bool{}
	for archive := tar.NewReader(compressed); ; {
		header, e := archive.Next()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return e
		}
		name := header.Name
		if header.Typeflag != tar.TypeReg || seen[name] || path.Clean(name) != name || path.IsAbs(name) || strings.HasPrefix(name, "..") {
			return fmt.Errorf("unsafe package entry %q", name)
		}
		seen[name] = true
		prefix, base := path.Dir(name)+"/", path.Base(name)
		switch {
		case (prefix == node || prefix == monitor) && base == manifestName:
			if manifests[prefix], e = io.ReadAll(io.LimitReader(archive, licenseproto.MaxDocumentBytes)); e != nil {
				return e
			}
		case prefix == node || prefix == monitor:
			sum, size, e := digest(archive)
			if e != nil {
				return e
			}
			found[prefix][base] = licenseproto.ReleaseFile{Name: base, SHA256: sum, Size: size}
		}
	}
	for _, required := range []string{"bin/cdn-master", "node/catalog.json", "monitor/catalog.json", "release-public.pem"} {
		if !seen[required] {
			return fmt.Errorf("package lacks %s", required)
		}
	}
	for _, prefix := range []string{node, monitor} {
		manifest, e := readSigned(manifests[prefix], key, version)
		if e == nil {
			e = match(manifest, found[prefix])
		}
		if e != nil {
			return fmt.Errorf("%s: %w", prefix, e)
		}
	}
	return nil
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: release build|verify")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	switch args[0] {
	case "build":
		var o options
		for name, target := range map[string]*string{
			"version": &o.Version, "minimum-upgrade-version": &o.MinimumUpgrade, "published-at": &o.PublishedAt, "license-url": &o.LicenseURL,
			"master": &o.Master, "agent": &o.Agent, "monitor": &o.Monitor, "openresty": &o.OpenResty, "filebeat": &o.Filebeat,
			"installer": &o.Installer, "share": &o.Share, "licenses": &o.Licenses, "key": &o.KeyFile, "output": &o.Output,
		} {
			flags.StringVar(target, name, "", "")
		}
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if err := build(o); err != nil {
			return err
		}
		fmt.Printf("%s release %s written to %s; it is not published.\n", channel, o.Version, o.Output)
		return nil
	case "verify":
		directory := flags.String("dir", "", "release directory")
		public := flags.String("public", "", "seller release public key (PEM)")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if err := verify(*directory, *public, ""); err != nil {
			return err
		}
		fmt.Println("release verified")
		return nil
	}
	return errors.New("usage: release build|verify")
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}
