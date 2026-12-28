package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

func TestFitMatchesBrowser(t *testing.T) {
	for _, tc := range []struct{ w, h, edge, ww, wh int }{
		{6000, 4000, 400, 400, 267},
		{300, 200, 400, 300, 200},
		{10000, 1, 400, 400, 1},
		{4000, 6000, 1600, 1067, 1600},
		{2560, 2560, 2560, 2560, 2560},
		{5, 3, 2, 2, 1}, // 1.2 rounds down
		{3, 5, 2, 1, 2},
		{4, 2, 3, 3, 2}, // 1.5 rounds half up, like Math.round
	} {
		if w, h := Fit(tc.w, tc.h, tc.edge); w != tc.ww || h != tc.wh {
			t.Errorf("Fit(%d, %d, %d) = (%d, %d), want (%d, %d)", tc.w, tc.h, tc.edge, w, h, tc.ww, tc.wh)
		}
	}
}

func TestLongEdge(t *testing.T) {
	for sz, want := range map[Size]int{Small: 400, Tile: 800, Medium: 1600, Large: 2560} {
		if got := LongEdge(sz); got != want {
			t.Errorf("LongEdge(%s) = %d, want %d", sz, got, want)
		}
	}
}

// The large copy is compressed more lightly, as in the browser's resize.ts.
func TestEncodeJPEGQuality(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 37 % 251)
	}
	for sz, quality := range map[Size]int{Small: 82, Tile: 82, Medium: 82, Large: 90} {
		var got, want bytes.Buffer
		if err := EncodeJPEG(&got, img, sz, nil); err != nil {
			t.Fatal(err)
		}
		if err := jpeg.Encode(&want, img, &jpeg.Options{Quality: quality}); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Errorf("%s is not encoded at quality %d", sz, quality)
		}
	}
}

// TestOrientAll checks every EXIF orientation against its definition: the
// stored image's row 0 is the side named first, column 0 the side named
// second (1 top-left, 2 top-right, ... 8 left-bottom). Every pixel of a 3x2
// image has its own color, so each mapping is checked in full.
func TestOrientAll(t *testing.T) {
	const W, H = 3, 2
	src := image.NewRGBA(image.Rect(0, 0, W, H))
	mark := func(x, y int) color.RGBA { return color.RGBA{uint8(10 + x), uint8(20 + y), 0, 255} }
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			src.Set(x, y, mark(x, y))
		}
	}
	// Where a stored pixel (x, y) lands once displayed upright.
	dest := map[int]func(x, y int) (int, int){
		1: func(x, y int) (int, int) { return x, y },
		2: func(x, y int) (int, int) { return W - 1 - x, y },
		3: func(x, y int) (int, int) { return W - 1 - x, H - 1 - y },
		4: func(x, y int) (int, int) { return x, H - 1 - y },
		5: func(x, y int) (int, int) { return y, x },
		6: func(x, y int) (int, int) { return H - 1 - y, x },
		7: func(x, y int) (int, int) { return H - 1 - y, W - 1 - x },
		8: func(x, y int) (int, int) { return y, W - 1 - x },
	}
	for o := 1; o <= 8; o++ {
		out := Orient(src, o)
		b := out.Bounds()
		wantW, wantH := W, H
		if o >= 5 {
			wantW, wantH = H, W
		}
		if b.Dx() != wantW || b.Dy() != wantH {
			t.Errorf("orientation %d: size %dx%d, want %dx%d", o, b.Dx(), b.Dy(), wantW, wantH)
			continue
		}
		for y := 0; y < H; y++ {
			for x := 0; x < W; x++ {
				dx, dy := dest[o](x, y)
				got := color.RGBAModel.Convert(out.At(b.Min.X+dx, b.Min.Y+dy)).(color.RGBA)
				if got != mark(x, y) {
					t.Errorf("orientation %d: stored (%d,%d) not at (%d,%d): found %v", o, x, y, dx, dy, got)
				}
			}
		}
	}
	// The classic check: 6 is a quarter turn clockwise, so the top-left
	// pixel ends up top-right.
	out := Orient(src, 6)
	if got := color.RGBAModel.Convert(out.At(H-1, 0)).(color.RGBA); got != mark(0, 0) {
		t.Errorf("orientation 6: top-right = %v, want the stored top-left", got)
	}
	if Orient(src, 0) != image.Image(src) || Orient(src, 9) != image.Image(src) {
		t.Error("an unknown orientation should leave the image as is")
	}
}

func TestOrientYCbCrAndOffsetBounds(t *testing.T) {
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 20, 8))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	for y := 0; y < 4; y++ {
		for x := 4; x < 8; x++ {
			img.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	dec, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	sub := dec.(*image.YCbCr).SubImage(image.Rect(4, 0, 20, 8))
	out := Orient(sub, 6)
	if b := out.Bounds(); b.Dx() != 8 || b.Dy() != 16 {
		t.Fatalf("size %v", b)
	}
	r, g, _, _ := out.At(out.Bounds().Min.X+6, out.Bounds().Min.Y+1).RGBA()
	if r>>8 < 200 || g>>8 > 60 {
		t.Errorf("red corner not top-right after orientation 6: r=%d g=%d", r>>8, g>>8)
	}
}

func TestDecodeJPEGWithOrientation6(t *testing.T) {
	jpg := withAPP1(tinyJPEG(t), app1(tiffEXIF(binary.BigEndian, 6, "2026:12:18 14:03:22")))
	orig, err := Decode(bytes.NewReader(jpg), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if b := orig.Image.Bounds(); b.Dx() != 4 || b.Dy() != 2 {
		t.Errorf("decoded size %v, want the stored 4x2", b)
	}
	if orig.Orientation != 6 {
		t.Errorf("orientation = %d, want 6", orig.Orientation)
	}
	want := time.Date(2026, 12, 18, 14, 3, 22, 0, time.UTC)
	if taken := orig.TakenAt; taken == nil || !taken.Equal(want) {
		t.Errorf("takenAt = %v, want %v", taken, want)
	}
}

func transparentPNG(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h)) // all zero: fully transparent black
	img.Set(w-1, h-1, color.NRGBA{0, 0, 255, 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDecodePNG(t *testing.T) {
	orig, err := Decode(bytes.NewReader(transparentPNG(t, 5, 3)), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if b := orig.Image.Bounds(); b.Dx() != 5 || b.Dy() != 3 || orig.Orientation != 1 || orig.TakenAt != nil {
		t.Errorf("got %v, %d, %v", b, orig.Orientation, orig.TakenAt)
	}
}

func TestDecodeRefuses(t *testing.T) {
	if _, err := Decode(bytes.NewReader(tinyJPEG(t)), "image/heic"); err == nil {
		t.Error("an unsupported type decoded")
	}
	if _, err := Decode(bytes.NewReader([]byte("not an image")), "image/jpeg"); err == nil {
		t.Error("garbage decoded")
	}
	if _, err := Decode(bytes.NewReader(transparentPNG(t, 2, 2)), "image/jpeg"); err == nil {
		t.Error("a PNG decoded as a JPEG")
	}
}

func TestRenderPNGAlphaIsWhite(t *testing.T) {
	orig, err := Decode(bytes.NewReader(transparentPNG(t, 40, 20)), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	out := Render(orig.Image, 10)
	if b := out.Bounds(); b.Dx() != 10 || b.Dy() != 5 {
		t.Fatalf("rendered %v, want 10x5", b)
	}
	// Through a JPEG round trip, as stored.
	var buf bytes.Buffer
	if err := EncodeJPEG(&buf, out, Small, nil); err != nil {
		t.Fatal(err)
	}
	dec, err := jpeg.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := dec.At(1, 1).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("transparent pixel rendered as (%d,%d,%d), want white", r>>8, g>>8, b>>8)
	}
}

func TestRenderNeverUpscales(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 30, 20))
	if b := Render(img, 400).Bounds(); b.Dx() != 30 || b.Dy() != 20 {
		t.Errorf("rendered %v, want 30x20", b)
	}
}
