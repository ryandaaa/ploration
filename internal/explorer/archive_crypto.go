package explorer

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/aes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
)

var (
	// ErrArchivePasswordRequired indicates an archive entry is encrypted and needs a password.
	ErrArchivePasswordRequired = errors.New("archive requires a password")
	// ErrWrongArchivePassword indicates the provided archive password did not unlock the entry.
	ErrWrongArchivePassword = errors.New("incorrect archive password")
)

func isEncryptedZipFile(f *zip.File) bool {
	if f == nil {
		return false
	}
	return (f.Flags&0x1) != 0 || f.Method == 99
}

// ArchiveNeedsPassword reports whether the archive contains encrypted members.
func ArchiveNeedsPassword(archiveFile string) (bool, error) {
	if !strings.HasSuffix(strings.ToLower(archiveFile), ".zip") {
		return false, nil
	}
	r, err := zip.OpenReader(archiveFile)
	if err != nil {
		return false, err
	}
	defer r.Close()
	for _, f := range r.File {
		if !f.FileInfo().IsDir() && isEncryptedZipFile(f) {
			return true, nil
		}
	}
	return false, nil
}

// VerifyArchivePassword tests whether password successfully decrypts the first encrypted entry.
func VerifyArchivePassword(archiveFile, password string) error {
	if !strings.HasSuffix(strings.ToLower(archiveFile), ".zip") {
		return nil
	}
	r, err := zip.OpenReader(archiveFile)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() || !isEncryptedZipFile(f) {
			continue
		}
		rc, err := openZipMemberReader(f, password)
		if err != nil {
			return err
		}
		_, rerr := io.Copy(io.Discard, rc)
		cerr := rc.Close()
		if rerr != nil {
			return ErrWrongArchivePassword
		}
		if cerr != nil {
			return cerr
		}
		return nil
	}
	return nil
}

func openZipMemberReader(f *zip.File, password string) (io.ReadCloser, error) {
	if !isEncryptedZipFile(f) {
		return f.Open()
	}
	if password == "" {
		return nil, ErrArchivePasswordRequired
	}
	if f.Method == 99 {
		return openWinZipAESMember(f, password)
	}
	return openZipCryptoMember(f, password)
}

func parseWinZipAESExtra(extra []byte) (strength byte, actualMethod uint16, ok bool) {
	for len(extra) >= 4 {
		id := binary.LittleEndian.Uint16(extra[0:2])
		sz := int(binary.LittleEndian.Uint16(extra[2:4]))
		extra = extra[4:]
		if sz > len(extra) {
			break
		}
		if id == 0x9901 && sz >= 7 {
			// Bytes: [0..1] version, [2..3] 'AE', [4] strength, [5..6] actual method
			if extra[2] == 'A' && extra[3] == 'E' {
				return extra[4], binary.LittleEndian.Uint16(extra[5:7]), true
			}
		}
		extra = extra[sz:]
	}
	return 0, 0, false
}

func openWinZipAESMember(f *zip.File, password string) (io.ReadCloser, error) {
	strength, actualMethod, ok := parseWinZipAESExtra(f.Extra)
	if !ok {
		return nil, fmt.Errorf("unsupported encrypted zip header on %s", f.Name)
	}
	var saltLen, keyLen int
	switch strength {
	case 1:
		saltLen, keyLen = 8, 16
	case 2:
		saltLen, keyLen = 12, 24
	case 3:
		saltLen, keyLen = 16, 32
	default:
		return nil, fmt.Errorf("unsupported AES key strength %d", strength)
	}

	rawR, err := f.OpenRaw()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(rawR)
	if err != nil {
		return nil, err
	}
	if len(raw) < saltLen+2+10 {
		return nil, ErrWrongArchivePassword
	}

	salt := raw[:saltLen]
	pwdVerify := raw[saltLen : saltLen+2]
	authCode := raw[len(raw)-10:]
	cipherData := raw[saltLen+2 : len(raw)-10]

	dk, err := pbkdf2.Key(sha1.New, password, salt, 1000, 2*keyLen+2)
	if err != nil {
		return nil, err
	}
	encKey := dk[:keyLen]
	authKey := dk[keyLen : 2*keyLen]
	calcVerify := dk[2*keyLen : 2*keyLen+2]
	if !hmac.Equal(calcVerify, pwdVerify) {
		return nil, ErrWrongArchivePassword
	}

	mac := hmac.New(sha1.New, authKey)
	mac.Write(cipherData)
	if !hmac.Equal(mac.Sum(nil)[:10], authCode) {
		return nil, ErrWrongArchivePassword
	}

	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(cipherData))
	var ctr [aes.BlockSize]byte
	var keystream [aes.BlockSize]byte
	for off := 0; off < len(cipherData); off += aes.BlockSize {
		for j := 0; j < aes.BlockSize; j++ {
			ctr[j]++
			if ctr[j] != 0 {
				break
			}
		}
		block.Encrypt(keystream[:], ctr[:])
		end := min(off+aes.BlockSize, len(cipherData))
		for i := off; i < end; i++ {
			plain[i] = cipherData[i] ^ keystream[i-off]
		}
	}

	switch actualMethod {
	case zip.Store:
		return io.NopCloser(bytes.NewReader(plain)), nil
	case zip.Deflate:
		return flate.NewReader(bytes.NewReader(plain)), nil
	default:
		return nil, fmt.Errorf("unsupported compression method %d inside encrypted zip", actualMethod)
	}
}

type zipCryptoState struct {
	keys [3]uint32
}

func newZipCryptoState(password string) *zipCryptoState {
	z := &zipCryptoState{
		keys: [3]uint32{0x12345678, 0x23456789, 0x34567890},
	}
	for _, b := range []byte(password) {
		z.update(b)
	}
	return z
}

func (z *zipCryptoState) update(b byte) {
	z.keys[0] = (z.keys[0] >> 8) ^ crc32.IEEETable[byte(z.keys[0])^b]
	z.keys[1] = z.keys[1] + (z.keys[0] & 0xff)
	z.keys[1] = z.keys[1]*134775813 + 1
	z.keys[2] = (z.keys[2] >> 8) ^ crc32.IEEETable[byte(z.keys[2])^byte(z.keys[1]>>24)]
}

func (z *zipCryptoState) keystreamByte() byte {
	t := uint16(z.keys[2]&0xffff) | 2
	return byte((t * (t ^ 1)) >> 8)
}

func openZipCryptoMember(f *zip.File, password string) (io.ReadCloser, error) {
	rawR, err := f.OpenRaw()
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(rawR)
	if err != nil {
		return nil, err
	}
	if len(raw) < 12 {
		return nil, ErrWrongArchivePassword
	}

	st := newZipCryptoState(password)
	var hdr [12]byte
	for i := range 12 {
		b := raw[i] ^ st.keystreamByte()
		st.update(b)
		hdr[i] = b
	}

	checkCRC := byte(f.CRC32 >> 24)
	checkTime := byte(f.ModifiedTime >> 8)
	if (f.Flags & 0x8) != 0 {
		if hdr[11] != checkTime && (f.CRC32 == 0 || hdr[11] != checkCRC) {
			return nil, ErrWrongArchivePassword
		}
	} else if hdr[11] != checkCRC && hdr[11] != checkTime {
		return nil, ErrWrongArchivePassword
	}

	payload := raw[12:]
	decrypted := make([]byte, len(payload))
	for i, encB := range payload {
		p := encB ^ st.keystreamByte()
		st.update(p)
		decrypted[i] = p
	}

	var inner io.ReadCloser
	switch f.Method {
	case zip.Store:
		inner = io.NopCloser(bytes.NewReader(decrypted))
	case zip.Deflate:
		inner = flate.NewReader(bytes.NewReader(decrypted))
	default:
		return nil, fmt.Errorf("unsupported compression method %d in ZipCrypto entry", f.Method)
	}
	return &crcVerifyReadCloser{
		inner:   inner,
		wantCRC: f.CRC32,
	}, nil
}

type crcVerifyReadCloser struct {
	inner   io.ReadCloser
	wantCRC uint32
	curCRC  uint32
	eof     bool
}

func (c *crcVerifyReadCloser) Read(p []byte) (int, error) {
	n, err := c.inner.Read(p)
	if n > 0 {
		c.curCRC = crc32.Update(c.curCRC, crc32.IEEETable, p[:n])
	}
	if err == io.EOF {
		c.eof = true
		if c.wantCRC != 0 && c.curCRC != c.wantCRC {
			return n, ErrWrongArchivePassword
		}
	}
	return n, err
}

func (c *crcVerifyReadCloser) Close() error {
	cerr := c.inner.Close()
	if cerr != nil && !c.eof {
		return cerr
	}
	if c.eof && c.wantCRC != 0 && c.curCRC != c.wantCRC {
		return ErrWrongArchivePassword
	}
	return cerr
}
