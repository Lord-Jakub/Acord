// Package avatar validates and normalizes user supplied profile images.
package avatar

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
)

// MaxBytes is the maximum source and normalized avatar size in bytes.
const MaxBytes = 1 << 20

// ErrBusy indicates that both bounded image decoder slots are occupied.
var ErrBusy = errors.New("avatar processing is busy")

var decoders = make(chan struct{}, 2)

// Image contains metadata and normalized bytes safe to store and serve.
type Image struct {
	MediaType string
	Width     int
	Height    int
	Bytes     []byte
}

// Normalize accepts static PNG/JPEG data, bounds decoder work, discards source
// metadata by re-encoding, and rejects oversized output.
func Normalize(source []byte, declaredMediaType string) (result Image, resultErr error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = Image{}
			resultErr = errors.New("avatar decoder failed")
		}
	}()
	if len(source) == 0 || len(source) > MaxBytes {
		return Image{}, errors.New("avatar source must be between 1 byte and 1 MiB")
	}
	select {
	case decoders <- struct{}{}:
		defer func() { <-decoders }()
	default:
		return Image{}, ErrBusy
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(source))
	if err != nil {
		return Image{}, fmt.Errorf("decode avatar header: %w", err)
	}
	mediaType := ""
	switch format {
	case "png":
		mediaType = "image/png"
	case "jpeg":
		mediaType = "image/jpeg"
	default:
		return Image{}, errors.New("avatar must be a static PNG or JPEG")
	}
	if format == "png" && animatedPNG(source) {
		return Image{}, errors.New("animated PNG avatars are not supported")
	}
	if declaredMediaType != "" && declaredMediaType != mediaType {
		return Image{}, errors.New("avatar media type does not match image data")
	}
	if config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 || int64(config.Width)*int64(config.Height) > 16_000_000 {
		return Image{}, errors.New("avatar dimensions exceed limits")
	}
	decoded, decodedFormat, err := image.Decode(bytes.NewReader(source))
	if err != nil || decodedFormat != format {
		return Image{}, errors.New("invalid avatar image")
	}
	if format == "jpeg" {
		decoded = applyOrientation(decoded, jpegOrientation(source))
	}
	var output bytes.Buffer
	if format == "png" {
		err = png.Encode(&output, decoded)
	} else {
		err = jpeg.Encode(&output, decoded, &jpeg.Options{Quality: 85})
	}
	if err != nil {
		return Image{}, fmt.Errorf("normalize avatar: %w", err)
	}
	if output.Len() == 0 || output.Len() > MaxBytes {
		return Image{}, errors.New("normalized avatar exceeds 1 MiB")
	}
	return Image{MediaType: mediaType, Width: decoded.Bounds().Dx(), Height: decoded.Bounds().Dy(), Bytes: output.Bytes()}, nil
}

func animatedPNG(data []byte) bool {
	if len(data) < 8 {
		return false
	}
	for offset := 8; offset+12 <= len(data); {
		length := uint64(binary.BigEndian.Uint32(data[offset : offset+4]))
		if string(data[offset+4:offset+8]) == "acTL" {
			return true
		}
		end := uint64(offset) + 12 + length
		if end > uint64(len(data)) {
			return false
		}
		if string(data[offset+4:offset+8]) == "IEND" {
			return false
		}
		offset = int(end)
	}
	return false
}

func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return 1
	}
	for offset := 2; offset+4 <= len(data); {
		if data[offset] != 0xff {
			return 1
		}
		for offset < len(data) && data[offset] == 0xff {
			offset++
		}
		if offset >= len(data) {
			return 1
		}
		marker := data[offset]
		offset++
		if marker == 0xda || marker == 0xd9 {
			return 1
		}
		if marker >= 0xd0 && marker <= 0xd7 || marker == 0x01 {
			continue
		}
		if offset+2 > len(data) {
			return 1
		}
		length := int(data[offset])<<8 | int(data[offset+1])
		if length < 2 || offset+length > len(data) {
			return 1
		}
		segment := data[offset+2 : offset+length]
		if marker == 0xe1 && len(segment) >= 14 && string(segment[:6]) == "Exif\x00\x00" {
			if value := parseTIFFOrientation(segment[6:]); value >= 1 && value <= 8 {
				return value
			}
		}
		offset += length
	}
	return 1
}

func parseTIFFOrientation(data []byte) int {
	if len(data) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(data[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(data[2:4]) != 42 {
		return 1
	}
	ifd := uint64(order.Uint32(data[4:8]))
	if ifd+2 > uint64(len(data)) {
		return 1
	}
	count := int(order.Uint16(data[ifd : ifd+2]))
	start := ifd + 2
	for i := 0; i < count; i++ {
		entry := start + uint64(i*12)
		if entry+12 > uint64(len(data)) {
			return 1
		}
		if order.Uint16(data[entry:entry+2]) == 0x0112 && order.Uint16(data[entry+2:entry+4]) == 3 && order.Uint32(data[entry+4:entry+8]) == 1 {
			return int(order.Uint16(data[entry+8 : entry+10]))
		}
	}
	return 1
}

func applyOrientation(source image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return source
	}
	bounds := source.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	outW, outH := w, h
	if orientation >= 5 {
		outW, outH = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, outW, outH))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			out.Set(dx, dy, source.At(bounds.Min.X+x, bounds.Min.Y+y))
		}
	}
	return out
}
