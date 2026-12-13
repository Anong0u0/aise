//go:build ignore

// Generate glyphs.bin from a Fusion Pixel 12px BDF font file.
//
// Usage:
//
//	go run scripts/gen_glyphs.go path/to/fusion-pixel-12px-proportional-zh_tw.bdf [glyphs.bin]
package main

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

type point struct{ x, y int }

type bdfGlyph struct {
	adv int
	px  []point
}

func readBDF(path string) (map[int]bdfGlyph, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	glyphs := map[int]bdfGlyph{}
	var code, adv, w, h, xo, yo int
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "ENCODING"):
			if fs := strings.Fields(line); len(fs) >= 2 {
				code, _ = strconv.Atoi(fs[1])
			}
		case strings.HasPrefix(line, "DWIDTH"):
			if fs := strings.Fields(line); len(fs) >= 2 {
				adv, _ = strconv.Atoi(fs[1])
			}
		case strings.HasPrefix(line, "BBX"):
			if fs := strings.Fields(line); len(fs) >= 5 {
				w, _ = strconv.Atoi(fs[1])
				h, _ = strconv.Atoi(fs[2])
				xo, _ = strconv.Atoi(fs[3])
				yo, _ = strconv.Atoi(fs[4])
			}
		case strings.HasPrefix(line, "BITMAP"):
			var px []point
			for row := range h {
				if !sc.Scan() {
					break
				}
				s := strings.TrimSpace(sc.Text())
				if s == "" {
					continue
				}
				v, err := strconv.ParseUint(s, 16, 64)
				if err != nil {
					return nil, fmt.Errorf("invalid bitmap row %q for code %d: %w", s, code, err)
				}
				bits := len(s) * 4
				for b := range w {
					if (v>>(bits-1-b))&1 != 0 {
						px = append(px, point{xo + b, -yo - h + row})
					}
				}
			}
			glyphs[code] = bdfGlyph{adv: adv, px: px}
		}
	}
	return glyphs, sc.Err()
}

func build(bdfPath, outPath string) error {
	glyphs, err := readBDF(bdfPath)
	if err != nil {
		return err
	}
	type packed struct {
		adv  uint8
		rows [15]uint16
	}
	out := make(map[int]packed, len(glyphs))
	clipped := map[rune]struct{}{}
	for code, g := range glyphs {
		if code < 0x20 || code >= 0x10000 || (code >= 0xE000 && code < 0xF900) {
			continue
		}
		var rows [15]uint16 // 12 rows above baseline, 3 rows below
		for _, p := range g.px {
			if p.y+12 >= 0 && p.y+12 < 15 && p.x >= 0 && p.x < 16 {
				rows[p.y+12] |= 1 << (15 - p.x)
			} else {
				clipped[rune(code)] = struct{}{}
			}
		}
		out[code] = packed{adv: uint8(max(0, min(16, g.adv))), rows: rows}
	}
	out[32] = packed{adv: 4} // keep narrow space width

	keys := make([]int, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Ints(keys)

	n := len(keys)
	blob := make([]byte, n*33)
	for i, k := range keys {
		g := out[k]
		binary.LittleEndian.PutUint16(blob[2*i:], uint16(k))
		blob[2*n+i] = g.adv
		for r := range 15 {
			binary.BigEndian.PutUint16(blob[3*n+30*i+2*r:], g.rows[r])
		}
	}
	if err := os.WriteFile(outPath, blob, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %d glyphs (%d bytes) to %s; clipped=%d\n", n, len(blob), outPath, len(clipped))
	return nil
}

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 {
		fmt.Fprintf(os.Stderr, "usage: %s <fusion-pixel-12px-proportional-zh_tw.bdf> [out.bin]\n", os.Args[0])
		os.Exit(1)
	}
	src := os.Args[1]
	dst := ""
	if len(os.Args) == 3 {
		dst = os.Args[2]
	} else {
		_, file, _, _ := runtime.Caller(0)
		dst = filepath.Join(filepath.Dir(filepath.Dir(file)), "src", "glyphs.bin")
	}
	if err := build(src, dst); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
