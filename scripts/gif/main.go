// Gif joins a demo's frames into the README's animated picture, with nothing to install: go run ./scripts/gif
// <out.gif> <dir>. The frames are the PNGs in dir in name order, named <number>-<milliseconds shown>.png.
package main

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"slices"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: gif <out.gif> <dir>")
		os.Exit(2)
	}
	if err := join(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, "gif:", err)
		os.Exit(1)
	}
}

func join(out, dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.png"))
	if err != nil || len(files) == 0 {
		return fmt.Errorf("no frames in %s", dir)
	}
	var frames []*image.RGBA
	var delays []int
	seen := map[color.RGBA]int{}
	for _, name := range files {
		var n, ms int
		if _, err := fmt.Sscanf(filepath.Base(name), "%d-%d.png", &n, &ms); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		m, err := read(name)
		if err != nil {
			return err
		}
		for i := 0; i < len(m.Pix); i += 4 {
			seen[at(m, i)]++
		}
		frames, delays = append(frames, m), append(delays, ms/10)
	}

	// a page has few colours: the commonest are kept as they are and the rest become the nearest of those
	colours := make([]color.RGBA, 0, len(seen))
	for c := range seen {
		colours = append(colours, c)
	}
	slices.SortFunc(colours, func(a, b color.RGBA) int {
		return cmp.Or(seen[b]-seen[a], cmp.Compare(uint32(a.R)<<16|uint32(a.G)<<8|uint32(a.B), uint32(b.R)<<16|uint32(b.G)<<8|uint32(b.B)))
	})
	var pal color.Palette
	for _, c := range colours[:min(len(colours), 256)] {
		pal = append(pal, c)
	}
	index := map[color.RGBA]uint8{}
	for c := range seen {
		index[c] = uint8(pal.Index(c)) //nolint:gosec // a palette has at most 256 colours
	}

	g := &gif.GIF{}
	for i, m := range frames {
		area := m.Bounds()
		if i > 0 {
			area = changed(frames[i-1], m) // only what differs is stored
		}
		p := image.NewPaletted(area, pal)
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				p.Pix[p.PixOffset(x, y)] = index[at(m, m.PixOffset(x, y))]
			}
		}
		g.Image, g.Delay, g.Disposal = append(g.Image, p), append(g.Delay, delays[i]), append(g.Disposal, gif.DisposalNone)
	}
	f, err := os.Create(out) //nolint:gosec // the path is the caller's own
	if err != nil {
		return err
	}
	if err := gif.EncodeAll(f, g); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func read(name string) (*image.RGBA, error) {
	f, err := os.Open(name) //nolint:gosec // from the caller's own directory
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	src, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	m := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(m, m.Bounds(), src, src.Bounds().Min, draw.Src)
	return m, nil
}

func at(m *image.RGBA, i int) color.RGBA {
	return color.RGBA{m.Pix[i], m.Pix[i+1], m.Pix[i+2], 255}
}

// changed is the smallest area holding every difference, or one pixel when there is none.
func changed(a, b *image.RGBA) image.Rectangle {
	r := image.Rectangle{}
	for y := range b.Bounds().Dy() {
		for x := range b.Bounds().Dx() {
			if i := b.PixOffset(x, y); at(a, i) != at(b, i) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	if r.Empty() {
		return image.Rect(0, 0, 1, 1)
	}
	return r
}
