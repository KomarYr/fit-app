// Package media validates, normalizes and stores uploaded body photos.
//
// Processing is pure: Process takes one uploaded JPEG and returns the
// re-encoded main image and thumbnail with all source metadata removed.
// sits behind the narrow FS interface so tests need no disk and the HTTP layer
// never builds a filesystem path.
package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"math"
)

// Limits and output sizes for one uploaded photo.
const (
	// MaxUploadBytes bounds one uploaded photo before decoding.
	MaxUploadBytes = 10 << 20
	// MaxSourceEdge bounds source pixel count before a full decode.
	MaxSourceEdge = 10_000
	// MaxSourcePixels bounds source pixel count before a full decode.
	MaxSourcePixels = 40_000_000
	// MainMaxEdge is the longest edge of the stored main image.
	MainMaxEdge = 1600
	// ThumbMaxEdge is the longest edge of the stored thumbnail.
	ThumbMaxEdge = 400
	//JPEGQuality is used for both stored files.
	JPEGQuality = 85
)

var (
	// ErrInvalidImage marks empty, non-JPEG, corrupt or truncated bytes.
	ErrInvalidImage = errors.New("invalid image")
	// ErrImageTooLarge marks an upload, source edge or pixel count over limit.
	ErrImageTooLarge = errors.New("image to large")
)

// Processed is the output of Process: two JPEGs and their upright dimensions.
type Processed struct {
	Main        []byte
	Thumb       []byte
	Width       int
	Height      int
	ThumbWidth  int
	ThumbHeight int
}

// Process validates and normalizes one uploaded JPEG. It enforces the upload,
// source-edge and source-pixel limits before a full decode, applies JPEG EXIF
// orientation and re-encodes both outputs as JPEG at quality 85. Re-encoding
// strips all source metadata including EXIF, GPS and comments. Images are
// scaled down to fit MainMaxEdge and ThumbMaxEdge without upscaling.
func Process(data []byte) (Processed, error) {
	if len(data) == 0 {
		return Processed{}, fmt.Errorf("%w: empty upload", ErrInvalidImage)
	}
	if len(data) > MaxUploadBytes {
		return Processed{}, fmt.Errorf(
			"%w: upload is %d bytes (max %d)",
			ErrImageTooLarge, len(data), MaxUploadBytes,
		)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Processed{}, fmt.Errorf("%w: %v", ErrInvalidImage, err)
	}
	if err := checkDimensions(cfg.Width, cfg.Height); err != nil {
		return Processed{}, err
	}

	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return Processed{}, fmt.Errorf("%w: %v", ErrInvalidImage, err)
	}
	bounds := img.Bounds()
	if err := checkDimensions(bounds.Dx(), bounds.Dy()); err != nil {
		return Processed{}, err
	}

	upright := orientImage(img, jpegOrientation(data))

	mainImg := resizeToFit(upright, MainMaxEdge)
	mainBytes, err := encodeJPEG(mainImg)
	if err != nil {
		return Processed{}, err
	}
	thumbImg := resizeToFit(upright, ThumbMaxEdge)
	thumbBytes, err := encodeJPEG(thumbImg)
	if err != nil {
		return Processed{}, err
	}

	return Processed{
		Main:        mainBytes,
		Thumb:       thumbBytes,
		Width:       mainImg.Bounds().Dx(),
		Height:      mainImg.Bounds().Dy(),
		ThumbWidth:  thumbImg.Bounds().Dx(),
		ThumbHeight: thumbImg.Bounds().Dy(),
	}, nil
}

func checkDimensions(width, height int) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("%w: %dx%d", ErrInvalidImage, width, height)
	}
	if width > MaxSourceEdge || height > MaxSourceEdge || int64(width)*int64(height) > MaxSourcePixels {
		return fmt.Errorf(
			"%w: %dx%d (max edge %d. max %d pixels)",
			ErrImageTooLarge,
			width,
			height,
			MaxSourceEdge,
			MaxSourcePixels,
		)
	}
	return nil
}

func encodeJPEG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: JPEGQuality}); err != nil {
		return nil, fmt.Errorf("encode photo: %w", err)
	}
	return buf.Bytes(), nil
}

// orientImage converts img to NRGBA and applies the EXIF orientation
// (1 normal; 2 flip horizontal; 3 rotate 180; 4 flip vertical; 5 transpose';
// 6 rotate 90 CW; 7 transverse; 8 rotate 90 CCW).
func orientImage(img image.Image, orientation int) *image.NRGBA {
	base := toNRGBA(img)
	if orientation <= 1 || orientation > 8 {
		return base
	}

	sw, sh := base.Bounds().Dx(), base.Bounds().Dy()
	dw, dh := sw, sh
	if orientation >= 5 {
		dw, dh = sh, sw
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for oy := 0; oy < dh; oy++ {
		for ox := 0; ox < dw; ox++ {
			var sx, sy int
			switch orientation {
			case 2:
				sx, sy = sw-1-ox, oy
			case 3:
				sx, sy = sw-1-ox, sh-1-oy
			case 4:
				sx, sy = ox, sh-1-oy
			case 5:
				sx, sy = oy, ox
			case 6:
				sx, sy = oy, sh-1-ox
			case 7:
				sx, sy = sw-1-oy, sh-1-ox
			case 8:
				sx, sy = sw-1-oy, ox
			}
			src := (sy*sw + sx) * 4
			di := (oy*dw + ox) * 4
			copy(dst.Pix[di:di+4], base.Pix[src:src+4])
		}
	}
	return dst
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func resizeToFit(src *image.NRGBA, maxEdge int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := fitSize(sw, sh, maxEdge)
	if dw == sw && dh == sh {
		return src
	}
	return boxResize(src, dw, dh)
}

func fitSize(width, height, maxEdge int) (int, int) {
	if width <= maxEdge && height <= maxEdge {
		return width, height
	}
	if width >= height {
		nh := int(math.Round(float64(height) * float64(maxEdge) / float64(width)))
		if nh < 1 {
			nh = 1
		}
		return maxEdge, nh
	}
	nw := int(math.Round(float64(width) * float64(maxEdge) / float64(height)))
	if nw < 1 {
		nw = 1
	}
	return nw, maxEdge
}

// boxResize downscales with an area-average filter: each destination pixel is
// the overlap-weighted average of the source pixels it covers. Both outputs
// are always downscales or unchanged because fitSize never upscales.
func boxResize(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	scaleX := float64(sw) / float64(dstW)
	scaleY := float64(sh) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		y0 := float64(dy) * scaleY
		y1 := float64(dy+1) * scaleY
		sy0 := max(0, int(math.Floor(y0)))
		sy1 := min(sh, int(math.Ceil(y1)))
		for dx := 0; dx < dstW; dx++ {
			x0 := float64(dx) * scaleX
			x1 := float64(dx+1) * scaleX
			sx0 := max(0, int(math.Floor(x0)))
			sx1 := min(sw, int(math.Ceil(x1)))

			var r, g, b, total float64
			for sy := sy0; sy < sy1; sy++ {
				wy := overlap(y0, y1, float64(sy), float64(sy+1))
				if wy == 0 {
					continue
				}
				row := sy * sw * 4
				for sx := sx0; sx < sx1; sx++ {
					wx := overlap(x0, x1, float64(sx), float64(sx+1))
					if wx == 0 {
						continue
					}
					w := wx * wy
					i := row + sx*4
					r += float64(src.Pix[i]) * w
					g += float64(src.Pix[i+1]) * w
					b += float64(src.Pix[i+2]) * w
					total += w
				}
			}
			if total == 0 {
				continue
			}
			di := (dy*dstW + dx) * 4
			dst.Pix[di] = clampByte(r / total)
			dst.Pix[di+1] = clampByte(g / total)
			dst.Pix[di+2] = clampByte(b / total)
			dst.Pix[di+3] = 255
		}
	}
	return dst
}

func overlap(a0, a1, b0, b1 float64) float64 {
	lo := math.Max(a0, b0)
	hi := math.Min(a1, b1)
	if hi <= lo {
		return 0
	}
	return hi - lo
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

// jpegOrientation returns the EXIF orientation tag from the first APP1 Exif
// segment or 1 when it is absent or malformed. Only the TIFF IFD0 tag 0x0112
// is read; every other metadata block is ignored and dropped on re-encode.
func jpegOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for i := 2; i+1 < len(data); {
		if data[i] != 0xFF {
			return 1
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			return 1
		}
		marker := data[i]
		i++
		if marker == 0xDA || marker == 0xD9 { //start of scan / end of image
			return 1
		}
		if marker == 0x01 || marker == 0xD8 || (marker >= 0xD0 && marker <= 0xD7) {
			continue // standalone marker without a length
		}
		if i+2 > len(data) {
			return 1
		}
		n := int(binary.BigEndian.Uint16(data[i : i+2]))
		if n < 2 || i+n > len(data) {
			return 1
		}
		payload := data[i+2 : i+n]
		if marker == 0xE1 && len(payload) >= 6 && bytes.Equal(payload[:6], []byte("Exif\x00\x00")) {
			if o := tiffOrientation(payload[6:]); o != 0 {
				return o
			}
		}
		i += n
	}
	return 1
}

func tiffOrientation(b []byte) int {
	if len(b) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(b[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	if bo.Uint16(b[2:4]) != 42 {
		return 0
	}
	off := int(bo.Uint32(b[4:8]))
	if off < 8 || off > len(b)-2 {
		return 0
	}
	count := int(bo.Uint16(b[off : off+2]))
	off += 2
	for i := 0; i < count; i++ {
		if off < 0 || off > len(b)-12 {
			return 0
		}
		entry := b[off : off+12]
		tag := bo.Uint16(entry[0:2])
		typ := bo.Uint16(entry[2:4])
		n := bo.Uint32(entry[4:8])
		if tag == 0x0112 && typ == 3 && n == 1 {
			val := int(bo.Uint16(entry[8:10]))
			if val >= 1 && val <= 8 {
				return val
			}
			return 0
		}
		off += 12
	}
	return 0
}
