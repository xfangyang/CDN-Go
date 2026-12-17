package ccpool

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	mathrand "math/rand/v2"
)

func decode(t *testing.T, uri string) (int, int) {
	t.Helper()
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(uri, prefix) {
		t.Fatalf("not a png data uri: %.30s", uri)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(uri, prefix))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

func seeded() *mathrand.Rand { return mathrand.New(mathrand.NewPCG(1, 2)) }

// R-CC-01: every image challenge kind yields an image of the geometry the page expects and a secret answer.
func TestM702EveryKindGeneratesAnItem(t *testing.T) {
	r := seeded()
	for _, kind := range Kinds {
		item, err := Generate(kind, r)
		if err != nil {
			t.Fatal(kind, err)
		}
		w, h := decode(t, item.Image)
		if w != item.Width || h != item.Height || item.Answer == "" || item.ID == "" || item.Kind != kind {
			t.Fatalf("%s: %+v (%dx%d)", kind, item, w, h)
		}
	}
	if _, err := Generate("NOPE", r); err == nil {
		t.Fatal("unknown kind must fail")
	}
}

func TestM702CaptchaAnswerUsesTheAlphabet(t *testing.T) {
	r := seeded()
	for i := 0; i < 50; i++ {
		item, _ := Generate(Captcha, r)
		if len(item.Answer) != 5 || strings.Trim(item.Answer, Alphabet) != "" {
			t.Fatalf("bad captcha answer %q", item.Answer)
		}
	}
}

func TestM702RotateAnswerIsNeverNearlyUpright(t *testing.T) {
	r := seeded()
	for i := 0; i < 30; i++ {
		item, _ := Generate(Rotate, r)
		angle, err := strconv.Atoi(item.Answer)
		if err != nil || angle < 30 || angle > 329 {
			t.Fatalf("bad angle %q", item.Answer)
		}
	}
}

func TestM702SlideTargetFitsTheImage(t *testing.T) {
	r := seeded()
	for i := 0; i < 30; i++ {
		item, _ := Generate(Slide, r)
		x, err := strconv.Atoi(item.Answer)
		if err != nil || x < 90 || x+SlidePiece > SlideWidth || item.PieceY < 0 || item.PieceY+SlidePiece > SlideHeight {
			t.Fatalf("bad slide %q y=%d", item.Answer, item.PieceY)
		}
		if w, h := decode(t, item.Piece); w != SlidePiece || h != SlidePiece {
			t.Fatalf("piece %dx%d", w, h)
		}
	}
}

func TestM702ClickAnswerNamesDistinctCellsInOrder(t *testing.T) {
	r := seeded()
	for i := 0; i < 30; i++ {
		item, _ := Generate(Click, r)
		cells := strings.Split(item.Answer, ",")
		if len(cells) != 3 || len(item.Targets) != 3 {
			t.Fatalf("bad click %+v", item)
		}
		seen := map[string]bool{}
		for _, cell := range cells {
			n, err := strconv.Atoi(cell)
			if err != nil || n < 0 || n >= ClickColumns*ClickRows || seen[cell] {
				t.Fatalf("bad cell list %q", item.Answer)
			}
			seen[cell] = true
		}
	}
}

func readIDs(t *testing.T, dir, kind string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, kind, "index"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Fields(string(raw))
}

// The Agent runs with UMask=0077 and the workers are another user, so files must be world-readable.
func TestM702PoolFilesAreReadableByWorkers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cc")
	old := umask(0o077)
	defer umask(old)
	p := &Pool{Dir: dir, Size: 3, Rand: seeded()}
	if err := p.Refresh(Click, 0); err != nil {
		t.Fatal(err)
	}
	ids := readIDs(t, dir, Click)
	if len(ids) != 3 {
		t.Fatalf("ids %v", ids)
	}
	check := func(path string, want fs.FileMode) {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != want {
			t.Fatalf("%s: %v %v", path, info, err)
		}
	}
	check(dir, 0o755)
	check(filepath.Join(dir, Click), 0o755)
	check(filepath.Join(dir, Click, "index"), 0o644)
	check(filepath.Join(dir, Click, ids[0]+".json"), 0o644)
	var item Item
	raw, _ := os.ReadFile(filepath.Join(dir, Click, ids[0]+".json"))
	if err := json.Unmarshal(raw, &item); err != nil || item.ID != ids[0] || item.Kind != Click {
		t.Fatalf("%+v %v", item, err)
	}
}

func TestM702RefreshReplacesTheOldestAndKeepsTheSize(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	p := &Pool{Dir: dir, Size: 5, Rand: seeded(), Now: func() time.Time { return now }}
	if err := p.Refresh(Captcha, 0); err != nil {
		t.Fatal(err)
	}
	before := readIDs(t, dir, Captcha)
	if err := p.Refresh(Captcha, 2); err != nil {
		t.Fatal(err)
	}
	after := readIDs(t, dir, Captcha)
	if len(after) != 5 || strings.Join(after[:3], ",") != strings.Join(before[2:], ",") {
		t.Fatalf("before %v after %v", before, after)
	}
	// Replaced items stay readable for a while, for workers holding the old index, then go.
	if _, err := os.Stat(filepath.Join(dir, Captcha, before[0]+".json")); err != nil {
		t.Fatal("replaced item removed too early")
	}
	now = now.Add(graceAfterRemoval + time.Minute)
	for _, name := range before[:2] {
		_ = os.Chtimes(filepath.Join(dir, Captcha, name+".json"), now.Add(-time.Hour), now.Add(-time.Hour))
	}
	if err := p.Refresh(Captcha, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, Captcha, before[0]+".json")); err == nil {
		t.Fatal("replaced item must be pruned after the grace period")
	}
	if len(readIDs(t, dir, Captcha)) != 5 {
		t.Fatal("pool size changed")
	}
}

func TestM702RefreshRepairsMissingFilesAndRejectsRelativeDir(t *testing.T) {
	dir := t.TempDir()
	p := &Pool{Dir: dir, Size: 3, Rand: seeded()}
	if err := p.Refresh(Rotate, 0); err != nil {
		t.Fatal(err)
	}
	ids := readIDs(t, dir, Rotate)
	_ = os.Remove(filepath.Join(dir, Rotate, ids[1]+".json"))
	if err := p.Refresh(Rotate, 0); err != nil {
		t.Fatal(err)
	}
	for _, id := range readIDs(t, dir, Rotate) {
		if _, err := os.Stat(filepath.Join(dir, Rotate, id+".json")); err != nil {
			t.Fatal("index lists a missing item", id)
		}
	}
	if err := (&Pool{Dir: "relative"}).Refresh(Rotate, 0); err == nil {
		t.Fatal("relative directory must be rejected")
	}
}
