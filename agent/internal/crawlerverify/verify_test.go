package crawlerverify

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type fakeResolver struct {
	names map[string][]string
	hosts map[string][]string
}

func (f fakeResolver) LookupAddr(_ context.Context, addr string) ([]string, error) {
	if v, ok := f.names[addr]; ok {
		return v, nil
	}
	return nil, errors.New("no name")
}

func (f fakeResolver) LookupHost(_ context.Context, host string) ([]string, error) {
	if v, ok := f.hosts[host]; ok {
		return v, nil
	}
	return nil, errors.New("no host")
}

func TestVerifyNeedsReverseThenForwardToTheSameAddress(t *testing.T) { // R-CC-08
	r := fakeResolver{
		names: map[string][]string{
			"66.249.66.1":  {"crawl-66-249-66-1.googlebot.com."},
			"203.0.113.9":  {"crawl-203-0-113-9.googlebot.com."}, // a forged PTR record
			"203.0.113.10": {"evil.example.net."},
			"2001:db8::1":  {"Crawl.GoogleBot.com"},
			"157.55.39.1":  {"msnbot-157-55-39-1.search.msn.com."},
			"198.51.100.1": {"notgooglebot.com."},
		},
		hosts: map[string][]string{
			"crawl-66-249-66-1.googlebot.com":   {"66.249.66.1"},
			"crawl-203-0-113-9.googlebot.com":   {"198.51.100.200"},
			"crawl.googlebot.com":               {"2001:db8::1"},
			"msnbot-157-55-39-1.search.msn.com": {"157.55.39.1"},
			"notgooglebot.com":                  {"198.51.100.1"},
			"evil.example.net":                  {"203.0.113.10"},
		},
	}
	ctx := context.Background()
	cases := []struct {
		engine, ip string
		want       bool
	}{
		{"google", "66.249.66.1", true},
		{"google", "203.0.113.9", false},
		{"google", "203.0.113.10", false},
		{"google", "2001:db8::1", true},
		{"bing", "157.55.39.1", true},
		{"google", "157.55.39.1", false},
		{"google", "198.51.100.1", false},
		{"google", "198.51.100.77", false},
		{"google", "not-an-ip", false},
		{"unknown", "66.249.66.1", false},
	}
	for _, c := range cases {
		if got := Verify(ctx, r, c.engine, c.ip); got != c.want {
			t.Errorf("%s %s: got %v want %v", c.engine, c.ip, got, c.want)
		}
	}
}

type fakeNode struct {
	mu        sync.Mutex
	questions []Question
	answers   map[string]bool
}

func (f *fakeNode) Questions(context.Context, int) ([]Question, error) {
	q := f.questions
	f.questions = nil
	return q, nil
}

func (f *fakeNode) Answer(_ context.Context, engine, ip string, ok bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[engine+"/"+ip] = ok
	return nil
}

func TestWorkerAnswersEveryQuestion(t *testing.T) { // R-CC-08
	node := &fakeNode{answers: map[string]bool{}, questions: []Question{{"google", "66.249.66.1"}, {"google", "203.0.113.9"}}}
	resolver := fakeResolver{
		names: map[string][]string{"66.249.66.1": {"crawl.googlebot.com"}},
		hosts: map[string][]string{"crawl.googlebot.com": {"66.249.66.1"}},
	}
	(&Worker{Node: node, Resolver: resolver}).Step(context.Background())
	if !node.answers["google/66.249.66.1"] || node.answers["google/203.0.113.9"] || len(node.answers) != 2 {
		t.Fatalf("answers %v", node.answers)
	}
}
