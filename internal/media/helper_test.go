package media

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"
)

// WriteTestJPEG makes a small valid photo whose content depends on seed.
func WriteTestJPEG(t testing.TB, path string, seed int) {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 32, 32))
	for i := range img.Pix {
		img.Pix[i] = color.Gray{Y: uint8(i * (seed + 3) % 251)}.Y
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, nil); err != nil {
		t.Fatal(err)
	}
}
