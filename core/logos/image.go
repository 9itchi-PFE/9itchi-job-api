package logos

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	_ "image/jpeg" // JPEG logos are accepted
	"image/png"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // WebP logos are accepted
)

const (
	// MinSide is the smallest logo kept, on its short side: a 16 or 32 px favicon is too blurred on an offer card.
	MinSide = 64
	// savedSide is the longest side of a found logo (the site keeps 256 px).
	savedSide = 512
	// maxPixels refuses images too large to decode safely.
	maxPixels = 16_000_000
)

// Large is true when img is at least MinSide on its short side.
func Large(img image.Image) bool {
	return img != nil && img.Bounds().Dx() >= MinSide && img.Bounds().Dy() >= MinSide
}

// isICO is true for an ICO file header.
func isICO(data []byte) bool {
	return len(data) > 6 && binary.LittleEndian.Uint16(data[0:2]) == 0 && binary.LittleEndian.Uint16(data[2:4]) == 1
}

// DecodeIcon reads a PNG, JPEG or WebP, or the largest PNG inside an ICO file, from its bytes (never from the URL or
// the Content-Type: icons are often served without an extension). Anything else, SVG included, is nil.
func DecodeIcon(data []byte) image.Image {
	isPNG := bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n"))
	isJPEG := bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
	isWebP := len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
	switch {
	case isICO(data):
		return decodeICO(data)
	case !isPNG && !isJPEG && !isWebP:
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > maxPixels {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

func decodeICO(data []byte) image.Image {
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	var best image.Image
	for i := 0; i < count && 6+16*(i+1) <= len(data); i++ {
		e := data[6+16*i : 6+16*(i+1)]
		size := int(binary.LittleEndian.Uint32(e[8:12]))
		off := int(binary.LittleEndian.Uint32(e[12:16]))
		if off < 0 || size <= 0 || off+size > len(data) {
			continue
		}
		chunk := data[off : off+size]
		if !bytes.HasPrefix(chunk, []byte("\x89PNG")) {
			continue // a BMP entry: too old and too small to be worth it
		}
		if cfg, err := png.DecodeConfig(bytes.NewReader(chunk)); err != nil || cfg.Width*cfg.Height > maxPixels {
			continue // a PNG that would take gigabytes once decoded
		}
		if img, err := png.Decode(bytes.NewReader(chunk)); err == nil && (best == nil || img.Bounds().Dx() > best.Bounds().Dx()) {
			best = img
		}
	}
	return best
}

// EncodePNG writes img as a PNG of at most savedSide a side, keeping its shape.
func EncodePNG(img image.Image) ([]byte, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > savedSide || h > savedSide {
		if w >= h {
			w, h = savedSide, max(1, h*savedSide/b.Dx())
		} else {
			w, h = max(1, w*savedSide/b.Dy()), savedSide
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Crop cuts box [x0, y0, x1, y1] (0..1000, relative to the width and height of img) out of img, widened by pad
// (also in thousandths of the width and height) on every side and kept inside img. nil when the box is empty.
func Crop(img image.Image, box [4]int, pad int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	clamp := func(v int) int { return min(1000, max(0, v)) }
	x0, y0 := clamp(box[0]-pad), clamp(box[1]-pad)
	x1, y1 := clamp(box[2]+pad), clamp(box[3]+pad)
	r := image.Rect(b.Min.X+x0*w/1000, b.Min.Y+y0*h/1000, b.Min.X+x1*w/1000, b.Min.Y+y1*h/1000)
	if box[2] <= box[0] || box[3] <= box[1] || r.Empty() {
		return nil
	}
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst
}
