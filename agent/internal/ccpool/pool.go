// Package ccpool prepares the image challenges (验证码、旋转图片、滑动验证、点击验证)
// that the node's CC rules show to visitors. The Agent draws them with the standard
// library, writes them under the cache directory where OpenResty workers can read them,
// and keeps the set turning over so one solved image does not stay valid for long.
// / M7-02, §9.12
package ccpool

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	mathrand "math/rand/v2"
)

// DefaultSize is the number of prepared items per kind.
const DefaultSize = 100

// DefaultRefresh is how often a tenth of the pool is replaced.
const DefaultRefresh = 2 * time.Minute

// graceAfterRemoval keeps a replaced item readable for workers that still hold the old index.
const graceAfterRemoval = 5 * time.Minute

// Pool writes items under Dir/<kind>/.
type Pool struct {
	Dir  string
	Size int
	Now  func() time.Time
	Rand *mathrand.Rand
}

// NewRand seeds a generator from the system source: answers must not be predictable.
func NewRand() *mathrand.Rand {
	var seed [32]byte
	if _, err := rand.Read(seed[:]); err != nil {
		binary.LittleEndian.PutUint64(seed[:], uint64(time.Now().UnixNano()))
	}
	return mathrand.New(mathrand.NewChaCha8(seed))
}

func (p *Pool) size() int {
	if p.Size > 0 {
		return p.Size
	}
	return DefaultSize
}

func (p *Pool) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Pool) rng() *mathrand.Rand {
	if p.Rand == nil {
		p.Rand = NewRand()
	}
	return p.Rand
}

func (p *Pool) kindDir(kind string) string { return filepath.Join(p.Dir, kind) }

// readIndex returns the ids of a kind, oldest first.
func (p *Pool) readIndex(kind string) []string {
	file, err := os.Open(filepath.Join(p.kindDir(kind), "index"))
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	var ids []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if id := strings.TrimSpace(scanner.Text()); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func writeReadable(dir, name string, content []byte) error {
	tmp, err := os.CreateTemp(dir, ".item-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err = tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	// The Agent runs with UMask=0077; the OpenResty workers are another user.
	if err = tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(dir, name))
}

// Refresh brings a kind to Size items, replacing the oldest `replace` of them. The index is
// replaced last, so a reader sees either the old set or the new one.
func (p *Pool) Refresh(kind string, replace int) error {
	if p.Dir == "" || !filepath.IsAbs(p.Dir) {
		return errors.New("CC_POOL_DIR_INVALID")
	}
	dir := p.kindDir(kind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Created under umask 0077 too, and workers must be able to enter both levels.
	for _, d := range []string{p.Dir, dir} {
		if err := os.Chmod(d, 0o755); err != nil {
			return err
		}
	}
	ids := p.readIndex(kind)
	existing := ids[:0:0]
	for _, id := range ids {
		if _, err := os.Stat(filepath.Join(dir, id+".json")); err == nil {
			existing = append(existing, id)
		}
	}
	if replace > len(existing) {
		replace = len(existing)
	}
	kept := existing[replace:]
	if len(kept) > p.size() {
		kept = kept[len(kept)-p.size():]
	}
	next := append([]string(nil), kept...)
	for len(next) < p.size() {
		item, err := Generate(kind, p.rng())
		if err != nil {
			return err
		}
		raw, err := json.Marshal(item)
		if err != nil {
			return err
		}
		if err = writeReadable(dir, item.ID+".json", raw); err != nil {
			return err
		}
		next = append(next, item.ID)
	}
	if err := writeReadable(dir, "index", []byte(strings.Join(next, "\n")+"\n")); err != nil {
		return err
	}
	return p.prune(dir, next)
}

// prune removes item files that left the index more than the grace period ago.
func (p *Pool) prune(dir string, live []string) error {
	keep := map[string]bool{"index": true}
	for _, id := range live {
		keep[id+".json"] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if keep[entry.Name()] || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil || p.now().Sub(info.ModTime()) < graceAfterRemoval {
			continue
		}
		if err = os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Run keeps the pool filled until ctx ends. dir reports the cache directory, which is not
// known until the first configuration is applied. Failures are reported and do not stop
// the Agent: without a pool the node falls back to a simple challenge.
func (p *Pool) Run(ctx context.Context, dir func() string, interval time.Duration, report func(error)) error {
	if interval <= 0 {
		interval = DefaultRefresh
	}
	wait := func(d time.Duration) bool {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-timer.C:
			return true
		}
	}
	for dir() == "" {
		if !wait(5 * time.Second) {
			return ctx.Err()
		}
	}
	p.Dir = filepath.Join(dir(), "cc")
	step := func(replace int) {
		for _, kind := range Kinds {
			if ctx.Err() != nil {
				return
			}
			if err := p.Refresh(kind, replace); err != nil && report != nil {
				report(err)
			}
		}
	}
	step(0)
	for wait(interval) {
		step(p.size() / 10)
	}
	return ctx.Err()
}
