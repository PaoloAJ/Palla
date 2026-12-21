package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"
)

// tiffEXIF builds a TIFF block with IFD0 holding Orientation and a pointer
// to an Exif sub-IFD holding DateTimeOriginal, in the given byte order.
func tiffEXIF(order binary.ByteOrder, orientation uint16, date string) []byte {
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, order, v) }
	if order == binary.ByteOrder(binary.LittleEndian) {
		b.WriteString("II")
	} else {
		b.WriteString("MM")
	}
	w(uint16(42))
	w(uint32(8)) // IFD0 right after the header
	// IFD0: two entries, then the next-IFD offset.
	w(uint16(2))
	w(uint16(0x0112)) // Orientation
	w(uint16(3))      // SHORT
	w(uint32(1))
	w(orientation)
	w(uint16(0))
	exifIFD := uint32(8 + 2 + 2*12 + 4)
	w(uint16(0x8769)) // Exif IFD pointer
	w(uint16(4))      // LONG
	w(uint32(1))
	w(exifIFD)
	w(uint32(0))
	// Exif IFD: one entry, DateTimeOriginal as ASCII stored after the IFD.
	value := append([]byte(date), 0)
	w(uint16(1))
	w(uint16(0x9003))
	w(uint16(2)) // ASCII
	w(uint32(len(value)))
	w(exifIFD + 2 + 12 + 4)
	w(uint32(0))
	b.Write(value)
	return b.Bytes()
}

// app1 wraps a TIFF block in a JPEG APP1 Exif segment.
func app1(tiff []byte) []byte {
	payload := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	return append(seg, payload...)
}

// withAPP1 returns a JPEG with the segments inserted right after SOI.
func withAPP1(jpg []byte, segs ...[]byte) []byte {
	out := append([]byte{}, jpg[:2]...)
	for _, s := range segs {
		out = append(out, s...)
	}
	return append(out, jpg[2:]...)
}

func tinyJPEG(t testing.TB) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	img.Set(0, 0, color.RGBA{255, 0, 0, 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var orders = map[string]binary.ByteOrder{"big-endian": binary.BigEndian, "little-endian": binary.LittleEndian}

func TestReadEXIF(t *testing.T) {
	want := time.Date(2026, 12, 18, 14, 3, 22, 0, time.UTC)
	for name, order := range orders {
		t.Run(name, func(t *testing.T) {
			jpg := withAPP1(tinyJPEG(t), app1(tiffEXIF(order, 6, "2026:12:18 14:03:22")))
			o, taken := ReadEXIF(jpg)
			if o != 6 {
				t.Errorf("orientation = %d, want 6", o)
			}
			if taken == nil || !taken.Equal(want) || taken.Location() != time.UTC {
				t.Errorf("takenAt = %v, want %v", taken, want)
			}
		})
	}
}

func TestReadEXIFSkipsOtherSegments(t *testing.T) {
	xmp := []byte("http://ns.adobe.com/xap/1.0/\x00<x/>")
	seg := []byte{0xFF, 0xE1, 0, byte(len(xmp) + 2)}
	jpg := withAPP1(tinyJPEG(t), append(seg, xmp...), app1(tiffEXIF(binary.LittleEndian, 3, "2020:01:02 03:04:05")))
	if o, taken := ReadEXIF(jpg); o != 3 || taken == nil {
		t.Errorf("got (%d, %v), want orientation 3 and a time", o, taken)
	}
}

func TestReadEXIFAbsentOrBroken(t *testing.T) {
	good := tiffEXIF(binary.BigEndian, 6, "2026:12:18 14:03:22")
	mutate := func(f func(b []byte) []byte) []byte {
		return f(append([]byte{}, good...))
	}
	cases := map[string][]byte{
		"no APP1":  tinyJPEG(t),
		"empty":    nil,
		"not jpeg": []byte("GIF89a......"),
		"IFD0 count past the end": withAPP1(tinyJPEG(t), app1(mutate(func(b []byte) []byte {
			binary.BigEndian.PutUint16(b[8:], 0xFFFF)
			return b
		}))),
		"IFD0 offset past the end": withAPP1(tinyJPEG(t), app1(mutate(func(b []byte) []byte {
			binary.BigEndian.PutUint32(b[4:], 0xFFFFFFF0)
			return b
		}))),
		"truncated segment": func() []byte {
			seg := app1(good)
			return append([]byte{0xFF, 0xD8}, seg[:len(seg)-10]...)
		}(),
		"bad byte order": withAPP1(tinyJPEG(t), app1(mutate(func(b []byte) []byte {
			b[0], b[1] = 'X', 'X'
			return b
		}))),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if o, taken := ReadEXIF(data); o != 1 || taken != nil {
				t.Errorf("got (%d, %v), want (1, nil)", o, taken)
			}
		})
	}
}

// A bad pointer into the Exif sub-IFD costs only the capture time: the
// orientation already read from IFD0 is kept.
func TestReadEXIFBadSubIFDKeepsOrientation(t *testing.T) {
	good := tiffEXIF(binary.BigEndian, 6, "2026:12:18 14:03:22")
	for name, mutate := range map[string]func(b []byte){
		"Exif IFD offset past the end": func(b []byte) { binary.BigEndian.PutUint32(b[8+2+12+8:], 0x7FFFFFFF) },
		"date offset past the end":     func(b []byte) { binary.BigEndian.PutUint32(b[38+2+8:], 0xFFFFFFFF) },
	} {
		t.Run(name, func(t *testing.T) {
			b := append([]byte{}, good...)
			mutate(b)
			o, taken := ReadEXIF(withAPP1(tinyJPEG(t), app1(b)))
			if o != 6 || taken != nil {
				t.Errorf("got (%d, %v), want (6, nil)", o, taken)
			}
		})
	}
}

func TestReadEXIFBadValues(t *testing.T) {
	for name, tc := range map[string]struct {
		orientation uint16
		date        string
		wantO       int
		wantTaken   bool
	}{
		"orientation 9":      {9, "2026:12:18 14:03:22", 1, true},
		"orientation 0":      {0, "2026:12:18 14:03:22", 1, true},
		"blank date":         {6, "    :  :     :  :  ", 6, false},
		"zero date":          {6, "0000:00:00 00:00:00", 6, false},
		"month 13":           {6, "2026:13:18 14:03:22", 6, false},
		"Feb 30":             {6, "2026:02:30 14:03:22", 6, false},
		"T separator":        {6, "2026:12:18T14:03:22", 6, true},
		"trailing offset":    {6, "2026:12:18 14:03:22+09:00", 6, true},
		"surrounding spaces": {6, " 2026:12:18 14:03:22 ", 6, true},
	} {
		t.Run(name, func(t *testing.T) {
			jpg := withAPP1(tinyJPEG(t), app1(tiffEXIF(binary.LittleEndian, tc.orientation, tc.date)))
			o, taken := ReadEXIF(jpg)
			if o != tc.wantO || (taken != nil) != tc.wantTaken {
				t.Errorf("got (%d, %v), want orientation %d, time %v", o, taken, tc.wantO, tc.wantTaken)
			}
			if taken != nil && taken.Hour() != 14 {
				t.Errorf("time shifted: %v", taken)
			}
		})
	}
}

func FuzzReadEXIF(f *testing.F) {
	jpg := tinyJPEG(f)
	for _, order := range orders {
		tiff := tiffEXIF(order, 6, "2026:12:18 14:03:22")
		f.Add(withAPP1(jpg, app1(tiff)))
		f.Add(withAPP1(jpg[:2], app1(tiff)))
		f.Add(app1(tiff)[:20])
	}
	f.Add(jpg)
	f.Add([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x02})
	f.Fuzz(func(t *testing.T, data []byte) {
		o, _ := ReadEXIF(data)
		if o < 1 || o > 8 {
			t.Fatalf("orientation %d out of range", o)
		}
	})
}
