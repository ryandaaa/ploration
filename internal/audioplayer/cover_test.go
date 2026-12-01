package audioplayer

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractCoverArtFolderFallback(t *testing.T) {
	dir := t.TempDir()
	track := filepath.Join(dir, "01_song.wav")
	if err := os.WriteFile(track, []byte("RIFF0000WAVE"), 0o644); err != nil {
		t.Fatal(err)
	}
	coverBytes := []byte("\x89PNG\r\n\x1a\nFAKEPNG")
	if err := os.WriteFile(filepath.Join(dir, "Cover.PNG"), coverBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ExtractCoverArt(track)
	if err != nil {
		t.Fatalf("ExtractCoverArt folder fallback: %v", err)
	}
	if !bytes.Equal(got, coverBytes) {
		t.Fatalf("got %q, want %q", got, coverBytes)
	}
}

func TestExtractCoverArtID3v2APIC(t *testing.T) {
	dir := t.TempDir()
	mp3 := filepath.Join(dir, "track.mp3")
	imgPayload := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10}

	// Build APIC frame payload: enc(0) + "image/jpeg\x00" + picType(3) + "cover\x00" + imgPayload
	var apic bytes.Buffer
	apic.WriteByte(0)
	apic.WriteString("image/jpeg\x00")
	apic.WriteByte(3)
	apic.WriteString("cover\x00")
	apic.Write(imgPayload)

	var frame bytes.Buffer
	frame.WriteString("APIC")
	_ = binary.Write(&frame, binary.BigEndian, uint32(apic.Len()))
	frame.Write([]byte{0, 0})
	frame.Write(apic.Bytes())

	sz := frame.Len()
	hdr := []byte{
		'I', 'D', '3', 3, 0, 0,
		byte((sz >> 21) & 0x7f), byte((sz >> 14) & 0x7f), byte((sz >> 7) & 0x7f), byte(sz & 0x7f),
	}
	if err := os.WriteFile(mp3, append(hdr, frame.Bytes()...), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ExtractCoverArt(mp3)
	if err != nil {
		t.Fatalf("ExtractCoverArt ID3v2: %v", err)
	}
	if !bytes.Equal(got, imgPayload) {
		t.Fatalf("got %x, want %x", got, imgPayload)
	}
}

func TestExtractCoverArtFLACPicture(t *testing.T) {
	dir := t.TempDir()
	flacPath := filepath.Join(dir, "track.flac")
	imgPayload := []byte("\x89PNG\r\n\x1a\nFLACIMG")

	var pic bytes.Buffer
	_ = binary.Write(&pic, binary.BigEndian, uint32(3))
	_ = binary.Write(&pic, binary.BigEndian, uint32(len("image/png")))
	pic.WriteString("image/png")
	_ = binary.Write(&pic, binary.BigEndian, uint32(0)) // empty desc
	pic.Write(make([]byte, 16))                         // width/height/depth/colors
	_ = binary.Write(&pic, binary.BigEndian, uint32(len(imgPayload)))
	pic.Write(imgPayload)

	blen := pic.Len()
	blkHdr := []byte{
		0x80 | 6, // isLast=1, type=6 (PICTURE)
		byte((blen >> 16) & 0xff), byte((blen >> 8) & 0xff), byte(blen & 0xff),
	}
	var out bytes.Buffer
	out.WriteString("fLaC")
	out.Write(blkHdr)
	out.Write(pic.Bytes())

	if err := os.WriteFile(flacPath, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ExtractCoverArt(flacPath)
	if err != nil {
		t.Fatalf("ExtractCoverArt FLAC: %v", err)
	}
	if !bytes.Equal(got, imgPayload) {
		t.Fatalf("got %q, want %q", got, imgPayload)
	}
}
