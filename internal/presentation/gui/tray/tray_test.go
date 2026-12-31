//go:build windows || linux

package tray

import (
	"image"
	"image/color"
	"testing"
)

func TestScaledIsTheAverage(t *testing.T) {
	source := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			if x < 2 {
				source.Set(x, y, color.NRGBA{R: 200, G: uint8(100 * (y % 2)), A: 255})
			}
		}
	}
	small := scaled(source, 2)
	if got := small.NRGBAAt(0, 1); got != (color.NRGBA{R: 200, G: 50, A: 255}) {
		t.Errorf("the left side is %v", got)
	}
	if got := small.NRGBAAt(1, 0); got.A != 0 {
		t.Errorf("the empty side is %v", got)
	}
}
