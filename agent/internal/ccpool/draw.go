package ccpool

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/rand/v2"
)

func encodePNG(img image.Image) (string, error) {
	var buffer bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buffer, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buffer.Bytes()), nil
}

// palette picks a colour that is dark enough to read on a light background.
func darkColor(r *rand.Rand) color.RGBA {
	return color.RGBA{uint8(r.IntN(120)), uint8(r.IntN(120)), uint8(r.IntN(120)), 255}
}

func lightColor(r *rand.Rand) color.RGBA {
	return color.RGBA{uint8(170 + r.IntN(80)), uint8(170 + r.IntN(80)), uint8(170 + r.IntN(80)), 255}
}

// gradient fills the image with a diagonal blend of two light colours.
func gradient(img *image.RGBA, r *rand.Rand) {
	a, b := lightColor(r), lightColor(r)
	box := img.Bounds()
	w, h := float64(box.Dx()), float64(box.Dy())
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			t := (float64(x-box.Min.X)/w + float64(y-box.Min.Y)/h) / 2
			img.SetRGBA(x, y, color.RGBA{
				uint8(float64(a.R)*(1-t) + float64(b.R)*t), uint8(float64(a.G)*(1-t) + float64(b.G)*t),
				uint8(float64(a.B)*(1-t) + float64(b.B)*t), 255})
		}
	}
}

func disc(img *image.RGBA, cx, cy, radius float64, c color.RGBA) {
	box := img.Bounds()
	for y := int(cy - radius); y <= int(cy+radius); y++ {
		for x := int(cx - radius); x <= int(cx+radius); x++ {
			if image.Pt(x, y).In(box) && (float64(x)-cx)*(float64(x)-cx)+(float64(y)-cy)*(float64(y)-cy) <= radius*radius {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// line draws a thick segment by stamping discs along it.
func line(img *image.RGBA, x0, y0, x1, y1, width float64, c color.RGBA) {
	steps := int(math.Max(math.Abs(x1-x0), math.Abs(y1-y0))) + 1
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		disc(img, x0+(x1-x0)*t, y0+(y1-y0)*t, width/2, c)
	}
}

// noise scatters lines and dots over the image so a thresholding script cannot isolate the glyphs.
func noise(img *image.RGBA, r *rand.Rand, lines, dots int) {
	box := img.Bounds()
	w, h := box.Dx(), box.Dy()
	for i := 0; i < lines; i++ {
		line(img, float64(r.IntN(w)), float64(r.IntN(h)), float64(r.IntN(w)), float64(r.IntN(h)), 1.5, darkColor(r))
	}
	for i := 0; i < dots; i++ {
		img.SetRGBA(r.IntN(w), r.IntN(h), darkColor(r))
	}
}

// drawGlyph paints one character with its centre at (cx, cy), cell size scale, turned by angle radians.
func drawGlyph(img *image.RGBA, ch rune, cx, cy, scale, angle float64, c color.RGBA) {
	rows, ok := glyphs[ch]
	if !ok {
		return
	}
	half := scale * 4.5 // the box of a rotated 5x7 glyph fits in this radius
	sin, cos := math.Sincos(angle)
	box := img.Bounds()
	for y := int(cy - half); y <= int(cy+half); y++ {
		for x := int(cx - half); x <= int(cx+half); x++ {
			if !image.Pt(x, y).In(box) {
				continue
			}
			dx, dy := float64(x)-cx, float64(y)-cy
			// Inverse rotation into glyph space, origin at the glyph centre.
			gx := (dx*cos+dy*sin)/scale + 2.5
			gy := (-dx*sin+dy*cos)/scale + 3.5
			col, row := int(math.Floor(gx)), int(math.Floor(gy))
			if col >= 0 && col < 5 && row >= 0 && row < 7 && rows[row][col] == '#' {
				img.SetRGBA(x, y, c)
			}
		}
	}
}
