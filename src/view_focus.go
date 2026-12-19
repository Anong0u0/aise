package src

import "math"

type focusKind uint8

const (
	focusOff focusKind = iota
	focusSoft
	focusBeam
)

func (d *desk) focusMode() focusKind {
	switch d.hub.conf.Focus {
	case "off":
		return focusOff
	case "beam":
		return focusBeam
	default:
		return focusSoft
	}
}

// focusActive 是現在要不要打焦點光；設定頁也打在設定那一欄，改效果時當場看得到
func (d *desk) focusActive(f *frame) bool {
	if d.focusMode() == focusOff || d.chartShown() || f.talk == 0 {
		return false
	}
	return d.mode.configuring() || !d.mode.paged() && (d.focus != onPast || f.past > 0)
}

// skyHorizon 是天空最底下那一列的顏色，抹平後接到三欄的上緣
func (d *desk) skyHorizon() []rgb {
	w := d.w
	out := make([]rgb, w)
	if len(d.sky.px) < w*d.sky.rows*2 || d.sky.rows == 0 {
		return out
	}
	rowY := d.sky.rows*2 - 1
	const rad = 3
	for x := range w {
		var r, g, b, cnt float64
		for dx := -rad; dx <= rad; dx++ {
			p := d.sky.at(max(0, min(w-1, x+dx)), rowY)
			r, g, b, cnt = r+p[0], g+p[1], b+p[2], cnt+1
		}
		out[x] = rgb{uint8(r / cnt), uint8(g / cnt), uint8(b / cnt)}
	}
	return out
}

// smoothBox 是 x0 到 x1 之間為 1、兩邊照高斯分布淡出的亮度
func smoothBox(x, x0, x1, sigma float64) float64 {
	inv := 1 / (math.Sqrt2 * max(1.0, sigma))
	return .5 * (math.Erf((x-x0)*inv) - math.Erf((x-x1)*inv))
}

func angularMask(lx, ly, px, py, aMin, aMax, soft float64) float64 {
	ang := math.Atan2(py-ly, px-lx)
	if ang >= aMin && ang <= aMax {
		return 1
	}
	dist := aMin - ang
	if ang > aMax {
		dist = ang - aMax
	}
	return math.Exp(-(dist / soft) * (dist / soft))
}

// paintFocus 照亮正在看的那一欄：柔光是整欄上緣亮，光束是從天空斜照下來
func (d *desk) paintFocus(f *frame) {
	if !d.focusActive(f) {
		return
	}
	mode := d.focusMode()
	x2 := f.list + 1 + f.talk
	cols := [3][2]int{{0, f.list}, {f.list + 1, x2}, {x2 + 1, d.w}}
	if f.past == 0 {
		cols[2] = [2]int{d.w, d.w}
	}
	on := d.focus
	if d.mode.configuring() {
		cols[1], cols[2], x2, on = [2]int{f.list + 1, d.w}, [2]int{d.w, d.w}, d.w, onTalk
	}
	top, bot := d.sky.rows, d.h-2
	c := cols[on]
	cw := float64(max(1, c[1]-c[0]))

	if mode == focusSoft {
		const peak, dimOther, barK = .18 * .82, .08, .70
		for i, col := range cols {
			lit := column(i) == on
			if lit && len(d.canvas.soft) != col[1]-col[0] {
				d.canvas.soft = make([]float64, col[1]-col[0])
				for x := range d.canvas.soft {
					u := (float64(x) + .5) / cw
					d.canvas.soft[x] = .74 + .26*math.Sin(math.Pi*u)
				}
			}
			for y := top; y < bot; y++ {
				row, n := d.canvas.row(y), float64(y-top)
				vy := math.Exp(-n / 22)
				var prev, dim rgb
				for x := col[0]; x < col[1]; x++ {
					p := &row[x]
					if lit {
						p.bg = mix(p.bg, f.accent, peak*vy*d.canvas.soft[x-col[0]])
						continue
					}
					if x == col[0] || p.bg != prev {
						prev, dim = p.bg, mix(p.bg, nightColor, dimOther)
					}
					p.bg = dim
				}
			}
		}
		barInk := mix(nightColor, f.accent, barK)
		for x := c[0]; x < c[1]; x++ {
			d.canvas.put(top, x, c[1], "▔", barInk, false)
		}
	} else {
		// 三欄底色先拉成一樣亮；選中的列、搜尋框、反白不動
		const peak, base, bleed, dimOther, tyndall, barMin, barMax = .22, .075, .18, .11, .32, .64, .92
		for y := top; y < bot; y++ {
			row, n := d.canvas.row(y), y-top
			s08, s10, flat := f.shade(n, .8), f.shade(n, 1), f.shade(n, .9)
			for x := range d.w {
				if row[x].bg == s08 || row[x].bg == s10 {
					row[x].bg = flat
				}
			}
		}
		cx := float64(c[0]+c[1]) / 2
		sx, sy, power, sun := d.sky.orb()
		horizon := d.skyHorizon()
		beamColor := mix(f.accent, hex("dce8ff"), .45)
		if sun {
			beamColor = mix(f.accent, hex("ffe2a8"), .48)
		}
		lx, ly := sx, min(sy, float64(top)*2-3.0)
		topPy, botPy := float64(top)*2+1.0, float64(bot)*2-1.0
		midPy := topPy + (botPy-topPy)*.42
		angs := [4]float64{
			math.Atan2(topPy-ly, float64(c[0])+2-lx),
			math.Atan2(topPy-ly, float64(c[1])-2-lx),
			math.Atan2(midPy-ly, float64(c[0])+2-lx),
			math.Atan2(midPy-ly, float64(c[1])-2-lx),
		}
		aMin, aMax := angs[0], angs[0]
		for _, a := range angs[1:] {
			aMin, aMax = min(aMin, a), max(aMax, a)
		}
		softAng := max(.18, (aMax-aMin)*.28)
		decayLen := max(56.0, math.Hypot(cx-lx, midPy-ly)*1.4)
		pathLo, pathHi := min(lx, float64(c[0])), max(lx, float64(c[1]))
		entryX := cx + max(-cw*.36, min(cw*.36, sx-cx))
		tilt := max(-.85, min(.85, (cx-sx)/(float64(max(1, d.w))*.48)))
		boost := .88 + .12*power
		maxSigma := max(3.5, cw*.22)

		for y := top; y < bot; y++ {
			row, n := d.canvas.row(y), float64(y-top)
			py := float64(y)*2 + 1.0
			vyBleed, vyMain, vyPath := math.Exp(-n/8.5), math.Exp(-n/25), math.Exp(-n/18)
			sigma := min(maxSigma, 5.5+n*.22)
			beamX, halfW := entryX+tilt*n*.75, cw*.38+n*.36
			for x := range d.w {
				px := float64(x) + .5
				bg := row[x].bg
				if vyBleed >= .01 {
					bg = mix(bg, horizon[x], bleed*vyBleed)
				}
				colW := smoothBox(px, float64(c[0]), float64(c[1]), sigma)
				dist := math.Abs(px-beamX) / halfW
				mainLight := colW * (base + (peak-base)*math.Exp(-dist*dist*1.45)) * vyMain * boost
				atten := math.Exp(-math.Hypot(px-lx, py-ly) / decayLen)
				cone := angularMask(lx, ly, px, py, aMin, aMax, softAng)
				pathWin := smoothBox(px, pathLo, pathHi, 8.0)
				pathLight := (1 - colW) * pathWin * cone * atten * vyPath * (peak * tyndall) * boost
				dim := dimOther * (1 - colW) * (1 - min(1, cone*pathWin))
				bg = mix(bg, nightColor, dim)
				row[x].bg = mix(bg, beamColor, min(.34, mainLight+pathLight))
			}
		}
		for _, bx := range [2]int{f.list, x2} {
			if bx <= 0 || bx >= d.w {
				continue
			}
			px := float64(bx) + .5
			for y := top; y < bot; y++ {
				n := float64(y - top)
				py := float64(y)*2 + 1.0
				colW := smoothBox(px, float64(c[0]), float64(c[1]), min(maxSigma, 5.5+n*.22))
				cone := angularMask(lx, ly, px, py, aMin, aMax, softAng) * smoothBox(px, pathLo, pathHi, 8.0)
				p := &d.canvas.row(y)[bx]
				p.fg = mix(p.fg, beamColor, .45*max(colW, cone*.7)*math.Exp(-n/24))
			}
		}
		for x := c[0]; x < c[1]; x++ {
			fx := float64(x) + .5
			edgeFade := smooth(min(1.0, min(fx-float64(c[0]), float64(c[1])-fx)/4.0))
			du := math.Abs(fx-entryX) / cw
			k := (barMin + (barMax-barMin)*math.Exp(-du*du*4.0)) * (.25 + .75*edgeFade)
			d.canvas.put(top, x, c[1], "▔", mix(nightColor, beamColor, k), false)
		}
	}

	// 照打光後的底色淡入，不然開頭會是暗字配亮底
	fade := func(y, x0, x1 int, a float64) {
		if a >= 1 || x0 >= x1 {
			return
		}
		row := d.canvas.row(y)
		for x := x0; x < x1 && x < d.w; x++ {
			if row[x].ch > ' ' && !(x == x1-1 && row[x].ch == '▐') {
				row[x].fg = mix(row[x].bg, row[x].fg, a)
			}
		}
	}
	if d.t < 1.2 {
		base := d.listTop()
		for y := range d.listRows() {
			fade(base+y, cols[0][0], cols[0][1], d.arrive(y))
		}
	}
	for y := range f.rows {
		if a := d.arrive(y); a < 1 {
			fade(top+3+y, cols[1][0], cols[1][1], a)
			fade(top+3+y, cols[2][0], cols[2][1], a)
		}
	}

	// 呼吸點之後單獨重畫，底色也要換成打光後的
	for i := range d.beats {
		b := &d.beats[i]
		if b.y >= top && b.y < bot && b.x >= 0 && b.x < d.w {
			b.bg = d.canvas.row(b.y)[b.x].bg
		}
	}
}
