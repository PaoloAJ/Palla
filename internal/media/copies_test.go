package media

import (
	"image"
	"image/color"
	"runtime"
	"testing"
)

// quadrants is a w x h image with a red top-left quarter, a green top-right
// one, a blue bottom-left one and a white bottom-right one.
func quadrants(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{255, 255, 255, 255}
			switch {
			case x < w/2 && y < h/2:
				c = color.RGBA{255, 0, 0, 255}
			case y < h/2:
				c = color.RGBA{0, 255, 0, 255}
			case x < w/2:
				c = color.RGBA{0, 0, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// Copies must look the same as turning the original upright and scaling it,
// for every orientation and size.
func TestCopiesMatchOrientThenRender(t *testing.T) {
	// Wide enough that every size is scaled down, and thin to keep it quick.
	src := quadrants(2601, 299)
	for o := 1; o <= 8; o++ {
		copies := Copies(src, o)
		upright := Orient(src, o).Bounds()
		for _, size := range Sizes {
			got := copies[size]
			if got == nil {
				t.Fatalf("orientation %d: no %s copy", o, size)
			}
			b := got.Bounds()
			w, h := Fit(upright.Dx(), upright.Dy(), LongEdge(size))
			if b.Dx() != w || b.Dy() != h {
				t.Errorf("orientation %d, %s: %dx%d, want %dx%d", o, size, b.Dx(), b.Dy(), w, h)
			}
			want := Render(Orient(quadrants(40, 28), o), 40)
			wb := want.Bounds()
			for _, at := range [][2]int{{1, 1}, {3, 1}, {1, 3}, {3, 3}} {
				g := color.RGBAModel.Convert(got.At(b.Min.X+b.Dx()*at[0]/4, b.Min.Y+b.Dy()*at[1]/4))
				w := color.RGBAModel.Convert(want.At(wb.Min.X+wb.Dx()*at[0]/4, wb.Min.Y+wb.Dy()*at[1]/4))
				if g != w {
					t.Errorf("orientation %d, %s, quarter %v: %v, want %v", o, size, at, g, w)
				}
			}
		}
	}
}

func TestCopiesNeverUpscale(t *testing.T) {
	for size, img := range Copies(quadrants(30, 20), 6) {
		if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 30 {
			t.Errorf("%s: %v, want 20x30", size, b)
		}
	}
}

// Turning a photo upright at full size, or scaling every copy from the full
// original, costs several times the memory of the photo itself.
func TestCopiesMemory(t *testing.T) {
	src := image.NewYCbCr(image.Rect(0, 0, 6000, 2000), image.YCbCrSubsampleRatio420)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	Copies(src, 6)
	runtime.ReadMemStats(&after)
	if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > 300 {
		t.Errorf("Copies of a 12 MP photo allocated %d MB in all, want at most 300", mb)
	}
}
