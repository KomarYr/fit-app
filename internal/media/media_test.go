package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func encodeJPEGForTest(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode test JPEG: %v", err)
	}
	return buf.Bytes()
}

func solidImage(width, height int, c color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

func decodeTestJPEG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode JPEG output: %v", err)
	}
	return img
}

func TestProcessResizesMainAndThumbnail(t *testing.T) {
	tests := []struct {
		name           string
		width, height  int
		wantW, wantH   int
		wantTW, wantTH int
	}{
		{name: "wide", width: 2000, height: 1000, wantW: 1600, wantH: 800, wantTW: 400, wantTH: 200},
		{name: "tall", width: 1000, height: 3000, wantW: 533, wantH: 1600, wantTW: 133, wantTH: 400},
		{name: "no upscale", width: 300, height: 200, wantW: 300, wantH: 200, wantTW: 300, wantTH: 200},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := encodeJPEGForTest(t, solidImage(tc.width, tc.height, color.NRGBA{R: 80, G: 120, B: 160, A: 255}))
			got, err := Process(in)
			if err != nil {
				t.Fatalf("Process() error = %v", err)
			}
			if got.Width != tc.wantW || got.Height != tc.wantH {
				t.Errorf("main dimensions = %dx%d, want %dx%d", got.Width, got.Height, tc.wantW, tc.wantH)
			}
			if got.ThumbWidth != tc.wantTW || got.ThumbHeight != tc.wantTH {
				t.Errorf("thumb dimensions = %dx%d, want %dx%d", got.ThumbWidth, got.ThumbHeight, tc.wantTW, tc.wantTH)
			}
			main := decodeTestJPEG(t, got.Main)
			if b := main.Bounds(); b.Dx() != tc.wantW || b.Dy() != tc.wantH {
				t.Errorf("decoded main = %dx%d, want %dx%d", b.Dx(), b.Dy(), tc.wantW, tc.wantH)
			}
			thumb := decodeTestJPEG(t, got.Thumb)
			if b := thumb.Bounds(); b.Dx() != tc.wantTW || b.Dy() != tc.wantTH {
				t.Errorf("decoded thumb = %dx%d, want %dx%d", b.Dx(), b.Dy(), tc.wantTW, tc.wantTH)
			}
			// A solid fill must stay close to the input color after JPEG 85.
			r, g, b, _ := main.At(tc.wantW/2, tc.wantH/2).RGBA()
			if diff := absInt(int(r>>8) - 80); diff > 8 {
				t.Errorf("main red = %d, want about 80", r>>8)
			}
			if diff := absInt(int(g>>8) - 120); diff > 8 {
				t.Errorf("main green = %d, want about 120", g>>8)
			}
			if diff := absInt(int(b>>8) - 160); diff > 8 {
				t.Errorf("main blue = %d, want about 160", b>>8)
			}
		})
	}
}

func TestProcessAcceptsOnlyJPEG(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{name: "PNG", data: []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")},
		{name: "GIF", data: []byte("GIF89a\x01\x00\x01\x00")},
		{name: "WebP", data: []byte("RIFF\x00\x00\x00\x00WEBP")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Process(tc.data); !errors.Is(err, ErrInvalidImage) {
				t.Errorf("Process(%s) error = %v, want ErrInvalidImage", tc.name, err)
			}
		})
	}
}

func TestProcessRejectsInvalidAndOversized(t *testing.T) {
	if _, err := Process(nil); !errors.Is(err, ErrInvalidImage) {
		t.Errorf("Process(nil) error = %v, want ErrInvalidImage", err)
	}
	if _, err := Process([]byte("not an image")); !errors.Is(err, ErrInvalidImage) {
		t.Errorf("Process(garbage) error = %v, want ErrInvalidImage", err)
	}
	truncated := encodeJPEGForTest(t, solidImage(20, 20, color.Black))
	if _, err := Process(truncated[:len(truncated)/2]); !errors.Is(err, ErrInvalidImage) {
		t.Errorf("Process(truncated) error = %v, want ErrInvalidImage", err)
	}
	if _, err := Process(make([]byte, MaxUploadBytes+1)); !errors.Is(err, ErrImageTooLarge) {
		t.Errorf("Process(over upload limit) error = %v, want ErrImageTooLarge", err)
	}

	// A JPEG header is enough for DecodeConfig to reject huge images before a
	// full decode, so ErrImageTooLarge proves the pre-decode limit check ran.
	for _, tc := range []struct {
		name          string
		width, height uint16
	}{
		{name: "edge over limit", width: 10001, height: 10},
		{name: "pixel over limit", width: 8000, height: 6000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Process(jpegHeader(tc.width, tc.height)); !errors.Is(err, ErrImageTooLarge) {
				t.Errorf("Process(%dx%d) error = %v, want ErrImageTooLarge", tc.width, tc.height, err)
			}
		})
	}

	// Exactly 10,000px edge and 40,000,000 pixels pass the header check, then
	// the header-only input fails the full decode as ErrInvalidImage.
	if _, err := Process(jpegHeader(10000, 4000)); !errors.Is(err, ErrInvalidImage) {
		t.Errorf("Process(boundary 10000x4000) error = %v, want ErrInvalidImage", err)
	}
}

// jpegHeader builds a minimal JPEG header (SOI, SOF0, SOS, EOI) carrying only
// the dimensions DecodeConfig reads before the SOS marker stops the header scan.
func jpegHeader(width, height uint16) []byte {
	data := []byte{
		0xFF, 0xD8, // SOI
		0xFF, 0xC0, 0x00, 0x11, 0x08, // SOF0, length 17, 8-bit precision
		0, 0, 0, 0, 0x03, // height, width, 3 components
		0x01, 0x11, 0x00,
		0x02, 0x11, 0x01,
		0x03, 0x11, 0x01,
		0xFF, 0xDA, 0x00, 0x02, // SOS; DecodeConfig stops here
		0xFF, 0xD9, // EOI
	}
	binary.BigEndian.PutUint16(data[7:9], height)
	binary.BigEndian.PutUint16(data[9:11], width)
	return data
}

func TestOrientImageAllOrientations(t *testing.T) {
	// 2x3 source; each pixel's R channel stores y*2+x+1 as its label.
	src := image.NewNRGBA(image.Rect(0, 0, 2, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 2; x++ {
			id := y*2 + x
			src.SetNRGBA(x, y, color.NRGBA{R: uint8(id + 1), G: 10, B: 20, A: 255})
		}
	}
	tests := []struct {
		orientation int
		wantRows    [][]int
	}{
		{1, [][]int{{0, 1}, {2, 3}, {4, 5}}},
		{2, [][]int{{1, 0}, {3, 2}, {5, 4}}},
		{3, [][]int{{5, 4}, {3, 2}, {1, 0}}},
		{4, [][]int{{4, 5}, {2, 3}, {0, 1}}},
		{5, [][]int{{0, 2, 4}, {1, 3, 5}}},
		{6, [][]int{{4, 2, 0}, {5, 3, 1}}},
		{7, [][]int{{5, 3, 1}, {4, 2, 0}}},
		{8, [][]int{{1, 3, 5}, {0, 2, 4}}},
	}
	for _, tc := range tests {
		t.Run(string(rune('0'+tc.orientation)), func(t *testing.T) {
			got := orientImage(src, tc.orientation)
			wantW := len(tc.wantRows[0])
			wantH := len(tc.wantRows)
			if got.Bounds().Dx() != wantW || got.Bounds().Dy() != wantH {
				t.Fatalf("dims = %dx%d, want %dx%d", got.Bounds().Dx(), got.Bounds().Dy(), wantW, wantH)
			}
			for y := 0; y < wantH; y++ {
				for x := 0; x < wantW; x++ {
					want := uint8(tc.wantRows[y][x] + 1)
					if r := got.NRGBAAt(x, y).R; r != want {
						t.Errorf("(%d,%d) label = %d, want %d", x, y, r, want)
					}
				}
			}
		})
	}
}

func TestProcessAppliesJPEGOrientationAndStripsMetadata(t *testing.T) {
	// 16x8: left half red, right half blue. EXIF orientation 6 rotates 90 CW,
	// so the upright image is 8x16 with red on top and blue on bottom.
	src := image.NewNRGBA(image.Rect(0, 0, 16, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 16; x++ {
			if x < 8 {
				src.SetNRGBA(x, y, color.NRGBA{R: 230, G: 20, B: 20, A: 255})
			} else {
				src.SetNRGBA(x, y, color.NRGBA{R: 20, G: 20, B: 230, A: 255})
			}
		}
	}
	plain := encodeJPEGForTest(t, src)
	withExif := injectSegment(t, plain, 0xE1, exifWithOrientation(6))
	withExif = injectSegment(t, withExif, 0xFE, []byte("PRIVATE-COMMENT"))

	got, err := Process(withExif)
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if got.Width != 8 || got.Height != 16 {
		t.Fatalf("oriented dimensions = %dx%d, want 8x16", got.Width, got.Height)
	}
	if got.ThumbWidth != 8 || got.ThumbHeight != 16 {
		t.Fatalf("oriented thumb dimensions = %dx%d, want 8x16", got.ThumbWidth, got.ThumbHeight)
	}
	out := decodeTestJPEG(t, got.Main)
	topR, _, topB, _ := out.At(4, 3).RGBA()
	if topR>>8 < 150 || topB>>8 > 100 {
		t.Errorf("top pixel = R%d B%d, want red", topR>>8, topB>>8)
	}
	botR, _, botB, _ := out.At(4, 12).RGBA()
	if botB>>8 < 150 || botR>>8 > 100 {
		t.Errorf("bottom pixel = R%d B%d, want blue", botR>>8, botB>>8)
	}

	for _, secret := range [][]byte{
		[]byte("Exif"),
		[]byte("GPS"),
		[]byte("GPS-SECRET"),
		[]byte("PRIVATE-COMMENT"),
	} {
		if bytes.Contains(got.Main, secret) || bytes.Contains(got.Thumb, secret) {
			t.Errorf("output still contains metadata %q", secret)
		}
	}
	assertNoMetadataSegments(t, got.Main)
	assertNoMetadataSegments(t, got.Thumb)
}

func TestJPEGOrientationParser(t *testing.T) {
	if got := jpegOrientation([]byte("not jpeg")); got != 1 {
		t.Errorf("jpegOrientation(garbage) = %d, want 1", got)
	}
	if got := tiffOrientation([]byte("II")); got != 0 {
		t.Errorf("tiffOrientation(short) = %d, want 0", got)
	}
	// Big-endian TIFF with Orientation = 8.
	big := []byte{
		'M', 'M', 0x00, 0x2a, 0x00, 0x00, 0x00, 0x08,
		0x00, 0x01,
		0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01, 0x00, 0x08, 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	}
	if got := tiffOrientation(big); got != 8 {
		t.Errorf("tiffOrientation(big endian) = %d, want 8", got)
	}
	plain := encodeJPEGForTest(t, solidImage(8, 8, color.White))
	if got := jpegOrientation(injectSegment(t, plain, 0xE1, exifWithOrientation(8))); got != 8 {
		t.Errorf("jpegOrientation(EXIF 8) = %d, want 8", got)
	}
	if got := jpegOrientation(plain); got != 1 {
		t.Errorf("jpegOrientation(no EXIF) = %d, want 1", got)
	}
	if got := jpegOrientation(injectSegment(t, plain, 0xE1, exifWithOrientation(9))); got != 1 {
		t.Errorf("jpegOrientation(EXIF 9) = %d, want 1", got)
	}
}

func TestJPEGOrientationMalformedDefaultsToOne(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{name: "too short", data: []byte{0xFF, 0xD8}},
		{name: "truncated marker", data: []byte{0xFF, 0xD8, 0xFF, 0xE1}},
		{name: "segment length too small", data: []byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x01}},
		{name: "segment length past end", data: []byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x20, 1, 2, 3}},
		{name: "empty EXIF payload", data: []byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x08, 'E', 'x', 'i', 'f', 0, 0}},
		{name: "bad TIFF offset", data: []byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x10, 'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 0x2a, 0x00, 0xFF, 0xFF, 0xFF, 0xFF}},
		{name: "IFD count past end", data: []byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x12, 'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 0x2a, 0x00, 0x08, 0x00, 0x00, 0x00, 0xFF, 0xFF}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := jpegOrientation(tc.data); got != 1 {
				t.Errorf("jpegOrientation() = %d, want 1", got)
			}
		})
	}
}

func exifWithOrientation(orientation uint16) []byte {
	const (
		ifd0Offset = 8
		gpsOffset  = 50
		dataOffset = 68
	)
	tiff := make([]byte, dataOffset+len("GPS-SECRET\x00"))
	copy(tiff[0:2], "II")
	binary.LittleEndian.PutUint16(tiff[2:4], 42)
	binary.LittleEndian.PutUint32(tiff[4:8], ifd0Offset)

	binary.LittleEndian.PutUint16(tiff[ifd0Offset:ifd0Offset+2], 3)
	putTIFFEntry(tiff[10:22], 0x0112, 3, 1, uint32(orientation))
	putTIFFEntry(tiff[22:34], 0x010E, 2, uint32(len("GPS-SECRET\x00")), dataOffset)
	putTIFFEntry(tiff[34:46], 0x8825, 4, 1, gpsOffset)
	// next IFD offset at 46..50 stays zero

	binary.LittleEndian.PutUint16(tiff[gpsOffset:gpsOffset+2], 1)
	putTIFFEntry(tiff[gpsOffset+2:gpsOffset+14], 0x0002, 2, uint32(len("GPS-SECRET\x00")), dataOffset)
	copy(tiff[dataOffset:], []byte("GPS-SECRET\x00"))
	return append([]byte("Exif\x00\x00"), tiff...)
}

func putTIFFEntry(dst []byte, tag, typ uint16, count, value uint32) {
	binary.LittleEndian.PutUint16(dst[0:2], tag)
	binary.LittleEndian.PutUint16(dst[2:4], typ)
	binary.LittleEndian.PutUint32(dst[4:8], count)
	binary.LittleEndian.PutUint32(dst[8:12], value)
}

func injectSegment(t *testing.T, jpegData []byte, marker byte, payload []byte) []byte {
	t.Helper()
	if len(jpegData) < 2 || jpegData[0] != 0xFF || jpegData[1] != 0xD8 {
		t.Fatal("test JPEG missing SOI")
	}
	segment := make([]byte, 4+len(payload))
	segment[0], segment[1] = 0xFF, marker
	binary.BigEndian.PutUint16(segment[2:4], uint16(len(payload)+2))
	copy(segment[4:], payload)

	out := make([]byte, 0, len(jpegData)+len(segment))
	out = append(out, jpegData[:2]...)
	out = append(out, segment...)
	out = append(out, jpegData[2:]...)
	return out
}

func assertNoMetadataSegments(t *testing.T, data []byte) {
	t.Helper()
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		t.Fatal("output missing SOI")
	}
	for i := 2; i+1 < len(data); {
		if data[i] != 0xFF {
			t.Fatalf("unexpected byte at %d", i)
		}
		for i < len(data) && data[i] == 0xFF {
			i++
		}
		if i >= len(data) {
			return
		}
		marker := data[i]
		i++
		if marker == 0xDA || marker == 0xD9 {
			return
		}
		if marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if i+2 > len(data) {
			t.Fatalf("truncated marker length at %d", i)
		}
		n := int(binary.BigEndian.Uint16(data[i : i+2]))
		if marker >= 0xE1 && marker <= 0xEF || marker == 0xFE {
			t.Fatalf("output still has metadata marker 0xFF%02X", marker)
		}
		if n < 2 || i+n > len(data) {
			t.Fatalf("invalid marker length %d at %d", n, i)
		}
		i += n
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
