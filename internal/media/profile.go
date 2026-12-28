package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
)

const (
	// maxProfile bounds a color profile. Camera and display profiles are a few
	// KB; only printer profiles, which no photo should carry, are larger.
	maxProfile = 1 << 20
	// maxProfilePart is the most profile bytes one JPEG segment can hold.
	maxProfilePart = 0xFFFF - 2 - 14
	iccHeaderSize  = 128
)

var (
	iccMarker    = []byte("ICC_PROFILE\x00")
	pngSignature = []byte("\x89PNG\r\n\x1a\n")
)

// readProfile returns the RGB color profile embedded in a JPEG or PNG, or nil
// when there is none that applies. Go's decoders ignore profiles, so a copy of
// an Adobe RGB or Display P3 photo would show the wrong colors without it.
// Profiles for other color spaces are dropped: decoding has already turned
// those pixels into RGB.
func readProfile(data []byte, mime string) []byte {
	var p []byte
	switch mime {
	case "image/jpeg":
		p = jpegProfile(data)
	case "image/png":
		p = pngProfile(data)
	}
	if len(p) < iccHeaderSize || len(p) > maxProfile ||
		uint64(binary.BigEndian.Uint32(p)) != uint64(len(p)) ||
		string(p[16:20]) != "RGB " || string(p[36:40]) != "acsp" {
		return nil
	}
	return p
}

// jpegProfile joins the numbered APP2 parts of a profile, or returns nil when
// any is missing, repeated or misnumbered.
func jpegProfile(data []byte) []byte {
	var parts [][]byte
	found, ok := 0, true
	jpegSegments(data, func(marker byte, seg []byte) bool {
		if marker != 0xE2 || !bytes.HasPrefix(seg, iccMarker) || len(seg) < len(iccMarker)+2 {
			return true
		}
		seq, count := int(seg[len(iccMarker)]), int(seg[len(iccMarker)+1])
		if parts == nil {
			parts = make([][]byte, count)
		}
		if count != len(parts) || seq < 1 || seq > count || parts[seq-1] != nil {
			ok = false
			return false
		}
		parts[seq-1] = seg[len(iccMarker)+2:]
		found++
		return true
	})
	if !ok || found != len(parts) {
		return nil
	}
	return bytes.Join(parts, nil)
}

// pngProfile inflates a PNG's iCCP chunk, or returns nil.
func pngProfile(data []byte) []byte {
	if !bytes.HasPrefix(data, pngSignature) {
		return nil
	}
	for b := data[len(pngSignature):]; len(b) >= 12; {
		n := uint64(binary.BigEndian.Uint32(b))
		if n > uint64(len(b)-12) {
			return nil
		}
		kind, body := string(b[4:8]), b[8:8+n]
		b = b[12+n:]
		switch kind {
		case "IDAT": // the profile comes before the image
			return nil
		case "iCCP":
			// A name, a zero byte, the compression method (always 0), then
			// the zlib stream.
			i := bytes.IndexByte(body, 0)
			if i < 0 || i+2 > len(body) || body[i+1] != 0 {
				return nil
			}
			z, err := zlib.NewReader(bytes.NewReader(body[i+2:]))
			if err != nil {
				return nil
			}
			p, err := io.ReadAll(io.LimitReader(z, maxProfile+1))
			if err != nil {
				return nil
			}
			return p
		}
	}
	return nil
}

// profileSegments splits a profile into JPEG APP2 segments. nil gives none.
func profileSegments(p []byte) []byte {
	var out []byte
	count := (len(p) + maxProfilePart - 1) / maxProfilePart
	for seq := 1; seq <= count; seq++ {
		part := p[:min(len(p), maxProfilePart)]
		p = p[len(part):]
		out = append(out, 0xFF, 0xE2)
		out = binary.BigEndian.AppendUint16(out, uint16(2+14+len(part)))
		out = append(out, iccMarker...)
		out = append(out, byte(seq), byte(count))
		out = append(out, part...)
	}
	return out
}
