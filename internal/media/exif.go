package media

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	tagOrientation      = 0x0112
	tagExifIFD          = 0x8769
	tagDateTimeOriginal = 0x9003

	typeASCII = 2
	typeShort = 3
	typeLong  = 4
	typeIFD   = 13
)

var exifHeader = []byte("Exif\x00\x00")

// ReadEXIF returns the EXIF orientation (1-8) and DateTimeOriginal of a JPEG.
// The date is the camera's wall clock stored as if it were UTC, the same
// instant the browser sends; any offset after it is ignored. Absent,
// malformed or truncated data gives (1, nil): every offset and count is
// checked against the segment, so it never reads past it.
func ReadEXIF(jpeg []byte) (orientation int, takenAt *time.Time) {
	tiff := findExif(jpeg)
	if tiff == nil {
		return 1, nil
	}
	o, taken, ok := parseTIFF(tiff)
	if !ok {
		return 1, nil
	}
	return o, taken
}

// findExif returns the TIFF block of a JPEG's first APP1 Exif segment, or nil.
func findExif(b []byte) (tiff []byte) {
	jpegSegments(b, func(marker byte, seg []byte) bool {
		if marker == 0xE1 && bytes.HasPrefix(seg, exifHeader) {
			tiff = seg[len(exifHeader):]
			return false
		}
		return true
	})
	return tiff
}

// jpegSegments calls visit with each JPEG segment before the image data, until
// visit returns false or the file stops making sense.
func jpegSegments(b []byte, visit func(marker byte, seg []byte) bool) {
	if len(b) < 2 || b[0] != 0xFF || b[1] != 0xD8 {
		return
	}
	pos := 2
	for pos+1 < len(b) {
		if b[pos] != 0xFF {
			return
		}
		marker := b[pos+1]
		switch {
		case marker == 0xFF: // fill byte
			pos++
			continue
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // no length
			pos += 2
			continue
		case marker == 0xD9 || marker == 0xDA: // end of image, start of scan
			return
		}
		if pos+4 > len(b) {
			return
		}
		n := int(binary.BigEndian.Uint16(b[pos+2:]))
		if n < 2 || pos+2+n > len(b) {
			return
		}
		if !visit(marker, b[pos+4:pos+2+n]) {
			return
		}
		pos += 2 + n
	}
}

type ifdEntry struct {
	tag, typ uint16
	count    uint32
	value    []byte // the 4-byte value field
}

// readIFD returns the entries of the IFD at off, or false if any part of it
// lies outside t.
func readIFD(t []byte, order binary.ByteOrder, off uint32) ([]ifdEntry, bool) {
	if uint64(off)+2 > uint64(len(t)) {
		return nil, false
	}
	count := uint64(order.Uint16(t[off:]))
	start := uint64(off) + 2
	if start+count*12 > uint64(len(t)) {
		return nil, false
	}
	entries := make([]ifdEntry, 0, count)
	for i := uint64(0); i < count; i++ {
		e := t[start+i*12 : start+i*12+12]
		entries = append(entries, ifdEntry{
			tag:   order.Uint16(e[0:]),
			typ:   order.Uint16(e[2:]),
			count: order.Uint32(e[4:]),
			value: e[8:12],
		})
	}
	return entries, true
}

func parseTIFF(t []byte) (orientation int, takenAt *time.Time, ok bool) {
	if len(t) < 8 {
		return 0, nil, false
	}
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0, nil, false
	}
	if order.Uint16(t[2:]) != 42 {
		return 0, nil, false
	}
	ifd0, ok := readIFD(t, order, order.Uint32(t[4:]))
	if !ok {
		return 0, nil, false
	}
	orientation = 1
	exifOff, hasExif := uint32(0), false
	for _, e := range ifd0 {
		switch e.tag {
		case tagOrientation:
			if e.typ == typeShort && e.count >= 1 {
				if v := int(order.Uint16(e.value)); v >= 1 && v <= 8 {
					orientation = v
				}
			}
		case tagExifIFD:
			if (e.typ == typeLong || e.typ == typeIFD) && e.count == 1 {
				exifOff, hasExif = order.Uint32(e.value), true
			}
		}
	}
	if !hasExif {
		return orientation, nil, true
	}
	sub, ok := readIFD(t, order, exifOff)
	if !ok {
		// A bad sub-IFD pointer costs only the capture time.
		return orientation, nil, true
	}
	for _, e := range sub {
		if e.tag != tagDateTimeOriginal || e.typ != typeASCII {
			continue
		}
		var raw []byte
		if e.count <= 4 {
			raw = e.value[:e.count]
		} else {
			off := uint64(order.Uint32(e.value))
			if off+uint64(e.count) > uint64(len(t)) {
				return orientation, nil, true
			}
			raw = t[off : off+uint64(e.count)]
		}
		takenAt = parseExifTime(raw)
		break
	}
	return orientation, takenAt, true
}

var exifTime = regexp.MustCompile(`^(\d{4}):(\d{2}):(\d{2})[ T](\d{2}):(\d{2}):(\d{2})`)

// parseExifTime reads "YYYY:MM:DD HH:MM:SS" as the browser's readTakenAt
// does: leading and trailing space ignored, anything after the seconds
// ignored, impossible dates (month 13, 0000:00:00) refused.
func parseExifTime(raw []byte) *time.Time {
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	m := exifTime.FindStringSubmatch(strings.TrimSpace(string(raw)))
	if m == nil {
		return nil
	}
	var n [6]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	t := time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], 0, time.UTC)
	if n[0] < 1 || t.Year() != n[0] || int(t.Month()) != n[1] || t.Day() != n[2] ||
		t.Hour() != n[3] || t.Minute() != n[4] || t.Second() != n[5] {
		return nil
	}
	return &t
}
