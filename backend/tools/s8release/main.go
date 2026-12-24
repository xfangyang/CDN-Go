// Command s8release maintains the signed releases of the S8/S9 TEST ONLY catalogue.
//
// By default it reuses the OpenResty and Filebeat files of an existing release,
// (-openresty replaces the runtime package), takes a new Agent binary, signs the three-file manifest with the TEST ONLY
// release key and appends the entry to catalog.json. With -rekey it creates a
// new release key and signs the existing manifests again; with -monitor it
// publishes a monitor point binary. It never prints key material.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"cdn-go/pkg/licenseproto"
	"cdn-go/pkg/nodeartifacts"
)

func main() {
	root := flag.String("root", "", "node artifact root containing catalog.json")
	from := flag.String("from", "", "existing release version whose OpenResty and Filebeat files are reused")
	version := flag.String("version", "", "new release version")
	agent := flag.String("agent", "", "path of the new Agent binary")
	openresty := flag.String("openresty", "", "path of a new OpenResty runtime package; default reuses the one of -from")
	keyFile := flag.String("key", "", "release signing private key (PKCS#8 PEM)")
	newKey := flag.Bool("rekey", false, "create -key and sign every release under -root with it")
	monitor := flag.String("monitor", "", "monitor binary to publish as -version under -monitor-root")
	monitorRoot := flag.String("monitor-root", "", "monitor artifact root")
	flag.Parse()
	var err error
	done := "release " + *version + " added"
	switch {
	case *newKey:
		done, err = "release key replaced", rekey(*root, *keyFile)
	case *monitor != "":
		done, err = "monitor "+*version+" published", publishMonitor(*monitorRoot, *version, *monitor, *keyFile, time.Now())
	default:
		err = run(*root, *from, *version, *agent, *openresty, *keyFile, time.Now())
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "s8release:", err)
		os.Exit(1)
	}
	fmt.Println(done)
}

// rekey creates a new release key at keyFile (which must not exist), signs the
// unchanged manifest of every catalogued release with it and replaces
// release-public.pem. Manifest digests stay the same, so node installation
// records remain valid. Replaced files are kept with a ".prev" suffix.
func rekey(root, keyFile string) error {
	if root == "" || keyFile == "" {
		return errors.New("root and key are required")
	}
	raw, err := os.ReadFile(filepath.Join(root, "catalog.json"))
	if err != nil {
		return err
	}
	var config nodeartifacts.Config
	if err = json.Unmarshal(raw, &config); err != nil {
		return err
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	defer clear(private)
	// Sign everything before touching a file, so a bad manifest changes nothing.
	replaced := map[string][]byte{}
	for _, entry := range config.Releases {
		path := filepath.Join(root, entry.Version, "manifest.json")
		if raw, err = os.ReadFile(path); err != nil {
			return err
		}
		old, e := licenseproto.DecodeSignedRelease(raw)
		if e != nil {
			return fmt.Errorf("release %s: %w", entry.Version, e)
		}
		manifest, e := licenseproto.DecodeRelease(old.Manifest)
		if e != nil {
			return fmt.Errorf("release %s: %w", entry.Version, e)
		}
		if replaced[path], err = signed(manifest, private); err != nil {
			return err
		}
	}
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		return err
	}
	replaced[filepath.Join(root, "release-public.pem")] = pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	if err = writeKey(keyFile, private); err != nil {
		return err
	}
	for path, content := range replaced {
		if err = os.Rename(path, path+".prev"); err != nil {
			return err
		}
		if err = os.WriteFile(path, content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// publishMonitor adds one signed monitor point binary to the monitor catalogue.
func publishMonitor(root, version, binary, keyFile string, now time.Time) error {
	if root == "" || binary == "" || keyFile == "" || !licenseproto.ValidReleaseName(version) {
		return errors.New("monitor-root, version, monitor and key are required")
	}
	type entry struct {
		Version string `json:"version"`
		Monitor string `json:"monitor"`
	}
	var config struct {
		Releases []entry `json:"releases"`
	}
	catalogPath := filepath.Join(root, "catalog.json")
	raw, err := os.ReadFile(catalogPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		if err = json.Unmarshal(raw, &config); err != nil {
			return err
		}
	}
	for _, existing := range config.Releases {
		if existing.Version == version {
			return fmt.Errorf("monitor %s already exists", version)
		}
	}
	key, err := loadKey(keyFile)
	if err != nil {
		return err
	}
	const name = "cdn-monitor-linux-amd64"
	dir := filepath.Join(root, version)
	if err = os.MkdirAll(root, 0o700); err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	if err = copyFile(binary, filepath.Join(dir, name)); err != nil {
		return err
	}
	sum, size, err := digest(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: version, Channel: "stable", PublishedAt: now.UTC().Format(time.RFC3339), MinimumUpgradeVersion: "0.0.0", Files: []licenseproto.ReleaseFile{{Name: name, SHA256: sum, Size: size}}}
	if raw, err = signed(manifest, key); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o600); err != nil {
		return err
	}
	config.Releases = append(config.Releases, entry{Version: version, Monitor: name})
	if raw, err = json.Marshal(config); err != nil {
		return err
	}
	return replaceFile(catalogPath, raw)
}

func signed(manifest licenseproto.ReleaseManifest, key ed25519.PrivateKey) ([]byte, error) {
	release, err := licenseproto.SignRelease(manifest, key)
	if err != nil {
		return nil, err
	}
	return json.Marshal(release)
}

func writeKey(path string, key ed25519.PrivateKey) (err error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return err
	}
	defer clear(der)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return pem.Encode(f, &pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func replaceFile(path string, content []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, content, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func run(root, from, version, agent, openresty, keyFile string, now time.Time) error {
	if root == "" || from == "" || agent == "" || keyFile == "" || !licenseproto.ValidReleaseName(version) {
		return errors.New("root, from, version, agent and key are required")
	}
	catalogPath := filepath.Join(root, "catalog.json")
	raw, err := os.ReadFile(catalogPath)
	if err != nil {
		return err
	}
	var config nodeartifacts.Config
	if err = json.Unmarshal(raw, &config); err != nil {
		return err
	}
	var base *nodeartifacts.Entry
	for i, entry := range config.Releases {
		if entry.Version == version {
			return fmt.Errorf("release %s already exists", version)
		}
		if entry.Version == from {
			base = &config.Releases[i]
		}
	}
	if base == nil {
		return fmt.Errorf("release %s not found", from)
	}
	key, err := loadKey(keyFile)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, version)
	if err = os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	components := nodeartifacts.Components{Agent: base.Components.Agent, OpenResty: base.Components.OpenResty, Filebeat: base.Components.Filebeat}
	if err = copyFile(agent, filepath.Join(dir, components.Agent)); err != nil {
		return err
	}
	sources := map[string]string{components.Filebeat: filepath.Join(root, from, components.Filebeat)}
	runtime := filepath.Join(root, from, components.OpenResty)
	if openresty != "" {
		runtime, components.OpenResty = openresty, filepath.Base(openresty)
		if !licenseproto.ValidReleaseName(components.OpenResty) || components.OpenResty == components.Agent || components.OpenResty == components.Filebeat {
			return errors.New("openresty file name is not usable in a release")
		}
	}
	sources[components.OpenResty] = runtime
	for name, source := range sources {
		if err = copyFile(source, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	manifest := licenseproto.ReleaseManifest{Schema: "v1", Version: version, Channel: "stable", PublishedAt: now.UTC().Format(time.RFC3339), MinimumUpgradeVersion: "0.0.0"}
	for _, name := range []string{components.Agent, components.OpenResty, components.Filebeat} {
		file, size, e := digest(filepath.Join(dir, name))
		if e != nil {
			return e
		}
		manifest.Files = append(manifest.Files, licenseproto.ReleaseFile{Name: name, SHA256: file, Size: size})
	}
	if raw, err = signed(manifest, key); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o600); err != nil {
		return err
	}
	config.Releases = append(config.Releases, nodeartifacts.Entry{Version: version, Components: components})
	if raw, err = json.Marshal(config); err != nil {
		return err
	}
	return replaceFile(catalogPath, raw)
}

func loadKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(raw)
	clear(raw)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("release key is not a PKCS#8 PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, errors.New("release key cannot be parsed")
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("release key is not Ed25519")
	}
	return key, nil
}

func copyFile(source, target string) (err error) {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, in.Close()) }()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, out.Close()) }()
	_, err = io.Copy(out, in)
	return err
}

func digest(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}
