package ccpool

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
)

// Kinds of challenge with an image. The names match the challenge types of a CC rule.
const (
	Captcha = "CAPTCHA"
	Rotate  = "ROTATE"
	Slide   = "SLIDE"
	Click   = "CLICK"
)

// Kinds lists every kind, in the order the pool is filled.
var Kinds = []string{Captcha, Rotate, Slide, Click}

// Geometry shared with the page (edge/lua/cdn/cc/pages.lua).
const (
	CaptchaWidth, CaptchaHeight = 150, 52
	RotateSize                  = 160
	SlideWidth, SlideHeight     = 300, 150
	SlidePiece                  = 60
	ClickCell                   = 40
	ClickColumns, ClickRows     = 7, 4
	// TolerancePixels and ToleranceDegrees are applied by the node when it checks an answer.
	TolerancePixels  = 5
	ToleranceDegrees = 10
)

// Item is one prepared challenge. The answer is secret: the node seals it into a token
// and sends the visitor only the images and the prompt.
type Item struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Answer  string   `json:"answer"`
	Image   string   `json:"image"`
	Piece   string   `json:"piece,omitempty"`
	PieceY  int      `json:"piece_y,omitempty"`
	Targets []string `json:"targets,omitempty"`
	Width   int      `json:"width"`
	Height  int      `json:"height"`
}

// Generate builds one item of the kind.
func Generate(kind string, r *rand.Rand) (Item, error) {
	item := Item{Kind: kind, ID: fmt.Sprintf("%016x", r.Uint64())}
	var err error
	switch kind {
	case Captcha:
		err = captcha(&item, r)
	case Rotate:
		err = rotate(&item, r)
	case Slide:
		err = slide(&item, r)
	case Click:
		err = click(&item, r)
	default:
		return Item{}, fmt.Errorf("CC_POOL_KIND_UNKNOWN")
	}
	return item, err
}

func pickChars(r *rand.Rand, n int) []rune {
	alphabet := []rune(Alphabet)
	r.Shuffle(len(alphabet), func(i, j int) { alphabet[i], alphabet[j] = alphabet[j], alphabet[i] })
	return alphabet[:n]
}

func captcha(item *Item, r *rand.Rand) error {
	img := image.NewRGBA(image.Rect(0, 0, CaptchaWidth, CaptchaHeight))
	gradient(img, r)
	noise(img, r, 3, 60)
	// Characters may repeat in a captcha, so pick with replacement.
	chars := make([]rune, 5)
	alphabet := []rune(Alphabet)
	for i := range chars {
		chars[i] = alphabet[r.IntN(len(alphabet))]
	}
	for i, ch := range chars {
		cx := 18 + float64(i)*29 + float64(r.IntN(5)) - 2
		cy := float64(CaptchaHeight)/2 + float64(r.IntN(9)) - 4
		drawGlyph(img, ch, cx, cy, 4.2, (r.Float64()-0.5)*0.6, darkColor(r))
	}
	noise(img, r, 1, 40)
	item.Answer = string(chars)
	item.Width, item.Height = CaptchaWidth, CaptchaHeight
	var err error
	item.Image, err = encodePNG(img)
	return err
}

// rotate draws an upright arrow scene, then turns it clockwise by a random angle. The
// visitor turns it back; the answer is the angle applied.
func rotate(item *Item, r *rand.Rand) error {
	scene := image.NewRGBA(image.Rect(0, 0, RotateSize, RotateSize))
	gradient(scene, r)
	c := float64(RotateSize) / 2
	accent := darkColor(r)
	// Arrow pointing up: a head and a shaft, with a bar at the foot so up and down differ.
	for y := 30; y < 78; y++ {
		half := float64(y-30) * 0.9
		line(scene, c-half, float64(y), c+half, float64(y), 1.2, accent)
	}
	for y := 78; y < 124; y++ {
		line(scene, c-9, float64(y), c+9, float64(y), 1.2, accent)
	}
	line(scene, c-30, 130, c+30, 130, 8, accent)
	for i := 0; i < 5; i++ {
		disc(scene, float64(20+r.IntN(RotateSize-40)), float64(20+r.IntN(RotateSize-40)), float64(3+r.IntN(4)), lightColor(r))
	}
	angle := 30 + r.IntN(300) // 30..329 degrees, never nearly upright
	out := image.NewRGBA(scene.Bounds())
	sin, cos := math.Sincos(float64(angle) * math.Pi / 180)
	for y := 0; y < RotateSize; y++ {
		for x := 0; x < RotateSize; x++ {
			dx, dy := float64(x)+0.5-c, float64(y)+0.5-c
			if dx*dx+dy*dy > c*c {
				continue // transparent outside the circle, so corners reveal nothing
			}
			// Inverse of a clockwise turn by angle.
			sx := dx*cos + dy*sin + c
			sy := -dx*sin + dy*cos + c
			if sx >= 0 && sy >= 0 && int(sx) < RotateSize && int(sy) < RotateSize {
				out.SetRGBA(x, y, scene.RGBAAt(int(sx), int(sy)))
			}
		}
	}
	item.Answer = strconv.Itoa(angle)
	item.Width, item.Height = RotateSize, RotateSize
	var err error
	item.Image, err = encodePNG(out)
	return err
}

// pieceMask reports whether a point of the piece box belongs to the piece: a square with
// a round tab on top.
func pieceMask(x, y int) bool {
	if x >= 8 && x < 52 && y >= 12 && y < 56 {
		return true
	}
	dx, dy := float64(x)-30, float64(y)-8
	return dx*dx+dy*dy <= 36
}

func slide(item *Item, r *rand.Rand) error {
	bg := image.NewRGBA(image.Rect(0, 0, SlideWidth, SlideHeight))
	gradient(bg, r)
	for i := 0; i < 14; i++ {
		disc(bg, float64(r.IntN(SlideWidth)), float64(r.IntN(SlideHeight)), float64(8+r.IntN(22)), lightColor(r))
	}
	noise(bg, r, 5, 80)
	tx := 90 + r.IntN(SlideWidth-SlidePiece-90-10)
	ty := 10 + r.IntN(SlideHeight-SlidePiece-20)
	piece := image.NewRGBA(image.Rect(0, 0, SlidePiece, SlidePiece))
	for y := 0; y < SlidePiece; y++ {
		for x := 0; x < SlidePiece; x++ {
			if !pieceMask(x, y) {
				continue
			}
			c := bg.RGBAAt(tx+x, ty+y)
			piece.SetRGBA(x, y, c)
			// The hole is dimmed and keeps a faint outline.
			edge := !pieceMask(x-1, y) || !pieceMask(x+1, y) || !pieceMask(x, y-1) || !pieceMask(x, y+1)
			if edge {
				bg.SetRGBA(tx+x, ty+y, color.RGBA{255, 255, 255, 255})
			} else {
				bg.SetRGBA(tx+x, ty+y, color.RGBA{c.R / 3, c.G / 3, c.B / 3, 255})
			}
		}
	}
	item.Answer = strconv.Itoa(tx)
	item.PieceY = ty
	item.Width, item.Height = SlideWidth, SlideHeight
	var err error
	if item.Image, err = encodePNG(bg); err != nil {
		return err
	}
	item.Piece, err = encodePNG(piece)
	return err
}

func click(item *Item, r *rand.Rand) error {
	img := image.NewRGBA(image.Rect(0, 0, ClickColumns*ClickCell, ClickRows*ClickCell))
	gradient(img, r)
	noise(img, r, 2, 80)
	cells := r.Perm(ClickColumns * ClickRows)[:5]
	chars := pickChars(r, 5)
	for i, cell := range cells {
		cx := float64(cell%ClickColumns*ClickCell) + ClickCell/2 + float64(r.IntN(5)) - 2
		cy := float64(cell/ClickColumns*ClickCell) + ClickCell/2 + float64(r.IntN(5)) - 2
		drawGlyph(img, chars[i], cx, cy, 4, (r.Float64()-0.5)*0.8, darkColor(r))
	}
	order := r.Perm(5)[:3]
	answer := make([]string, 0, 3)
	for _, i := range order {
		item.Targets = append(item.Targets, string(chars[i]))
		answer = append(answer, strconv.Itoa(cells[i]))
	}
	item.Answer = strings.Join(answer, ",")
	item.Width, item.Height = ClickColumns*ClickCell, ClickRows*ClickCell
	var err error
	item.Image, err = encodePNG(img)
	return err
}
