package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"time"

	"golang.org/x/image/draw"
)

// The browser's rules for web copies (web/src/shared/photoSizes.ts and
// web/src/lib/resize.ts): long edges of 400, 800, 1600 and 2560 px, never
// upscaled, on white, JPEG quality 0.82 and 0.9 for the large one.
var longEdges = map[Size]int{Small: 400, Tile: 800, Medium: 1600, Large: 2560}

func jpegQuality(s Size) int {
	if s == Large {
		return 90
	}
	return 82
}

// LongEdge is the most pixels the longer side of a size may have.
func LongEdge(s Size) int { return longEdges[s] }

// maxPixels bounds the decoded size of an original, so a file claiming more
// than this is refused before it is decoded. Peak memory is well above the
// decoded image itself, because the resize (CatmullRom) allocates a temporary
// buffer: a rebuild peaks at about 500 MB on 24 MP originals, 650 MB on 45 MP
// and 1.2 GB at this cap.
const maxPixels = 150_000_000

var (
	ErrUnsupported = errors.New("media: unsupported image type")
	ErrTooManyPx   = errors.New("media: image has too many pixels")
)

// MaxOriginalBytes is the largest original Palla accepts or reads back.
const MaxOriginalBytes = 200 << 20

// Original is a decoded original.
type Original struct {
	// Image is as stored, not yet turned upright.
	Image image.Image
	// Orientation and TakenAt come from a JPEG's EXIF (see ReadEXIF); a PNG
	// gives 1 and nil.
	Orientation int
	TakenAt     *time.Time
	// Profile is the ICC color profile the pixel values are in, or nil for
	// plain sRGB.
	Profile []byte
}

// Decode reads a JPEG or PNG original.
func Decode(r io.Reader, mime string) (Original, error) {
	var decode func(io.Reader) (image.Image, error)
	var config func(io.Reader) (image.Config, error)
	switch mime {
	case "image/jpeg":
		decode, config = jpeg.Decode, jpeg.DecodeConfig
	case "image/png":
		decode, config = png.Decode, png.DecodeConfig
	default:
		return Original{}, fmt.Errorf("%w: %q", ErrUnsupported, mime)
	}
	data, err := readCapped(r, MaxOriginalBytes)
	if err != nil {
		return Original{}, fmt.Errorf("media: read original: %w", err)
	}
	cfg, err := config(bytes.NewReader(data))
	if err != nil {
		return Original{}, fmt.Errorf("media: decode %s: %w", mime, err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return Original{}, fmt.Errorf("%w: %dx%d", ErrTooManyPx, cfg.Width, cfg.Height)
	}
	o := Original{Orientation: 1, Profile: readProfile(data, mime)}
	if mime == "image/jpeg" {
		o.Orientation, o.TakenAt = ReadEXIF(data)
	}
	o.Image, err = decode(bytes.NewReader(data))
	if err != nil {
		return Original{}, fmt.Errorf("media: decode %s: %w", mime, err)
	}
	return o, nil
}

// readCapped reads all of r, refusing more than limit bytes: the file in Drive
// may have been replaced by a bigger one since it was uploaded.
func readCapped(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("larger than %d bytes", limit)
	}
	return data, nil
}

// Orient turns a stored image upright for its EXIF orientation (1-8).
// Orientation 1 or an unknown value returns img itself; 5-8 swap width and
// height.
func Orient(img image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return img
	}
	src := toRGBA(img)
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		row := src.Pix[y*src.Stride : y*src.Stride+w*4]
		for x := 0; x < w; x++ {
			var dx, dy int
			switch orientation {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			i := dy*dst.Stride + dx*4
			copy(dst.Pix[i:i+4], row[x*4:x*4+4])
		}
	}
	return dst
}

// toRGBA returns img as an *image.RGBA whose bounds start at (0, 0).
func toRGBA(img image.Image) *image.RGBA {
	if r, ok := img.(*image.RGBA); ok && r.Rect.Min == (image.Point{}) {
		return r
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, img, b.Min, draw.Src)
	return out
}

// Fit scales w x h so the longer side is at most longEdge, never up, with
// the same rounding as fitWithin in resize.ts (Math.round, at least 1 px).
func Fit(w, h, longEdge int) (int, int) {
	scale := math.Min(1, float64(longEdge)/float64(max(w, h)))
	round := func(v int) int { return max(1, int(math.Floor(float64(v)*scale+0.5))) }
	return round(w), round(h)
}

// Render scales img to fit longEdge with Catmull-Rom over a white
// background, so transparent pixels come out white as they do in the browser.
func Render(img image.Image, longEdge int) image.Image {
	b := img.Bounds()
	w, h := Fit(b.Dx(), b.Dy(), longEdge)
	return scale(img, w, h)
}

func scale(img image.Image, w, h int) image.Image {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Rect, img, img.Bounds(), draw.Over, nil)
	return dst
}

// EncodeJPEG writes img as a JPEG at the browser's quality for that size.
// profile is the ICC profile img's pixel values are in; nil means sRGB.
func EncodeJPEG(w io.Writer, img image.Image, s Size, profile []byte) error {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality(s)}); err != nil {
		return err
	}
	// The encoder has no option for a profile, so its segments go in right
	// after the two-byte start-of-image marker.
	soi, rest := buf.Bytes()[:2], buf.Bytes()[2:]
	for _, b := range [][]byte{soi, profileSegments(profile), rest} {
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return nil
}

// Copies renders every size of a stored image, upright for its EXIF
// orientation. Only the large copy is scaled from the original; it is turned
// upright afterwards, and the smaller ones are scaled from it, so the original
// is never held twice and the resize buffer is allocated at full size once.
func Copies(img image.Image, orientation int) map[Size]image.Image {
	w, h := uprightSize(img, orientation)
	large := Orient(Render(img, LongEdge(Large)), orientation)
	copies := map[Size]image.Image{Large: large}
	for _, size := range Sizes {
		if size != Large {
			// Sized from the original, not from the already rounded large copy.
			cw, ch := Fit(w, h, LongEdge(size))
			copies[size] = scale(large, cw, ch)
		}
	}
	return copies
}

// uprightSize is the size of a stored image once turned upright.
func uprightSize(img image.Image, orientation int) (w, h int) {
	b := img.Bounds()
	if orientation >= 5 && orientation <= 8 {
		return b.Dy(), b.Dx()
	}
	return b.Dx(), b.Dy()
}
