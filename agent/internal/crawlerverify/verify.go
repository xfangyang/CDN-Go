// Package crawlerverify checks that an address which says it is a search engine crawler really
// belongs to that engine: reverse DNS must give a name under the engine's domains, and looking
// that name up again must give the same address. Only then does a site's "allow crawlers"
// setting apply to it; the node keeps the answer for 24 hours. / R-CC-08, M7-04
package crawlerverify

import (
	"context"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// Domains lists the names each engine's crawlers resolve to (from the engines' public guidance).
// The keys are the engine ids the node's rules use.
var Domains = map[string][]string{
	"google":   {"googlebot.com", "google.com"},
	"bing":     {"search.msn.com"},
	"baidu":    {"baidu.com", "baidu.jp"},
	"sogou":    {"sogou.com"},
	"qihoo360": {"360.cn", "so.com"},
	"shenma":   {"sm.cn"},
}

// Resolver is the part of net.Resolver that is used.
type Resolver interface {
	LookupAddr(ctx context.Context, addr string) ([]string, error)
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// Verify reports whether ip really is a crawler of the engine.
func Verify(ctx context.Context, resolver Resolver, engine, ip string) bool {
	domains := Domains[engine]
	addr, err := netip.ParseAddr(ip)
	if len(domains) == 0 || err != nil {
		return false
	}
	addr = addr.Unmap()
	names, err := resolver.LookupAddr(ctx, addr.String())
	if err != nil {
		return false
	}
	for _, name := range names {
		name = strings.ToLower(strings.TrimSuffix(name, "."))
		if !underAny(name, domains) {
			continue
		}
		hosts, e := resolver.LookupHost(ctx, name)
		if e != nil {
			continue
		}
		for _, host := range hosts {
			if got, e := netip.ParseAddr(host); e == nil && got.Unmap() == addr {
				return true
			}
		}
	}
	return false
}

func underAny(name string, domains []string) bool {
	for _, domain := range domains {
		if name == domain || strings.HasSuffix(name, "."+domain) {
			return true
		}
	}
	return false
}

// Question is one address to check.
type Question struct{ Engine, IP string }

// Node is the node's side: it queues the questions and keeps the answers.
type Node interface {
	Questions(ctx context.Context, limit int) ([]Question, error)
	Answer(ctx context.Context, engine, ip string, verified bool) error
}

// Worker answers the node's questions.
type Worker struct {
	Node     Node
	Resolver Resolver
	Interval time.Duration
	Report   func(error)
	// Enabled says whether the node is ready (a configuration is applied); nil means always.
	Enabled func() bool

	mu   sync.Mutex
	last string
}

const (
	batch       = 20
	parallel    = 5
	lookupLimit = 4 * time.Second
)

// report passes on an error unless it repeats the previous one: a node that is down would
// otherwise be reported every round.
func (w *Worker) report(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil {
		w.last = ""
		return
	}
	if w.Report != nil && err.Error() != w.last {
		w.Report(err)
	}
	w.last = err.Error()
}

// Step answers what is waiting now.
func (w *Worker) Step(ctx context.Context) {
	if w.Enabled != nil && !w.Enabled() {
		return
	}
	questions, err := w.Node.Questions(ctx, batch)
	if err != nil {
		w.report(err)
		return
	}
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for _, q := range questions {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			lookup, cancel := context.WithTimeout(ctx, lookupLimit)
			verified := Verify(lookup, w.Resolver, q.Engine, q.IP)
			cancel()
			w.report(w.Node.Answer(ctx, q.Engine, q.IP, verified))
		}()
	}
	wg.Wait()
}

// Run repeats Step until the context ends.
func (w *Worker) Run(ctx context.Context) error {
	interval := w.Interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		w.Step(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
