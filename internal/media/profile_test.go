package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image/jpeg"
	"testing"
)

// iccProfile is a stand-in profile: a valid header for the color space, then
// filler up to size bytes.
func iccProfile(space string, size int) []byte {
	p := make([]byte, size)
	for i := range p {
		p[i] = byte(i * 31 % 251)
	}
	binary.BigEndian.PutUint32(p, uint32(size))
	copy(p[16:], space)
	copy(p[36:], "acsp")
	return p
}

// iccAPP2 is one JPEG segment carrying part seq of count of a profile.
func iccAPP2(part []byte, seq, count byte) []byte {
	seg := []byte{0xFF, 0xE2}
	seg = binary.BigEndian.AppendUint16(seg, uint16(2+14+len(part)))
	seg = append(seg, "ICC_PROFILE\x00"...)
	seg = append(seg, seq, count)
	return append(seg, part...)
}

// withICCP adds an iCCP chunk holding profile right after a PNG's IHDR.
func withICCP(png, profile []byte) []byte {
	var body bytes.Buffer
	body.WriteString("iCCP" + "Some profile\x00\x00")
	z := zlib.NewWriter(&body)
	z.Write(profile)
	z.Close()
	chunk := binary.BigEndian.AppendUint32(nil, uint32(body.Len()-4))
	chunk = append(chunk, body.Bytes()...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(body.Bytes()))
	const afterIHDR = 8 + 12 + 13
	return append(append(bytes.Clone(png[:afterIHDR]), chunk...), png[afterIHDR:]...)
}

func TestReadProfileJPEG(t *testing.T) {
	jpg := tinyJPEG(t)
	small, big := iccProfile("RGB ", 560), iccProfile("RGB ", 70_000)
	for name, tc := range map[string]struct {
		segs [][]byte
		want []byte
	}{
		"none":            {nil, nil},
		"one segment":     {[][]byte{iccAPP2(small, 1, 1)}, small},
		"two segments":    {[][]byte{iccAPP2(big[:65_000], 1, 2), iccAPP2(big[65_000:], 2, 2)}, big},
		"out of order":    {[][]byte{iccAPP2(big[65_000:], 2, 2), iccAPP2(big[:65_000], 1, 2)}, big},
		"part missing":    {[][]byte{iccAPP2(big[:65_000], 1, 2)}, nil},
		"part twice":      {[][]byte{iccAPP2(small, 1, 2), iccAPP2(small, 1, 2)}, nil},
		"part zero":       {[][]byte{iccAPP2(small, 0, 1)}, nil},
		"past the count":  {[][]byte{iccAPP2(small, 3, 2)}, nil},
		"counts disagree": {[][]byte{iccAPP2(small, 1, 1), iccAPP2(small, 2, 2)}, nil},
		"print colors":    {[][]byte{iccAPP2(iccProfile("CMYK", 560), 1, 1)}, nil},
		"gray":            {[][]byte{iccAPP2(iccProfile("GRAY", 560), 1, 1)}, nil},
		"too short":       {[][]byte{iccAPP2([]byte("acsp"), 1, 1)}, nil},
		"cut off":         {[][]byte{iccAPP2(small[:300], 1, 1)}, nil},
	} {
		if got := readProfile(withAPP1(jpg, tc.segs...), "image/jpeg"); !bytes.Equal(got, tc.want) {
			t.Errorf("%s: got %d bytes, want %d", name, len(got), len(tc.want))
		}
	}
}

func TestReadProfilePNG(t *testing.T) {
	png := transparentPNG(t, 2, 2)
	profile := iccProfile("RGB ", 3000)
	if got := readProfile(withICCP(png, profile), "image/png"); !bytes.Equal(got, profile) {
		t.Errorf("got %d bytes, want %d", len(got), len(profile))
	}
	if got := readProfile(png, "image/png"); got != nil {
		t.Errorf("no profile: got %d bytes", len(got))
	}
	// A small chunk that inflates past the cap is dropped.
	if got := readProfile(withICCP(png, iccProfile("RGB ", maxProfile+1)), "image/png"); got != nil {
		t.Errorf("oversized: got %d bytes", len(got))
	}
	// Every truncation is survived.
	whole := withICCP(png, profile)
	for n := range whole {
		readProfile(whole[:n], "image/png")
	}
}

// A copy keeps the colors of its original: the pixel values mean nothing
// without the profile they were written for.
func TestDecodeEncodeKeepsProfile(t *testing.T) {
	for _, size := range []int{560, 70_000, 65_519, 65_520} {
		profile := iccProfile("RGB ", size)
		src := withICCP(transparentPNG(t, 4, 4), profile)
		orig, err := Decode(bytes.NewReader(src), "image/png")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := EncodeJPEG(&out, orig.Image, Small, orig.Profile); err != nil {
			t.Fatal(err)
		}
		if got := readProfile(out.Bytes(), "image/jpeg"); !bytes.Equal(got, profile) {
			t.Errorf("%d byte profile: copy carries %d bytes", size, len(got))
		}
		if _, err := jpeg.Decode(&out); err != nil {
			t.Errorf("%d byte profile: copy doesn't decode: %v", size, err)
		}
	}
}

func TestReadOriginalCap(t *testing.T) {
	if b, err := readCapped(bytes.NewReader(make([]byte, 10)), 10); err != nil || len(b) != 10 {
		t.Errorf("at the cap: %d bytes, %v", len(b), err)
	}
	if _, err := readCapped(bytes.NewReader(make([]byte, 11)), 10); err == nil {
		t.Error("past the cap: no error")
	}
}

func FuzzReadProfile(f *testing.F) {
	f.Add(withAPP1(tinyJPEG(f), iccAPP2(iccProfile("RGB ", 560), 1, 1)))
	f.Add(withICCP(transparentPNG(f, 2, 2), iccProfile("RGB ", 560)))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, mime := range []string{"image/jpeg", "image/png"} {
			if p := readProfile(b, mime); len(p) > maxProfile {
				t.Fatalf("profile of %d bytes", len(p))
			}
		}
	})
}
