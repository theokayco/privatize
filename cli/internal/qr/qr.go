// Package qr draws a QR code, so `privatize login` can show one to scan with a phone. Byte mode, error correction
// level M, versions 1 to 6 (up to 106 bytes: enough for a link with a code). It follows ISO/IEC 18004 and the
// layout of Project Nayuki's reference encoder. No outside packages, like the rest of the CLI.
package qr

import (
	"errors"
	"strings"
)

// Code is a square of modules; true is dark.
type Code struct {
	Size    int
	modules [][]bool
	fn      [][]bool
}

// Dark says whether the module at column x, row y is dark.
func (c *Code) Dark(x, y int) bool { return c.modules[y][x] }

// For each version 1–6 at level M: data codewords per block, error-correction codewords per block, blocks.
var levelM = [7][3]int{{}, {16, 10, 1}, {28, 16, 1}, {44, 26, 1}, {32, 18, 2}, {43, 24, 2}, {27, 16, 4}}

// ErrTooLong means the text doesn't fit in version 6.
var ErrTooLong = errors.New("qr: text too long")

// Encode makes the smallest code that holds text, with the mask that scores best.
func Encode(text string) (*Code, error) { return encode([]byte(text), -1) }

func encode(data []byte, forceMask int) (*Code, error) {
	ver := 0
	for v := 1; v <= 6; v++ {
		if 4+8+8*len(data) <= levelM[v][0]*levelM[v][2]*8 {
			ver = v
			break
		}
	}
	if ver == 0 {
		return nil, ErrTooLong
	}
	dataPer, eccPer, blocks := levelM[ver][0], levelM[ver][1], levelM[ver][2]
	capBits := dataPer * blocks * 8

	// Bits: mode (byte = 0100), count, the bytes, a terminator, then padding.
	var bits []bool
	put := func(v, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, v>>i&1 == 1)
		}
	}
	put(4, 4)
	put(len(data), 8)
	for _, b := range data {
		put(int(b), 8)
	}
	put(0, min(4, capBits-len(bits)))
	put(0, (8-len(bits)%8)%8)
	for pad := 0xEC; len(bits) < capBits; pad ^= 0xEC ^ 0x11 {
		put(pad, 8)
	}
	words := make([]byte, len(bits)/8)
	for i, b := range bits {
		if b {
			words[i/8] |= 1 << (7 - i%8)
		}
	}

	// Error correction per block, then interleave.
	div := rsDivisor(eccPer)
	var dataBlocks, eccBlocks [][]byte
	for b := 0; b < blocks; b++ {
		d := words[b*dataPer : (b+1)*dataPer]
		dataBlocks = append(dataBlocks, d)
		eccBlocks = append(eccBlocks, rsRemainder(d, div))
	}
	var all []byte
	for i := 0; i < dataPer; i++ {
		for _, d := range dataBlocks {
			all = append(all, d[i])
		}
	}
	for i := 0; i < eccPer; i++ {
		for _, e := range eccBlocks {
			all = append(all, e[i])
		}
	}

	size := 17 + 4*ver
	c := &Code{Size: size, modules: grid(size), fn: grid(size)}
	c.functionPatterns(ver)
	c.place(all)

	best, bestScore := 0, -1
	for m := 0; m < 8; m++ {
		if forceMask >= 0 && m != forceMask {
			continue
		}
		c.mask(m)
		c.formatBits(m)
		if s := c.penalty(); bestScore < 0 || s < bestScore {
			best, bestScore = m, s
		}
		c.mask(m) // XOR again: undone
	}
	c.mask(best)
	c.formatBits(best)
	return c, nil
}

func grid(n int) [][]bool {
	g := make([][]bool, n)
	for i := range g {
		g[i] = make([]bool, n)
	}
	return g
}

func (c *Code) set(x, y int, dark bool) { c.modules[y][x] = dark; c.fn[y][x] = true }

func (c *Code) functionPatterns(ver int) {
	n := c.Size
	for i := 0; i < n; i++ {
		c.set(6, i, i%2 == 0)
		c.set(i, 6, i%2 == 0)
	}
	for _, p := range [][2]int{{3, 3}, {n - 4, 3}, {3, n - 4}} {
		for dy := -4; dy <= 4; dy++ {
			for dx := -4; dx <= 4; dx++ {
				x, y := p[0]+dx, p[1]+dy
				if x >= 0 && x < n && y >= 0 && y < n {
					d := max(abs(dx), abs(dy))
					c.set(x, y, d != 2 && d != 4)
				}
			}
		}
	}
	if ver >= 2 { // one alignment pattern for versions 2–6; the others would sit on the finders
		a := 4*ver + 10
		for dy := -2; dy <= 2; dy++ {
			for dx := -2; dx <= 2; dx++ {
				c.set(a+dx, a+dy, max(abs(dx), abs(dy)) != 1)
			}
		}
	}
	c.formatBits(0) // reserves the format areas; drawn for real once the mask is chosen
}

func (c *Code) formatBits(mask int) {
	data := 0<<3 | mask // level M is 00
	rem := data
	for i := 0; i < 10; i++ {
		rem = rem<<1 ^ (rem>>9)*0x537
	}
	bits := (data<<10 | rem) ^ 0x5412
	bit := func(i int) bool { return bits>>i&1 == 1 }
	n := c.Size
	for i := 0; i <= 5; i++ {
		c.set(8, i, bit(i))
	}
	c.set(8, 7, bit(6))
	c.set(8, 8, bit(7))
	c.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		c.set(14-i, 8, bit(i))
	}
	for i := 0; i < 8; i++ {
		c.set(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		c.set(8, n-15+i, bit(i))
	}
	c.set(8, n-8, true) // the dark module
}

// place lays the codewords in the zigzag, two columns at a time from the bottom right, skipping the timing column.
func (c *Code) place(words []byte) {
	n, i := c.Size, 0
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for v := 0; v < n; v++ {
			for j := 0; j < 2; j++ {
				x := right - j
				y := v
				if (right+1)&2 == 0 {
					y = n - 1 - v
				}
				if !c.fn[y][x] && i < len(words)*8 {
					c.modules[y][x] = words[i>>3]>>(7-i&7)&1 == 1
					i++
				}
			}
		}
	}
}

func (c *Code) mask(m int) {
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.fn[y][x] {
				continue
			}
			var flip bool
			switch m {
			case 0:
				flip = (x+y)%2 == 0
			case 1:
				flip = y%2 == 0
			case 2:
				flip = x%3 == 0
			case 3:
				flip = (x+y)%3 == 0
			case 4:
				flip = (x/3+y/2)%2 == 0
			case 5:
				flip = x*y%2+x*y%3 == 0
			case 6:
				flip = (x*y%2+x*y%3)%2 == 0
			case 7:
				flip = ((x+y)%2+x*y%3)%2 == 0
			}
			if flip {
				c.modules[y][x] = !c.modules[y][x]
			}
		}
	}
}

// penalty scores how hard the code is to read (lower is better): long runs, 2×2 blocks, finder look-alikes, balance.
func (c *Code) penalty() int {
	n, score, dark := c.Size, 0, 0
	at := func(x, y int, rows bool) bool {
		if rows {
			return c.modules[y][x]
		}
		return c.modules[x][y]
	}
	finder := []bool{true, false, true, true, true, false, true}
	for _, rows := range []bool{true, false} {
		for y := 0; y < n; y++ {
			run := 1
			for x := 1; x <= n; x++ {
				if x < n && at(x, y, rows) == at(x-1, y, rows) {
					run++
					continue
				}
				if run >= 5 {
					score += 3 + run - 5
				}
				run = 1
			}
			for x := 0; x+7 <= n; x++ {
				match := true
				for k, f := range finder {
					if at(x+k, y, rows) != f {
						match = false
						break
					}
				}
				if !match {
					continue
				}
				light := func(from, to int) bool { // outside the code counts as light
					for k := from; k < to; k++ {
						if k >= 0 && k < n && at(k, y, rows) {
							return false
						}
					}
					return true
				}
				if light(x-4, x) || light(x+7, x+11) {
					score += 40
				}
			}
		}
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if c.modules[y][x] {
				dark++
			}
			if x+1 < n && y+1 < n {
				v := c.modules[y][x]
				if c.modules[y][x+1] == v && c.modules[y+1][x] == v && c.modules[y+1][x+1] == v {
					score += 3
				}
			}
		}
	}
	total := n * n
	k := (abs(dark*20-total*10)+total-1)/total - 1
	return score + max(k, 0)*10
}

func rsMul(x, y byte) byte {
	z := 0
	for i := 7; i >= 0; i-- {
		z = z<<1 ^ (z>>7)*0x11D
		z ^= int(y>>i&1) * int(x)
	}
	return byte(z)
}

func rsDivisor(degree int) []byte {
	r := make([]byte, degree)
	r[degree-1] = 1
	root := byte(1)
	for i := 0; i < degree; i++ {
		for j := range r {
			r[j] = rsMul(r[j], root)
			if j+1 < degree {
				r[j] ^= r[j+1]
			}
		}
		root = rsMul(root, 2)
	}
	return r
}

func rsRemainder(data, div []byte) []byte {
	r := make([]byte, len(div))
	for _, b := range data {
		f := b ^ r[0]
		copy(r, r[1:])
		r[len(r)-1] = 0
		for i := range r {
			r[i] ^= rsMul(div[i], f)
		}
	}
	return r
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// Lines draws the code for a terminal, two rows of modules per line with half blocks, dark on light, inside a quiet
// zone of `quiet` modules. The caller sets the colours: dark text on a light background reads on any terminal theme.
func (c *Code) Lines(quiet int) []string {
	n := c.Size + 2*quiet
	dark := func(x, y int) bool {
		x, y = x-quiet, y-quiet
		return x >= 0 && y >= 0 && x < c.Size && y < c.Size && c.modules[y][x]
	}
	var out []string
	for y := 0; y < n; y += 2 {
		line := make([]rune, 0, n)
		for x := 0; x < n; x++ {
			top, bottom := dark(x, y), y+1 < n && dark(x, y+1)
			switch {
			case top && bottom:
				line = append(line, '█')
			case top:
				line = append(line, '▀')
			case bottom:
				line = append(line, '▄')
			default:
				line = append(line, ' ')
			}
		}
		out = append(out, string(line))
	}
	return out
}

// BigLines draws each module as two full blocks on a line of its own: about four times the area of Lines, and no
// half blocks, which some terminals draw with gaps between lines. It needs a terminal about 2*(Size+2*quiet) wide
// and Size+2*quiet tall.
func (c *Code) BigLines(quiet int) []string {
	n := c.Size + 2*quiet
	var out []string
	for y := 0; y < n; y++ {
		var b strings.Builder
		for x := 0; x < n; x++ {
			xx, yy := x-quiet, y-quiet
			if xx >= 0 && yy >= 0 && xx < c.Size && yy < c.Size && c.modules[yy][xx] {
				b.WriteString("██")
			} else {
				b.WriteString("  ")
			}
		}
		out = append(out, b.String())
	}
	return out
}
