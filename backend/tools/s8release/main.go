// Command s8release adds a signed node release to the S8/S9 TEST ONLY catalogue.
//
// It reuses the OpenResty and Filebeat files of an existing release, takes a new
// Agent binary, signs the three-file manifest with the TEST ONLY release key and
// appends the entry to catalog.json. It never prints key material.
package main

import (
	"crypto/ed25519"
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
	keyFile := flag.String("key", "", "release signing private key (PKCS#8 PEM)")
	flag.Parse()
	if err := run(*root, *from, *version, *agent, *keyFile, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "s8release:", err)
		os.Exit(1)
	}
	fmt.Println("release", *version, "added")
}

func run(root, from, version, agent, keyFile string, now time.Time) error {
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
	for _, name := range []string{components.OpenResty, components.Filebeat} {
		if err = copyFile(filepath.Join(root, from, name), filepath.Join(dir, name)); err != nil {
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
	signed, err := licenseproto.SignRelease(manifest, key)
	if err != nil {
		return err
	}
	if raw, err = json.Marshal(signed); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o600); err != nil {
		return err
	}
	config.Releases = append(config.Releases, nodeartifacts.Entry{Version: version, Components: components})
	if raw, err = json.Marshal(config); err != nil {
		return err
	}
	tmp := catalogPath + ".new"
	if err = os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, catalogPath)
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
