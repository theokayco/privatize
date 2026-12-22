package qr

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// Writes PNGs for a decoder outside Go to read (QR_PNG_DIR set by hand); skipped otherwise.
func TestWritePNGs(t *testing.T) {
	dir := os.Getenv("QR_PNG_DIR")
	if dir == "" {
		t.Skip("set QR_PNG_DIR")
	}
	texts := []string{"a", "https://privatize.net/c#BCDF-GHJK", "https://privatize.net/c#ZZZZ-XXXX-and-a-much-longer-tail-to-reach-version-five-or-six-ok"}
	for i, s := range texts {
		for m := 0; m < 8; m++ {
			c, err := encode([]byte(s), m)
			if err != nil {
				t.Fatal(err)
			}
			const px, q = 8, 4
			n := (c.Size + 2*q) * px
			img := image.NewGray(image.Rect(0, 0, n, n))
			for y := 0; y < n; y++ {
				for x := 0; x < n; x++ {
					mx, my := x/px-q, y/px-q
					v := uint8(255)
					if mx >= 0 && my >= 0 && mx < c.Size && my < c.Size && c.Dark(mx, my) {
						v = 0
					}
					img.SetGray(x, y, color.Gray{v})
				}
			}
			f, _ := os.Create(filepath.Join(dir, strconv.Itoa(i)+"-"+strconv.Itoa(m)+"-v"+strconv.Itoa((c.Size-17)/4)+".png"))
			png.Encode(f, img)
			f.Close()
		}
	}
}
