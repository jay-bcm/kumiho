package handler

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func makeTestJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestResizeImageStandardAndTallStripCrop(t *testing.T) {
	h := &ImageHandler{resizeSem: make(chan struct{}, 2)}

	t.Run("small image passthrough", func(t *testing.T) {
		raw := makeTestJPEG(t, 300, 450)
		out, err := h.resizeImage(raw, 400)
		if err != nil {
			t.Fatalf("resizeImage failed: %v", err)
		}
		if !bytes.Equal(out, raw) {
			t.Fatalf("expected small normal image to be returned unchanged")
		}
	})

	t.Run("standard cover downscale preserves aspect ratio", func(t *testing.T) {
		raw := makeTestJPEG(t, 800, 1200)
		out, err := h.resizeImage(raw, 400)
		if err != nil {
			t.Fatalf("resizeImage failed: %v", err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("decode resized: %v", err)
		}
		if cfg.Width != 400 || cfg.Height != 600 {
			t.Fatalf("got %dx%d, want 400x600", cfg.Width, cfg.Height)
		}
	})

	t.Run("tall webtoon strip is top-cropped to 2.5 aspect ratio", func(t *testing.T) {
		raw := makeTestJPEG(t, 690, 6900)
		out, err := h.resizeImage(raw, 400)
		if err != nil {
			t.Fatalf("resizeImage failed: %v", err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("decode resized: %v", err)
		}
		if cfg.Width != 400 || cfg.Height != 1000 {
			t.Fatalf("got %dx%d, want 400x1000", cfg.Width, cfg.Height)
		}
	})
}
