// Command genicons writes pre-scaled PNG icons for the Linux hicolor theme
// from a square RGBA PNG source using separable Lanczos-3 resampling.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var defaultSizes = []int{16, 32, 48, 64, 128, 256, 512}

func main() {
	inPath := flag.String("in", "", "source PNG icon path")
	outDir := flag.String("out", "", "output directory (writes <out>/<N>x<N>/<name>.png)")
	iconName := flag.String("name", "", "icon base name without .png extension")
	sizesFlag := flag.String("sizes", "", "comma-separated square sizes (default: 16,32,48,64,128,256,512)")
	flag.Parse()

	if *inPath == "" || *outDir == "" || *iconName == "" {
		fmt.Fprintln(os.Stderr, "usage: genicons -in SOURCE.png -out DIR -name ICON_NAME [-sizes 16,32,...]")
		os.Exit(2)
	}
	sizes, err := parseSizes(*sizesFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "genicons: %v\n", err)
		os.Exit(2)
	}
	if err := generate(*inPath, *outDir, *iconName, sizes); err != nil {
		fmt.Fprintf(os.Stderr, "genicons: %v\n", err)
		os.Exit(1)
	}
}

func parseSizes(raw string) ([]int, error) {
	if strings.TrimSpace(raw) == "" {
		return append([]int(nil), defaultSizes...), nil
	}
	parts := strings.Split(raw, ",")
	sizes := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("invalid size %q", p)
		}
		sizes = append(sizes, n)
	}
	return sizes, nil
}

func generate(inPath, outDir, iconName string, sizes []int) error {
	f, err := os.Open(inPath)
	if err != nil {
		return err
	}
	defer f.Close()

	src, err := png.Decode(f)
	if err != nil {
		return fmt.Errorf("decode %s: %w", inPath, err)
	}
	b := src.Bounds()
	if b.Dx() <= 0 || b.Dx() != b.Dy() {
		return fmt.Errorf("source icon %s must be square, got %dx%d", inPath, b.Dx(), b.Dy())
	}

	srcPixels := toFloatRGBA(src)
	srcSize := b.Dx()

	for _, size := range sizes {
		dst := resizeLanczos3(srcPixels, srcSize, srcSize, size, size)
		dir := filepath.Join(outDir, fmt.Sprintf("%dx%d", size, size))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		outPath := filepath.Join(dir, iconName+".png")
		if err := writePNG(outPath, dst); err != nil {
			return err
		}
	}
	return nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	err = enc.Encode(f, img)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// pixel holds premultiplied RGBA values in [0, 1].
type pixel [4]float64

func toFloatRGBA(src image.Image) []pixel {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := make([]pixel, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out[y*w+x] = pixel{
				float64(r) / 65535.0,
				float64(g) / 65535.0,
				float64(bl) / 65535.0,
				float64(a) / 65535.0,
			}
		}
	}
	return out
}

func lanczos3(x float64) float64 {
	x = math.Abs(x)
	if x < 1e-9 {
		return 1.0
	}
	if x >= 3.0 {
		return 0.0
	}
	px := math.Pi * x
	return (math.Sin(px) / px) * (math.Sin(px/3.0) / (px / 3.0))
}

type tap struct {
	idx    int
	weight float64
}

func buildKernel(srcLen, dstLen int) [][]tap {
	scale := float64(srcLen) / float64(dstLen)
	filterScale := math.Max(scale, 1.0)
	radius := 3.0 * filterScale
	taps := make([][]tap, dstLen)
	for dst := 0; dst < dstLen; dst++ {
		center := (float64(dst)+0.5)*scale - 0.5
		left := int(math.Floor(center - radius))
		right := int(math.Ceil(center + radius))
		if left < 0 {
			left = 0
		}
		if right >= srcLen {
			right = srcLen - 1
		}
		row := make([]tap, 0, right-left+1)
		var sum float64
		for src := left; src <= right; src++ {
			w := lanczos3((float64(src) - center) / filterScale)
			if w != 0 {
				row = append(row, tap{idx: src, weight: w})
				sum += w
			}
		}
		if sum != 0 {
			for i := range row {
				row[i].weight /= sum
			}
		}
		taps[dst] = row
	}
	return taps
}

func resizeLanczos3(src []pixel, srcW, srcH, dstW, dstH int) *image.RGBA {
	xTaps := buildKernel(srcW, dstW)
	yTaps := buildKernel(srcH, dstH)

	// Pass 1: horizontal (srcW x srcH -> dstW x srcH).
	tmp := make([]pixel, dstW*srcH)
	for y := 0; y < srcH; y++ {
		srcRow := src[y*srcW : (y+1)*srcW]
		dstRow := tmp[y*dstW : (y+1)*dstW]
		for x, row := range xTaps {
			var acc pixel
			for _, t := range row {
				p := srcRow[t.idx]
				acc[0] += p[0] * t.weight
				acc[1] += p[1] * t.weight
				acc[2] += p[2] * t.weight
				acc[3] += p[3] * t.weight
			}
			dstRow[x] = acc
		}
	}

	// Pass 2: vertical (dstW x srcH -> dstW x dstH).
	out := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y, row := range yTaps {
		for x := 0; x < dstW; x++ {
			var acc pixel
			for _, t := range row {
				p := tmp[t.idx*dstW+x]
				acc[0] += p[0] * t.weight
				acc[1] += p[1] * t.weight
				acc[2] += p[2] * t.weight
				acc[3] += p[3] * t.weight
			}
			a := clamp01(acc[3])
			r := clampRange(acc[0], 0, a)
			g := clampRange(acc[1], 0, a)
			b := clampRange(acc[2], 0, a)
			au := uint8(math.Round(a * 255.0))
			ru := min(uint8(math.Round(r*255.0)), au)
			gu := min(uint8(math.Round(g*255.0)), au)
			bu := min(uint8(math.Round(b*255.0)), au)
			off := out.PixOffset(x, y)
			out.Pix[off+0] = ru
			out.Pix[off+1] = gu
			out.Pix[off+2] = bu
			out.Pix[off+3] = au
		}
	}
	return out
}

func clamp01(v float64) float64 {
	return clampRange(v, 0, 1)
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
