package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateCreatesRequestedHicolorSizes(t *testing.T) {
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.png")
	src := image.NewRGBA(image.Rect(0, 0, 128, 128))
	// Paint an opaque circle on a transparent background to exercise premultiplied edges.
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			dx, dy := x-64, y-64
			if dx*dx+dy*dy <= 48*48 {
				src.SetRGBA(x, y, color.RGBA{R: 220, G: 80, B: 40, A: 255})
			}
		}
	}
	if err := writePNG(srcPath, src); err != nil {
		t.Fatalf("write source: %v", err)
	}

	outDir := filepath.Join(dir, "out")
	sizes := []int{16, 48, 64}
	const name = "io.github.ginkcode.AgentSessions"
	if err := generate(srcPath, outDir, name, sizes); err != nil {
		t.Fatalf("generate: %v", err)
	}

	for _, size := range sizes {
		p := filepath.Join(outDir, filepath.Join(sizeDir(size), name+".png"))
		f, err := os.Open(p)
		if err != nil {
			t.Fatalf("missing output %s: %v", p, err)
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			t.Fatalf("decode %s: %v", p, err)
		}
		if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
			t.Errorf("%s dimensions = %dx%d, want %dx%d", p, b.Dx(), b.Dy(), size, size)
		}
		// Corner stays transparent; center stays opaque and red-dominant.
		_, _, _, cornerA := img.At(0, 0).RGBA()
		if cornerA != 0 {
			t.Errorf("%s corner alpha = %d, want 0", p, cornerA)
		}
		cr, cg, cb, ca := img.At(size/2, size/2).RGBA()
		if ca != 65535 || cr <= cg || cr <= cb {
			t.Errorf("%s center RGBA = (%d,%d,%d,%d), want opaque red-dominant", p, cr, cg, cb, ca)
		}
	}
}

func sizeDir(n int) string {
	switch n {
	case 16:
		return "16x16"
	case 48:
		return "48x48"
	case 64:
		return "64x64"
	default:
		return ""
	}
}
