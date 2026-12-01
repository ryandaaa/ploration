package audioplayer

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

var errNoCover = errors.New("no cover art found")

var folderCoverNames = []string{
	"cover.jpg", "cover.jpeg", "cover.png", "cover.webp",
	"folder.jpg", "folder.jpeg", "folder.png", "folder.webp",
	"front.jpg", "front.jpeg", "front.png",
	"album.jpg", "album.jpeg", "album.png",
}

// ExtractCoverArt returns raw image bytes (JPEG/PNG/WebP) from embedded audio
// tags (ID3v2 APIC, FLAC PICTURE, MP4 covr) or falls back to common cover files
// in the track's directory.
func ExtractCoverArt(path string) ([]byte, error) {
	if path == "" {
		return nil, errNoCover
	}
	ext := strings.ToLower(filepath.Ext(path))
	var data []byte
	var err error

	switch ext {
	case ".mp3":
		data, err = extractID3Cover(path)
	case ".flac":
		data, err = extractFLACCover(path)
	case ".m4a", ".mp4", ".aac":
		data, err = extractMP4Cover(path)
		if err != nil {
			data, err = extractID3Cover(path)
		}
	default:
		data, err = extractID3Cover(path)
	}
	if err == nil && len(data) > 0 {
		return data, nil
	}
	return findFolderCover(filepath.Dir(path))
}

func findFolderCover(dir string) ([]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, errNoCover
	}
	byLower := make(map[string]string, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			byLower[strings.ToLower(e.Name())] = e.Name()
		}
	}
	for _, cand := range folderCoverNames {
		if actual, ok := byLower[cand]; ok {
			b, err := os.ReadFile(filepath.Join(dir, actual))
			if err == nil && len(b) > 0 {
				return b, nil
			}
		}
	}
	return nil, errNoCover
}

func extractID3Cover(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var hdr [10]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil || string(hdr[:3]) != "ID3" {
		return nil, errNoCover
	}
	major := hdr[3]
	if major < 3 || major > 4 {
		return nil, errNoCover
	}
	tagSize := int(hdr[6]&0x7f)<<21 | int(hdr[7]&0x7f)<<14 | int(hdr[8]&0x7f)<<7 | int(hdr[9]&0x7f)
	if tagSize <= 0 || tagSize > 16<<20 {
		return nil, errNoCover
	}
	buf := make([]byte, tagSize)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]

	pos := 0
	for pos+10 <= len(buf) {
		id := string(buf[pos : pos+4])
		if id == "\x00\x00\x00\x00" || strings.TrimRight(id, "\x00") == "" {
			break
		}
		var size int
		if major == 4 {
			size = int(buf[pos+4]&0x7f)<<21 | int(buf[pos+5]&0x7f)<<14 | int(buf[pos+6]&0x7f)<<7 | int(buf[pos+7]&0x7f)
		} else {
			size = int(binary.BigEndian.Uint32(buf[pos+4 : pos+8]))
		}
		pos += 10
		if size <= 0 || pos+size > len(buf) {
			break
		}
		payload := buf[pos : pos+size]
		pos += size
		if id == "APIC" {
			if img := parseAPIC(payload); len(img) > 0 {
				return img, nil
			}
		}
	}
	return nil, errNoCover
}

func parseAPIC(p []byte) []byte {
	if len(p) < 4 {
		return nil
	}
	enc := p[0]
	rest := p[1:]
	// Skip MIME type (null-terminated ASCII)
	mimeEnd := bytes.IndexByte(rest, 0)
	if mimeEnd < 0 || mimeEnd+2 >= len(rest) {
		return nil
	}
	// Skip MIME + NUL + 1-byte picture type
	rest = rest[mimeEnd+2:]
	// Skip description (null-terminated in enc)
	if enc == 1 || enc == 2 {
		for i := 0; i+1 < len(rest); i += 2 {
			if rest[i] == 0 && rest[i+1] == 0 {
				rest = rest[i+2:]
				return rest
			}
		}
		return nil
	}
	descEnd := bytes.IndexByte(rest, 0)
	if descEnd < 0 || descEnd+1 >= len(rest) {
		return nil
	}
	return rest[descEnd+1:]
}

func extractFLACCover(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "fLaC" {
		return nil, errNoCover
	}
	for {
		var bh [4]byte
		if _, err := io.ReadFull(f, bh[:]); err != nil {
			return nil, errNoCover
		}
		isLast := (bh[0] & 0x80) != 0
		btype := bh[0] & 0x7f
		blen := int(bh[1])<<16 | int(bh[2])<<8 | int(bh[3])
		if blen <= 0 || blen > 16<<20 {
			return nil, errNoCover
		}
		if btype == 6 {
			blk := make([]byte, blen)
			if _, err := io.ReadFull(f, blk); err != nil {
				return nil, errNoCover
			}
			if img := parseFLACPicture(blk); len(img) > 0 {
				return img, nil
			}
		} else {
			if _, err := f.Seek(int64(blen), io.SeekCurrent); err != nil {
				return nil, errNoCover
			}
		}
		if isLast {
			break
		}
	}
	return nil, errNoCover
}

func parseFLACPicture(b []byte) []byte {
	// picType(4) + mimeLen(4)
	if len(b) < 8 {
		return nil
	}
	mimeLen := int(binary.BigEndian.Uint32(b[4:8]))
	pos := 8 + mimeLen
	if mimeLen < 0 || pos+4 > len(b) {
		return nil
	}
	descLen := int(binary.BigEndian.Uint32(b[pos : pos+4]))
	pos += 4 + descLen + 16 // skip desc + width(4)+height(4)+depth(4)+colors(4)
	if descLen < 0 || pos+4 > len(b) {
		return nil
	}
	dataLen := int(binary.BigEndian.Uint32(b[pos : pos+4]))
	pos += 4
	if dataLen <= 0 || pos+dataLen > len(b) {
		return nil
	}
	return b[pos : pos+dataLen]
}

func extractMP4Cover(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return findMP4Covr(f, 0, info.Size())
}

func findMP4Covr(r io.ReaderAt, start, end int64) ([]byte, error) {
	pos := start
	var hdr [8]byte
	for pos+8 <= end {
		if _, err := r.ReadAt(hdr[:], pos); err != nil {
			break
		}
		size := int64(binary.BigEndian.Uint32(hdr[0:4]))
		typ := string(hdr[4:8])
		hdrLen := int64(8)
		if size == 1 && pos+16 <= end {
			var ext [8]byte
			if _, err := r.ReadAt(ext[:], pos+8); err != nil {
				break
			}
			size = int64(binary.BigEndian.Uint64(ext[:]))
			hdrLen = 16
		} else if size == 0 {
			size = end - pos
		}
		if size < hdrLen || pos+size > end {
			break
		}
		childStart := pos + hdrLen
		childEnd := pos + size
		switch typ {
		case "moov", "udta", "ilst", "covr":
			if img, err := findMP4Covr(r, childStart, childEnd); err == nil && len(img) > 0 {
				return img, nil
			}
		case "meta":
			// FullBox: 4-byte version/flags before child atoms
			if childStart+4 <= childEnd {
				if img, err := findMP4Covr(r, childStart+4, childEnd); err == nil && len(img) > 0 {
					return img, nil
				}
			}
		case "data":
			// 8-byte data header (version/flags + reserved) before raw image bytes
			if childStart+8 < childEnd && (childEnd-childStart-8) <= 16<<20 {
				img := make([]byte, childEnd-childStart-8)
				if _, err := r.ReadAt(img, childStart+8); err == nil {
					return img, nil
				}
			}
		}
		pos += size
	}
	return nil, errNoCover
}
