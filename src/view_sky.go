package src

import (
	_ "embed"
	"math"
	"math/rand/v2"
	"sort"
	"time"
)

// 天空橫軸是一天 24 小時：太陽或月亮停在選中那段你最後說話的時刻，整個畫面的底色和重點色跟著那個時刻走。

type stop struct {
	hour  float64
	color rgb
}

var (
	skyStops    = stops(0, "0b1230", 4, "121a40", 5.4, "4a2d5c", 6.5, "d0715a", 7.6, "d9a27c", 9.5, "5f98c4", 12, "4b92cf", 15, "4d8ec6", 16.6, "c0926e", 17.7, "e07a48", 18.8, "8a3d62", 20.4, "2a2155", 24, "0b1230")
	airStops    = stops(0, "1a2044", 4.5, "241f45", 6.5, "4a2a30", 8.5, "35302e", 12, "23303a", 15.5, "2a2f35", 17.7, "4d2a1e", 19.2, "3a2038", 21, "1f1d42", 24, "1a2044")
	accentStops = stops(0, "a9b6ff", 4.5, "b3a8f8", 6.2, "f7a8b4", 7.6, "ffc493", 8.5, "fbe3b8", 9.1, "e6ebf2", 10, "a8d6f5", 14.2, "a4d4fb", 14.9, "e3eaf3", 15.6, "fbe1ac", 16.4, "ffd29a", 17.8, "ffa883", 19.4, "eb9fd2", 21.5, "c0adfb", 24, "a9b6ff")

	nightColor = hex("0c0c0e") // 最底的底色
	whiteColor = hex("ffffff")
	askColor   = hex("ffd166")
	aliveColor = hex("7ee2a0")
)

func stops(v ...any) []stop {
	var out []stop
	for i := 0; i < len(v); i += 2 {
		h, ok := v[i].(float64)
		if !ok {
			h = float64(v[i].(int))
		}
		out = append(out, stop{h, hex(v[i+1].(string))})
	}
	return out
}

func wrapHour(h float64) float64 {
	if h = math.Mod(h, 24); h < 0 {
		h += 24
	}
	return h
}

func tint(ss []stop, h float64) rgb {
	h = wrapHour(h)
	i := max(1, min(len(ss)-1, sort.Search(len(ss), func(i int) bool { return ss[i].hour >= h })))
	a, b := ss[i-1], ss[i]
	return mix(a.color, b.color, round2((h-a.hour)/(b.hour-a.hour)))
}

func round2(v float64) float64 { return math.RoundToEven(v*100) / 100 }

func smooth(p float64) float64 { p = min(1, max(0, p)); return p * p * (3 - 2*p) }
func ease(p float64) float64   { p = min(1, max(0, p)); return 1 - (1-p)*(1-p)*(1-p) }

func hourOf(t time.Time) float64 {
	h, m, s := t.Clock()
	return float64(h) + float64(m)/60 + float64(s)/3600
}

type light [3]float64

func (c rgb) light() light { return light{float64(c.r), float64(c.g), float64(c.b)} }

func (p *light) blend(c light, k float64) {
	p[0] += (c[0] - p[0]) * k
	p[1] += (c[1] - p[1]) * k
	p[2] += (c[2] - p[2]) * k
}

// 去掉最低一位：肉眼看不出，天空緩緩變化時卻能少送很多格
func (p light) rgb() rgb { return rgb{uint8(p[0]) &^ 1, uint8(p[1]) &^ 1, uint8(p[2]) &^ 1} }

type star struct{ x, y, phase, speed float64 }

var scatter struct {
	noise [64][64]float64
	dust  [4096]float64
	stars [90]star
}

func sow() {
	s := &scatter
	r := rand.New(rand.NewPCG(11, 0))
	for y := range s.noise {
		for x := range s.noise[y] {
			s.noise[y][x] = r.Float64()
		}
	}
	for i := range s.dust {
		s.dust[i] = r.Float64()
	}
	for i := range s.stars {
		s.stars[i] = star{r.Float64(), r.Float64() * .8, r.Float64() * 6.28, .6 + r.Float64()*1.6}
	}
}

func dust(i int) float64 { return scatter.dust[i&4095] }

func noise(x, y float64) float64 {
	xi, yi := math.Floor(x), math.Floor(y)
	fx, fy := x-xi, y-yi
	a, b := &scatter.noise[int(yi)&63], &scatter.noise[(int(yi)+1)&63]
	i, j := int(xi)&63, (int(xi)+1)&63
	fx, fy = fx*fx*(3-2*fx), fy*fy*(3-2*fy)
	return (a[i]+(a[j]-a[i])*fx)*(1-fy) + (b[i]+(b[j]-b[i])*fx)*fy
}

// glyphs.bin：Fusion Pixel 12px（zh_tw）的點陣，授權在 licenses/fusion-pixel。各欄連放 N 筆：碼點(uint16)、字寬(1 byte)、點陣(15 列 × 2 bytes，第 12 列在基線上)
//
//go:embed glyphs.bin
var glyphData string

const glyphSize = 33

type pixel struct {
	x, y int
	edge bool // 筆畫的右緣或上緣，細塵從這裡飄走
}

// glyphs 把名字排成像素，15 px 高（漢字佔中間 12 px）；超過 room 就不再排。回傳由左到右的像素
func glyphs(name string, room int) (px []pixel) {
	n := len(glyphData) / glyphSize
	code := func(i int) rune { return rune(glyphData[2*i]) | rune(glyphData[2*i+1])<<8 }
	find := func(r rune) int {
		i := sort.Search(n, func(i int) bool { return code(i) >= r })
		if i < n && code(i) == r {
			return i
		}
		return -1
	}
	x, edge := 0, -9
	for _, r := range name {
		if x > room {
			break
		}
		i := find(r)
		if i < 0 {
			i = find('□')
		}
		advance, bits := int(glyphData[2*n+i]), glyphData[3*n+30*i:]
		from, left := len(px), room*2
		for y := range 15 {
			row := uint16(bits[2*y])<<8 | uint16(bits[2*y+1])
			for b := range 16 {
				if row&(1<<(15-b)) != 0 {
					px, left = append(px, pixel{x: x + b, y: y}), min(left, x+b)
				}
			}
		}
		if len(px) > from { // 兩個字的筆畫至少隔一個像素
			push := max(0, edge+2-left)
			x += push
			for i := from; i < len(px); i++ {
				px[i].x += push
				edge = max(edge, px[i].x)
			}
		}
		x += advance
	}
	sort.Slice(px, func(i, j int) bool { return px[i].x < px[j].x || px[i].x == px[j].x && px[i].y < px[j].y })
	on := make(map[[2]int]bool, len(px))
	for _, p := range px {
		on[[2]int{p.x, p.y}] = true
	}
	for i, p := range px {
		px[i].edge = !on[[2]int{p.x + 1, p.y}] || !on[[2]int{p.x, p.y - 1}]
	}
	return px
}

// axis 是天空和作息圖共用的橫軸：0 時在第幾格、24 小時多寬
type axis struct{ x0, width float64 }

func (a axis) at(hour float64) float64 { return a.x0 + hour/24*a.width }

// sky 是畫到一半的天空。一列兩層像素，上面再疊八分之一格的細點
type sky struct {
	w, rows int
	axis    axis
	hour    float64
	t       float64
	px      []light // w × rows*2
	specks  []speck // w × rows
	text    []skyGlyph
	marks   []skyMark
	edges   []pixel
	clouds  []float64
	cloudAt int
	hue     []light // 每一欄的天色，只看時間軸
	base    []light // 同一幀的按鍵和滾輪只重畫標題與細點
}

type skyMark struct {
	x, y int
	k    float64
}

type speck struct {
	dots  uint8
	color light
	k     float64
}

func (s *sky) at(x, y int) *light { return &s.px[y*s.w+x] }

// orb 是太陽或月亮的位置、多亮、是不是太陽。快到地平線時淡掉，換另一個上來
func (s *sky) orb() (x, y, power float64, sun bool) {
	h := wrapHour(s.hour)
	a := math.Sin(math.Pi * math.Mod(h+18, 12) / 12)
	return s.axis.at(h), (12.5 - 9*a) * float64(s.rows) / 8, smooth(a * 7), h >= 6 && h < 18
}

func (s *sky) paint(w, rows int, ax axis, hour, t float64) {
	n := rows * 2
	resized := s.w != w || len(s.px) != w*n
	stable := !resized && s.axis == ax && s.hour == hour
	if resized {
		s.px, s.specks = make([]light, w*n), make([]speck, w*rows)
		s.text = make([]skyGlyph, w*rows)
		s.base = nil
		s.hue = make([]light, w)
		s.clouds, s.cloudAt = make([]float64, (w+1)/2*n), math.MinInt
	} else if stable && s.t == t && len(s.base) > 0 {
		copy(s.px, s.base)
		s.stars()
		return
	}
	if resized || s.axis != ax {
		for x := range w {
			s.hue[x] = tint(skyStops, (float64(x)+.5-ax.x0)/ax.width*24).light()
		}
	}
	s.w, s.rows, s.axis, s.hour, s.t = w, rows, ax, hour, t
	sx, sy, power, sun := s.orb()

	// 兩層雲隨風往右。只在位置變動時重算。
	if at := int(math.RoundToEven(t * 10)); at != s.cloudAt {
		s.cloudAt = at
		u := float64(at) / 10
		for y := range n {
			for x := 0; x < w; x += 2 {
				fx, fy := float64(x), float64(y)
				s.clouds[y*((w+1)/2)+x/2] = smooth((noise(fx*.042-u*.10, fy*.20+u*.012)*.68 + noise(fx*.12-u*.19+40, fy*.42)*.32 - .47) / .34)
			}
		}
	}
	glow := light{206, 216, 245}
	low := glow
	if sun {
		glow = light{255, 226, 168}
		low = mix(hex("ffb27a"), hex("ffe6b8"), smooth(math.Sin(math.Pi*math.Mod(wrapHour(hour)+18, 12)/12)*1.4)).light()
	}
	base := nightColor.light()
	var depth [16]float64
	for y := range n {
		depth[y] = .26 + .62*math.Pow(float64(y+1)/float64(n), 1.15)
	}
	for x := range w {
		c := s.hue[x]
		far := math.Abs(float64(x) - sx)
		far = min(far, math.Abs(ax.width-far))
		lit := .34 + .66*math.Exp(-(far/44)*(far/44)) // 太陽附近才亮
		for y := range n {
			p := base
			p.blend(c, depth[y]*lit)
			p.blend(low, s.clouds[y*((w+1)/2)+x/2]*(.02+.30*(lit-.34)))
			*s.at(x, y) = p
		}
	}
	core, reach, spread, strength := 2.1, 15., 3.6, .55
	if sun {
		core, reach, spread, strength = 2.6, 24, 6.2, .78
	}
	for _, off := range [3]float64{-ax.width, 0, ax.width} { // 走到畫面邊緣會從另一頭進來
		cx := sx + off
		for x := max(0, int(cx-reach)); x < min(w, int(cx+reach)+1); x++ {
			for y := range n {
				dx, dy := float64(x)-cx, (float64(y)-sy)*1.05
				d, k := math.Sqrt(dx*dx+dy*dy), 1.
				if d >= core { // 光暈緩緩伸縮
					k = strength * math.Exp(-(d-core)/(spread*(.72+.56*noise(math.Atan2(dy, dx)*1.6+9, t*.55))))
				}
				if k *= power; k < .02 {
					continue
				}
				c := low
				if sun && d < core {
					c = light{255, 214, 128}
				}
				s.at(x, y).blend(c, k)
			}
		}
	}
	s.base = s.base[:0]
	if stable {
		s.base = append(s.base, s.px...)
	}
	s.stars()
}

func (s *sky) stars() {
	clear(s.specks)
	w, n, ax, t := s.w, 2*s.rows, s.axis, s.t
	for _, p := range scatter.stars { // 星星只在夜裡那一側
		h := wrapHour((p.x*float64(w) - ax.x0) / ax.width * 24)
		k := (5 - h) / 1.5
		if h >= 12 {
			k = (h - 19.3) / 1.5
		}
		if k > 0 {
			s.speck(p.x*float64(w), p.y*float64(n), light{236, 238, 255}, min(1, k)*(.42+.34*math.Sin(t*p.speed+p.phase)))
		}
	}
}

// speck 點一粒細點，x 是格、y 是像素，落在八分之一格上
func (s *sky) speck(x, y float64, c light, k float64) {
	if k < .04 || x < 0 || y < 0 || x >= float64(s.w) || y >= float64(s.rows*2) {
		return
	}
	p := &s.specks[int(y/2)*s.w+int(x)]
	p.dots |= [4][2]uint8{{1, 8}, {2, 16}, {4, 32}, {64, 128}}[int(y*2)%4][int(x*2)%2]
	p.color, p.k = c, max(k, p.k)
}

// headline 是大字標題：x 是起點，room 是最多幾格
type headline struct {
	x, room int
	px      []pixel
	faded   bool // 放不下，右邊淡掉
}

// place 把名字的筆畫排在正中間；整個畫面都放不下才從左邊排起、右邊淡掉
func place(name string, w int) headline {
	px := glyphs(name, w)
	left, wide := 0, 0 // 只算筆畫，字兩側的留白不一樣寬
	if len(px) > 0 {
		left = px[0].x
		wide = px[len(px)-1].x + 1 - left
	}
	at := max(2, (w-wide)/2) - left
	h := headline{x: at, room: w - at - 3}
	end := sort.Search(len(px), func(i int) bool { return px[i].x >= h.room })
	h.px, h.faded = px[:end], end < len(px)
	return h
}

// title 畫點陣名稱。換段時舊筆畫化成細塵、順著 dir 飄過去再凝成新名稱；停著時邊緣的細塵隨風飄。
// dt 是換過來多久了；age 是 0 到 1，越久沒聊飄走的越多
func (s *sky) title(name, old headline, dt, dir, age float64) {
	if len(name.px) == 0 {
		return
	}
	const top = 0
	w, n, t := s.w, s.rows*2, s.t
	sx, sy, power, sun := s.orb()
	marks := s.marks[:0]
	dot := func(x, y int, c light, k float64) {
		if y >= 0 && y < n && x >= 0 && x < w {
			s.at(x, y).blend(c, k)
		}
	}
	cold, warm := light{224, 229, 248}, light{236, 240, 255}
	if sun {
		cold, warm = light{232, 236, 250}, light{255, 240, 208}
	}
	ink := func(x, y float64) light { // 靠近太陽偏暖，遠的偏冷
		dx, dy := x-sx, (y-sy)*1.4
		c := cold
		c.blend(warm, math.Exp(-(dx*dx+dy*dy)/(46*46)))
		return c
	}
	if dt < .6 { // 舊筆畫先退成細塵，多出來的往前飄散
		shift := old.x - name.x
		for j, p := range old.px {
			grain := dust((p.x+shift)*131 + p.y*37)
			u := float64(p.x+shift) / float64(old.px[len(old.px)-1].x+shift+1)
			if dir <= 0 {
				u = 1 - u
			}
			q := max(0, (dt-.12*u-.10*grain)/.5)
			if q < .3 {
				marks = append(marks, skyMark{old.x + p.x, top + p.y, .96 * (1 - smooth(q/.3))})
			}
			if j%2 == 1 && q > .05 && q < .8 && len(old.px) > len(name.px) {
				x, y := float64(old.x+p.x), float64(top+p.y)
				s.speck(x+dir*q*q*(30+50*grain), y+q*q*(dust(j*7)-.65)*16, ink(x, y), .8*math.Sin(math.Pi*q/.8))
			}
		}
	}
	wide := float64(name.px[len(name.px)-1].x + 1)
	edges := s.edges[:0]
	for j, p := range name.px {
		grain, fade := dust(p.x*131+p.y*37), 1.
		if name.faded {
			fade = min(1, float64(name.room-p.x)/18)
		}
		if dt <= .75 {
			u := float64(p.x) / wide
			if dir <= 0 {
				u = 1 - u
			}
			if q := (dt - .12*u - .10*grain) / .5; q < 1 {
				if q <= 0 {
					continue
				}
				m := smooth(q)
				x, y := float64(p.x), float64(p.y)
				fromX, fromY := x-24-60*grain, y+(grain-.6)*18
				if len(old.px) > 0 {
					o := old.px[j*len(old.px)/len(name.px)]
					fromX, fromY = float64(o.x+old.x-name.x), float64(o.y)
				}
				puff, z := math.Sin(math.Pi*m), dust(j*7)
				atX := fromX + (x-fromX)*m + dir*puff*(3+14*grain)
				atY := fromY + (y-fromY)*m + puff*((z-.6)*10+2.2*math.Sin(atX*.16+t*3))
				if puff > .05 {
					s.speck(float64(name.x)+atX+z*.9, top+atY+grain*.9, ink(x, y), fade*math.Sqrt(puff)*(.45+.55*z))
				}
				if q > .55 {
					marks = append(marks, skyMark{name.x + p.x, top + p.y, .96 * fade * smooth((q-.55)/.45)})
				}
				continue
			}
		}
		if p.edge && grain < .04+.14*age {
			edges = append(edges, p)
		}
		marks = append(marks, skyMark{name.x + p.x, top + p.y, fade})
	}
	s.marks, s.edges = marks, edges
	burnt := light{60, 36, 20}
	for _, m := range marks { // 影子先落，字再疊上去；蓋到太陽時四周壓更暗，字才讀得到
		dx, dy := float64(m.x)-sx, float64(m.y)-sy
		hot := smooth((9-math.Sqrt(dx*dx+dy*dy))/6) * power
		dot(m.x+1, m.y+1, light{8, 9, 16}, (.26+.2*hot)*m.k)
		if hot > 0 {
			dot(m.x-1, m.y, burnt, .5*hot*m.k)
			dot(m.x+1, m.y, burnt, .5*hot*m.k)
			dot(m.x, m.y+1, burnt, .4*hot*m.k)
		}
	}
	for _, m := range marks {
		dot(m.x, m.y, ink(float64(m.x), float64(m.y)), m.k)
	}
	if len(edges) == 0 || dt <= .6 {
		return
	}
	drift := light{214, 224, 255}
	if sun {
		drift = light{255, 222, 160}
	}
	for k := range 54 + int(40*age) {
		_, phase := math.Modf(t*(.07+.07*dust(k)) + dust(k+500))
		p := edges[int(dust(k+900)*float64(len(edges)))]
		x := float64(name.x+p.x) + phase*(34+80*dust(k+1300))
		y := float64(top+p.y) - phase*8*(dust(k+1700)-.25) + 1.8*math.Sin(phase*8+float64(k))
		s.speck(x, y, drift, math.Pow(math.Sin(math.Pi*phase), .7)*(.5+.5*dust(k+2100))*min(1, (dt-.6)/.9))
	}
}
