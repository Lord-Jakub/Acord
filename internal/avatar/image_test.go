package avatar_test

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/Lord-Jakub/Acord/internal/avatar"
)

func TestNormalizePNGAndRejectsMimeMismatch(t *testing.T) {
	source := pngImage(t, 3, 2)
	result, err := avatar.Normalize(source, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if result.MediaType != "image/png" || result.Width != 3 || result.Height != 2 || len(result.Bytes) == 0 {
		t.Fatalf("normalized PNG metadata = %#v", result)
	}
	if _, err := avatar.Normalize(source, "image/jpeg"); err == nil {
		t.Fatal("accepted MIME type that disagrees with image bytes")
	}
}

func TestNormalizeAppliesJPEGOrientation(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{B: 255, A: 255})
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	source := withOrientation(encoded.Bytes(), 6)
	result, err := avatar.Normalize(source, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if result.Width != 1 || result.Height != 2 {
		t.Fatalf("orientation dimensions = %dx%d", result.Width, result.Height)
	}
	decoded, _, err := image.Decode(bytes.NewReader(result.Bytes))
	if err != nil || decoded.Bounds().Dx() != 1 || decoded.Bounds().Dy() != 2 {
		t.Fatalf("normalized JPEG bounds=%v err=%v", decoded.Bounds(), err)
	}
}

func TestNormalizeRejectsMalformedAndOverLimitInput(t *testing.T) {
	if _, err := avatar.Normalize([]byte("broken"), "image/png"); err == nil {
		t.Fatal("accepted malformed image")
	}
	if _, err := avatar.Normalize(bytes.Repeat([]byte{1}, avatar.MaxBytes+1), "image/png"); err == nil {
		t.Fatal("accepted oversized source")
	}
	if _, err := avatar.Normalize(pngHeader(4096, 4096), "image/png"); err == nil {
		t.Fatal("accepted image above pixel ceiling")
	}
	animated := pngImage(t, 1, 1)
	frames := make([]byte, 8)
	binary.BigEndian.PutUint32(frames[:4], 2)
	animated = append(append(append([]byte(nil), animated[:33]...), pngChunk("acTL", frames)...), animated[33:]...)
	if _, err := avatar.Normalize(animated, "image/png"); err == nil {
		t.Fatal("accepted animated PNG")
	}
}

func pngImage(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	var result bytes.Buffer
	if err := png.Encode(&result, img); err != nil {
		t.Fatal(err)
	}
	return result.Bytes()
}

func withOrientation(jpegBytes []byte, orientation uint16) []byte {
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0,
		0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(orientation), byte(orientation >> 8), 0, 0, 0, 0, 0, 0}
	segment := []byte{0xff, 0xe1, 0, byte(len(exif) + 2)}
	segment = append(segment, exif...)
	return append(append(append([]byte(nil), jpegBytes[:2]...), segment...), jpegBytes[2:]...)
}

func pngHeader(width, height uint32) []byte {
	result := []byte{137, 80, 78, 71, 13, 10, 26, 10, 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	var dimensions [8]byte
	binary.BigEndian.PutUint32(dimensions[:4], width)
	binary.BigEndian.PutUint32(dimensions[4:], height)
	result = append(result, dimensions[:]...)
	result = append(result, 8, 2, 0, 0, 0)
	var checksum [4]byte
	binary.BigEndian.PutUint32(checksum[:], crc32.ChecksumIEEE(result[12:29]))
	return append(result, checksum[:]...)
}

func pngChunk(kind string, data []byte) []byte {
	result := make([]byte, 4)
	binary.BigEndian.PutUint32(result, uint32(len(data)))
	result = append(result, kind...)
	result = append(result, data...)
	checksum := crc32.ChecksumIEEE(result[4:])
	var encoded [4]byte
	binary.BigEndian.PutUint32(encoded[:], checksum)
	return append(result, encoded[:]...)
}
