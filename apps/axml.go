package apps

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"io"
	"strings"
)

// apkPackage opens an APK (a zip) and reads the package name out of its binary
// AndroidManifest.xml. Returns "" if it can't be determined - callers fall back
// to the obb filename or ask the user.
func apkPackage(path string) string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return ""
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "AndroidManifest.xml" {
			rc, err := f.Open()
			if err != nil {
				return ""
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				return ""
			}
			pkg, _ := axmlPackage(data)
			return pkg
		}
	}
	return ""
}

// axmlPackage parses Android binary XML just far enough to return the "package"
// attribute of the <manifest> element.
func axmlPackage(data []byte) (string, error) {
	if len(data) < 8 {
		return "", errors.New("short")
	}
	if le16(data, 0) != 0x0003 { // RES_XML_TYPE
		return "", errors.New("not binary xml")
	}
	pos := 8 // after file header (type u16, headerSize u16, fileSize u32)
	var pool []string

	for pos+8 <= len(data) {
		cType := le16(data, pos)
		cSize := int(le32(data, pos+4))
		if cSize < 8 || pos+cSize > len(data) {
			break
		}
		switch cType {
		case 0x0001: // RES_STRING_POOL_TYPE
			pool = parseStringPool(data[pos : pos+cSize])
		case 0x0102: // RES_XML_START_ELEMENT_TYPE
			// header(8) line(4) comment(4) ns(4) name(4) then attrs
			base := pos + 8
			nameIdx := int(le32(data, base+12))
			attrStart := int(le16(data, base+16))
			attrCount := int(le16(data, base+20))
			name := poolGet(pool, nameIdx)
			if name == "manifest" {
				// attributeStart is measured from the attrExt struct, which
				// begins 8 bytes past the node header (after line + comment).
				ap := base + 8 + attrStart
				for i := 0; i < attrCount; i++ {
					off := ap + i*20 // each attribute is 5 u32
					if off+20 > pos+cSize {
						break
					}
					aName := poolGet(pool, int(le32(data, off+4)))
					aRaw := int(le32(data, off+8))
					if aName == "package" && aRaw != -1 {
						if v := poolGet(pool, aRaw); v != "" {
							return v, nil
						}
					}
				}
				return "", errors.New("no package attr")
			}
		}
		pos += cSize
	}
	return "", errors.New("manifest element not found")
}

func parseStringPool(chunk []byte) []string {
	if len(chunk) < 28 {
		return nil
	}
	count := int(le32(chunk, 8))
	flags := le32(chunk, 16)
	stringsStart := int(le32(chunk, 20))
	utf8 := flags&0x100 != 0
	out := make([]string, count)
	offBase := 28
	for i := 0; i < count; i++ {
		if offBase+i*4+4 > len(chunk) {
			break
		}
		so := stringsStart + int(le32(chunk, offBase+i*4))
		if so < 0 || so >= len(chunk) {
			continue
		}
		out[i] = readPoolString(chunk, so, utf8)
	}
	return out
}

func readPoolString(b []byte, off int, utf8 bool) string {
	if utf8 {
		// skip "number of characters" length, then the "number of bytes" length
		_, off = decodeLen8(b, off)
		n, off := decodeLen8(b, off)
		if off+n > len(b) {
			n = len(b) - off
		}
		return string(b[off : off+n])
	}
	// UTF-16
	n, off := decodeLen16(b, off)
	end := off + n*2
	if end > len(b) {
		end = len(b)
	}
	u := make([]uint16, 0, n)
	for i := off; i+1 < end; i += 2 {
		u = append(u, binary.LittleEndian.Uint16(b[i:]))
	}
	return strings.ToValidUTF8(string(utf16Decode(u)), "")
}

func decodeLen8(b []byte, off int) (int, int) {
	if off >= len(b) {
		return 0, off
	}
	n := int(b[off])
	off++
	if n&0x80 != 0 {
		n = (n&0x7f)<<8 | int(b[off])
		off++
	}
	return n, off
}

func decodeLen16(b []byte, off int) (int, int) {
	if off+1 >= len(b) {
		return 0, off
	}
	n := int(binary.LittleEndian.Uint16(b[off:]))
	off += 2
	if n&0x8000 != 0 {
		n = (n&0x7fff)<<16 | int(binary.LittleEndian.Uint16(b[off:]))
		off += 2
	}
	return n, off
}

func utf16Decode(u []uint16) []rune {
	out := make([]rune, 0, len(u))
	for i := 0; i < len(u); i++ {
		c := u[i]
		if c >= 0xd800 && c < 0xdc00 && i+1 < len(u) {
			c2 := u[i+1]
			if c2 >= 0xdc00 && c2 < 0xe000 {
				out = append(out, (rune(c-0xd800)<<10|rune(c2-0xdc00))+0x10000)
				i++
				continue
			}
		}
		out = append(out, rune(c))
	}
	return out
}

func poolGet(pool []string, i int) string {
	if i < 0 || i >= len(pool) {
		return ""
	}
	return pool[i]
}

func le16(b []byte, o int) int {
	if o+2 > len(b) {
		return 0
	}
	return int(binary.LittleEndian.Uint16(b[o:]))
}
func le32(b []byte, o int) int64 {
	if o+4 > len(b) {
		return 0
	}
	return int64(binary.LittleEndian.Uint32(b[o:]))
}
