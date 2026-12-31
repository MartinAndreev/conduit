//go:build windows || linux

// Package tray shows an icon with a menu beside the clock of Windows and Linux. macOS
// has its own in cmd/conduit-gui, because there it needs the main thread of the window.
package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync/atomic"
)

type Item struct {
	// ID is above zero.
	ID    int
	Title string
}

// Handler gets the clicks, each in its own goroutine.
type Handler struct {
	// Open is a click on the icon itself.
	Open func()
	Item func(id int)
}

// menu is what the icon shows at the moment. Between two groups there is a line.
type menu struct{ groups atomic.Pointer[[][]Item] }

func (m *menu) set(groups [][]Item) { m.groups.Store(&groups) }

func (m *menu) get() [][]Item {
	if groups := m.groups.Load(); groups != nil {
		return *groups
	}
	return nil
}

// scaled makes a square picture smaller. Each pixel is the average of the ones it covers.
func scaled(source image.Image, size int) *image.NRGBA {
	bounds := source.Bounds()
	result := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			fromX, toX := bounds.Min.X+x*bounds.Dx()/size, bounds.Min.X+(x+1)*bounds.Dx()/size
			fromY, toY := bounds.Min.Y+y*bounds.Dy()/size, bounds.Min.Y+(y+1)*bounds.Dy()/size
			var red, green, blue, alpha, count uint64
			for sourceY := fromY; sourceY < max(toY, fromY+1); sourceY++ {
				for sourceX := fromX; sourceX < max(toX, fromX+1); sourceX++ {
					r, g, b, a := source.At(sourceX, sourceY).RGBA()
					red, green, blue, alpha, count = red+uint64(r), green+uint64(g), blue+uint64(b), alpha+uint64(a), count+1
				}
			}
			average := color.RGBA64{R: uint16(red / count), G: uint16(green / count), B: uint16(blue / count), A: uint16(alpha / count)}
			result.Set(x, y, average)
		}
	}
	return result
}

func decode(icon []byte) (image.Image, error) { return png.Decode(bytes.NewReader(icon)) }
