package src

import (
	"cmp"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// 桌面：清單、對話、你說過的話三欄並排，全部照同一道天光。換一段，太陽就走到你當時說話的時刻。

type convo struct {
	labels listLabels
	s      Session
	name   string // 自訂名，沒有就用標題
	named  bool
	title  string
	proj   string
	said   []said
	reply  reply
	known  bool // 回覆讀過了
	when   time.Time
	rank   int // 搜尋對在哪
	spans  []*block
}

// tier 是搜尋同層內的優先順序：有命名、手動未命名、自動化未命名
func (c *convo) tier() int {
	if c.named {
		return 0
	}
	if c.s.Auto {
		return 2
	}
	return 1
}

type group struct {
	key    string
	name   string
	convos []*convo
	folded bool
}

type deskMode uint8

const (
	atList deskMode = iota
	atHelp
	atSettings
	atHints // 設定裡的子畫面：自訂底列提示與順序
	finding
	naming
	placing // 資料夾不在了，打字填要在哪裡接續
	filling // 設定裡打字
	binding // 設定裡等你按新的按鍵
)

func (m deskMode) typing() bool { return m == finding || m == naming || m == placing || m == filling }

// configuring 是在設定頁，或設定頁上開著打字、等按鍵的小視窗
func (m deskMode) configuring() bool { return m == atSettings || m == binding || m == filling }

// paged 是右邊換成全部按鍵、設定或底列提示編輯頁
func (m deskMode) paged() bool {
	return m == atHelp || m == atSettings || m == atHints || m == filling || m == binding
}

type column uint8

const (
	onList column = iota
	onTalk
	onPast
)

// sun 是太陽走到幾點：從 hour 出發、速度 v，臨界阻尼走到 to，走到就停，不晃
type sun struct{ hour, v, from, to, pull float64 }

func (s sun) at(t float64) (hour, speed float64) {
	u := max(0, t-s.from)
	a := s.hour - s.to
	b := s.v + s.pull*a
	e := math.Exp(-s.pull * u)
	return s.to + (a+b*u)*e, (b - s.pull*(a+b*u)) * e
}

type desk struct {
	loadProcs int
	hub       *Hub
	talks     *talks
	now       time.Time
	today     int

	only             string // 只看哪一家；空的是全部
	unnamed          bool
	auto             bool
	byProj           bool
	findScope        loadScope // 搜尋中臨時切到的範圍，不寫進 view.json
	findScoped       bool
	query            string
	terms            []searchTerm
	hits             [][]rune         // 搜尋的字，畫面上反白
	matches          map[*convo]match // 搜尋對上哪一句，要畫的時候才找
	origin           string           // 開始找之前停在哪一段，清掉搜尋就回去
	convos           []*convo         // 依你最後說話的時間，新的在前
	listed           loadScope        // convos 是照哪個範圍列的
	found            []*convo         // 符合搜尋的；沒在找就是全部
	groups           []*group
	ordered, ranked  []*convo
	layout           []entry
	layoutKey        listLayout
	visible          []listedRow
	folds            map[string]bool // false 表示已展開，不再繼承舊版同名專案的折疊狀態
	legacyFolds      map[string]bool
	cur, was         *convo
	pending          []*convo // nil 表示回覆都收齊了，空切片則在等最後一批
	running, waiting int
	counted          bool

	generation                   uint64 // 換過清單後，前一批回覆不再寫入快取
	lastReload, lastAsk          time.Time
	refreshPending, refreshTimer bool

	mode       deskMode
	focus      column // ↑↓ 在捲哪一欄；onList 就是換一段
	tops       [3]offset
	inChart    bool
	chartFound bool // 找東西時改看作息圖
	hadChart   bool // 上一次開合之前，畫面上是不是作息圖
	alone      bool // 作息圖只看選中那段
	scroll     int
	follow     bool // 設定捲到選中的那列
	pick       int
	sheet      int      // 設定頁在第幾個分頁
	hintRoom   int      // 拖曳時預覽最多佔過幾列，折行變少也不讓底下的列跳動
	keptHints  []string // 這次開著時自己排過的底列提示，換成檔位後還能切回來
	hintPick   int
	field      input
	form       form
	room       int // 打字框寬度
	fieldX     int
	fieldY     int
	target     Session // 正在命名、等確認或要換資料夾的那段
	todo       rune    // 小視窗在問要不要做的事：'D' 刪除、'I' 忽略、'd' 拿掉名字、'e' 再開一個；0 是沒在問
	askYes     bool    // 確認小視窗焦點在左邊確認鈕；false 是預設在取消
	note       string  // 最底下那列的訊息，按任何鍵就消失
	told       string  // 底列說過哪些對話讀不到，同一個原因不重複說
	copying    *copiedMsg
	deleting   map[string]bool
	asking     map[string]bool // 正在背景問的工具
	quitting   bool
	leaving    bool // 正要把終端機交給接續的程式

	w, h   int
	canvas *canvas
	screen *terminal
	sky    sky
	heads  map[string]headline
	plan   *chart
	view   chartView
	list   listView
	wide   [3]int // 拖出來的欄寬；0 是照視窗自己配
	mouse  mouse
	strips []strip // 畫面上每一列字，選字複製用
	picked picked
	pages  pageCache // 排好的文字：兩欄的節錄和全文
	dirty  bool      // 天空以外要重畫
	beats  []beat

	// 動畫時鐘：只在有動畫時走，所以停一陣子再回來不會跳
	t, movedAt, turnedAt float64
	sweepUntil           float64
	dir                  float64
	sun                  sun
	atNow                bool // 天空暫停在現在（開場預設 true，換段或點頂欄切換）
	trail                map[*convo]float64
	last                 time.Time
	ticking, blurred     bool
	blurredAt            time.Time
	tickSlow             bool
	tickID               uint64
	touched              time.Time
}

func newDesk(hub *Hub) *desk {
	d := &desk{hub: hub}
	d.loadInitial()
	return d
}

func (d *desk) loadInitial() {
	sow()
	d.hub.conf.Keys = d.hub.conf.Keys.resolve()
	d.hub.askRule = compileAskRules(d.hub.conf.Ask)
	d.talks, d.dir, d.turnedAt, d.atNow = newTalks(d.hub.dirs), 1, -9, true
	d.trail, d.asking, d.touched = map[*convo]float64{}, map[string]bool{}, time.Now()
	d.recall()
	d.reload(d.scope(), "")
	d.sun = sun{from: .05, to: hourOf(d.skyTime()), pull: 4.6} // 打開時太陽從午夜走到那一刻
}

// viewState 是 view.json：上次看清單的方式
type viewState struct {
	Chart     bool     `json:"chart"`
	ByProject bool     `json:"byProject"`
	Unnamed   bool     `json:"unnamed"`
	Auto      bool     `json:"auto"`
	Alone     bool     `json:"alone"`
	Tool      string   `json:"tool"`
	Folded    []string `json:"folded"`
	Expanded  []string `json:"expanded,omitempty"`
	ListWidth int      `json:"listWidth"`
	PastWidth int      `json:"pastWidth"`
}

func (d *desk) remember() {
	folded := make([]string, 0, len(d.folds)+len(d.legacyFolds))
	var expanded []string
	for name := range d.legacyFolds {
		folded = append(folded, "project "+name)
	}
	for key, closed := range d.folds {
		if closed {
			folded = append(folded, key)
		} else {
			expanded = append(expanded, key)
		}
	}
	slices.Sort(folded)
	slices.Sort(expanded)
	b, _ := json.MarshalIndent(viewState{
		Chart: d.inChart, ByProject: d.byProj, Unnamed: d.unnamed, Auto: d.auto, Alone: d.alone, Tool: d.only,
		Folded: folded, Expanded: expanded, ListWidth: d.wide[onList], PastWidth: d.wide[onPast],
	}, "", " ")
	writeCache(d.hub.viewPath(), b)
}

func (d *desk) recall() {
	var v viewState
	if b, err := os.ReadFile(d.hub.viewPath()); err == nil {
		json.Unmarshal(b, &v)
	}
	d.inChart, d.byProj, d.unnamed, d.auto, d.alone, d.only = v.Chart, v.ByProject, v.Unnamed, v.Auto, v.Alone, v.Tool
	d.folds = map[string]bool{}
	d.legacyFolds = map[string]bool{}
	for _, key := range v.Folded {
		if name, old := strings.CutPrefix(key, "project "); old {
			d.legacyFolds[name] = true
		} else {
			d.folds[key] = true
		}
	}
	for _, key := range v.Expanded {
		d.folds[key] = false
	}
	d.wide[onList], d.wide[onPast] = v.ListWidth, v.PastWidth
}

func dayOf(t time.Time) int {
	t = t.Local()
	_, off := t.Zone()
	return int(math.Floor(float64(t.Unix()+int64(off)) / 86400))
}

func dateOf(day int) time.Time { return time.Unix(int64(day)*86400, 0).UTC() }

func weekday(t time.Time) string {
	if english {
		return t.Format("Mon")[:2]
	}
	return []string{"日", "一", "二", "三", "四", "五", "六"}[t.Weekday()]
}

func (d *desk) dayName(day int) string {
	switch ago := d.today - day; {
	case ago <= 0:
		return tr("今天", "Today")
	case ago == 1:
		return tr("昨天", "Yest.") // 欄位只有五格
	}
	if t := dateOf(day); t.Year() == dateOf(d.today).Year() {
		return t.Format("01/02")
	} else {
		return t.Format("2006")
	}
}

// bucket 是依時間分組的組名，一週從週一開始
func (d *desk) bucket(day int) string {
	monday := d.today - (d.today+3)%7
	switch t := dateOf(day); {
	case day >= d.today:
		return tr("今天", "Today")
	case day == d.today-1:
		return tr("昨天", "Yesterday")
	case day >= monday:
		return tr("這週", "This week")
	case day >= monday-7:
		return tr("上週", "Last week")
	case t.Year() == dateOf(d.today).Year():
		return t.Format(tr("1 月", "January"))
	default:
		return t.Format(tr("2006 年 1 月", "January 2006"))
	}
}

func (d *desk) setNow(t time.Time) {
	d.now = t
	d.refreshStatus()
	if day := dayOf(t); day != d.today {
		d.today = day
		d.regroup()
	}
}

func (d *desk) searching() bool { return strings.TrimSpace(d.query) != "" }

// listScope 是平常清單要列出哪些（照 view.json 記的）
func (d *desk) listScope() loadScope {
	switch {
	case !d.unnamed:
		return namedSessions
	case !d.auto:
		return manualSessions
	}
	return browseSessions
}

// scope 是目前要列出哪些。找東西時預設至少找全部手動開的，搜中切範圍只暫時生效
func (d *desk) scope() loadScope {
	if d.searching() {
		if d.findScoped {
			return d.findScope
		}
		return max(manualSessions, d.listScope())
	}
	return d.listScope()
}

// 讀取及搜尋可併行。平常只有一個畫面迴圈，少喚醒其他執行緒。
func (d *desk) useWorkers(busy bool) {
	if d.loadProcs <= 2 {
		return
	}
	n := 2
	if busy {
		n = d.loadProcs
	}
	if runtime.GOMAXPROCS(0) != n {
		runtime.GOMAXPROCS(n)
	}
}

// reload 重讀每家的紀錄；keep 是重讀後要停在哪一段，空的就留在原本那段
func (d *desk) reload(scope loadScope, keep string) {
	if scope != namedSessions {
		d.useWorkers(true)
	}
	var wg sync.WaitGroup
	if d.hub.index == nil {
		wg.Go(func() { d.hub.index = openReplyIndex(d.hub.home) })
	}
	wg.Go(d.talks.refresh)
	d.hub.load(scope, true)
	if d.mode.paged() && d.mode != atHelp && len(d.hub.ignored) != 0 && scope < browseSessions {
		d.hub.load(browseSessions, false) // 設定裡要列出忽略的，可能是平常不列的
	}
	wg.Wait()
	d.setNow(time.Now())
	d.gather(keep)
	d.lastReload, d.refreshPending = time.Now(), false
}

// expand 切換要列出哪些；範圍變大才需要多讀
func (d *desk) expand() {
	d.useWorkers(true)
	if scope := d.scope(); scope > d.hub.scope {
		d.hub.load(scope, false)
	}
	d.gather("")
}

func (d *desk) gather(keep string) {
	d.generation++
	d.ranked, d.layout = nil, nil
	d.listed = d.scope()
	d.inheritFolds()
	d.talks.prepare(d.hub.Sessions)
	old, at := make(map[string]*convo, len(d.convos)), 0
	for _, c := range d.convos {
		old[c.s.Key()] = c
	}
	if d.cur != nil {
		at = slices.Index(d.convos, d.cur)
		if keep == "" {
			keep = d.cur.s.Key()
		}
	}
	d.convos = make([]*convo, 0, len(d.hub.Sessions))
	for _, s := range d.hub.Sessions {
		name := d.hub.DisplayName(s)
		if name == "" && (d.listed == namedSessions || s.Auto && d.listed != browseSessions) || d.only != "" && s.Tool != d.only {
			continue
		}
		// reread 還要用舊的選取項目還原閱讀位置。其他同一段的物件可重用，清掉舊的排版和搜尋結果。
		prev := old[s.Key()]
		c := prev
		if c == nil || c == d.cur {
			c = &convo{}
		}
		if prev != nil {
			*c = convo{s: prev.s, title: prev.title, proj: prev.proj, reply: prev.reply}
		}
		if c.s.Title != s.Title {
			c.title = oneLine(clip(s.Title, 200))
		}
		if c.s.Cwd != s.Cwd || s.Cwd == "" || c.proj == "" {
			c.proj = tr("未指定目錄", "No folder")
			if s.Cwd != "" {
				c.proj = oneLine(filepath.Base(s.Cwd))
			}
		}
		c.s, c.name, c.named = s, cmp.Or(oneLine(name), c.title, tr("沒有名稱", "Untitled")), name != ""
		c.said, c.when = d.talks.said(s), s.Updated.Local()
		if n := len(c.said); n > 0 && !c.said[n-1].at.IsZero() {
			c.when = c.said[n-1].at
		}
		if s.Talk != nil {
			c.answer(s.Talk.reply)
		}
		d.convos = append(d.convos, c)
	}
	// 重讀到新的之前先用舊的。沒變的當場確認，不必交給後續批次再重新排版。
	if len(d.talks.replies) > 0 {
		parallel(len(d.convos), func(i int) {
			c := d.convos[i]
			if c.known {
				return
			}
			if old, ok := d.talks.replies[c.s.Key()]; ok && old.fresh(c.s.Path, c.lastSaid()) {
				c.answer(old.reply)
			}
		})
	}
	slices.SortStableFunc(d.convos, func(a, b *convo) int { return b.when.Compare(a.when) })
	d.cur, d.was, d.pending = nil, nil, nil
	clear(d.trail)
	for _, c := range d.convos {
		if c.s.Key() == keep {
			d.cur = c
		}
		if !c.known {
			d.pending = append(d.pending, c)
		}
	}
	if d.cur == nil && len(d.convos) > 0 {
		d.cur = d.convos[min(max(0, at), len(d.convos)-1)]
		if d.origin != "" && !d.searching() {
			for _, c := range d.convos {
				if c.s.Key() == d.origin {
					d.cur = c
					break
				}
			}
		}
	}
	if d.cur != nil {
		d.settle(d.cur)
	} else {
		d.focus = onList
	}
	switch note := d.hub.unreadNote(d.only); {
	case note == "":
		d.told = ""
	case note != d.told && len(d.convos) > 0: // 清單是空的就寫在清單上
		d.told, d.note, d.dirty = note, note, true
	}
	const visible = 64 // 看得到的這些讀完才畫，其餘在背景讀
	first := d.pending[:min(visible, len(d.pending))]
	d.pending = d.pending[len(first):]
	jobs, stored := d.jobs(first)
	d.answers(first, readReplies(jobs, stored))
	d.search(d.query)
}

func (c *convo) lastSaid() time.Time {
	if n := len(c.said); n > 0 {
		return c.said[n-1].at
	}
	return time.Time{}
}

// settle 不帶動畫地停在某一段
func (d *desk) settle(c *convo) {
	d.cur, d.tops, d.dirty = c, [3]offset{}, true
	d.shine()
}

// skyNow 是設定鎖定天空照現在的時間走，不照選中的那段
func (d *desk) skyNow() bool { return d.hub.conf.Sky == "now" }

// showingNow 是天空此刻正停在現在（設定鎖定或開場／手動切到現在）
func (d *desk) showingNow() bool { return d.skyNow() || d.atNow }

func (d *desk) skyTime() time.Time {
	if d.cur == nil || d.showingNow() {
		return d.now
	}
	return d.cur.when
}

// shine 讓太陽從近的那邊走到 skyTime
func (d *desk) shine() {
	h, v := d.sun.at(d.t)
	d.sun = sun{hour: h, v: v, from: d.t, to: h + wrapHour(hourOf(d.skyTime())-h+12) - 12, pull: 8.5}
}

// glide 讓太陽從 from 順著時間方向走到 to，跨日就經過一個夜晚
func (d *desk) glide(from, to time.Time) {
	if d.skyNow() {
		return
	}
	h, v := d.sun.at(d.t)
	goal := d.sun.to
	switch step := hourOf(to) - wrapHour(goal); {
	case dayOf(from) == dayOf(to):
		goal += step
	case to.Before(from):
		goal -= wrapHour(-step)
	default:
		goal += wrapHour(step)
	}
	for math.Abs(goal-h) > 24 { // 按住不放時最多只欠一天
		h += math.Copysign(24, goal-h)
	}
	d.sun = sun{hour: h, v: v, from: d.t, to: goal, pull: 8.5}
}

func (d *desk) leaveNow() {
	if d.atNow && !d.skyNow() && d.cur != nil {
		from := d.now
		d.atNow = false
		d.glide(from, d.cur.when)
		d.dirty = true
	}
}

func (d *desk) toggleSkyNow() {
	if d.skyNow() || d.cur == nil {
		return
	}
	from := d.skyTime()
	d.atNow = !d.atNow
	d.glide(from, d.skyTime())
	d.dirty = true
}

type repliesMsg struct {
	generation uint64
	convos     []*convo
	stored     []storedReply
}

func (d *desk) jobs(cs []*convo) (jobs []replyJob, stored []storedReply) {
	jobs, stored = make([]replyJob, len(cs)), make([]storedReply, len(cs))
	for i, c := range cs {
		jobs[i] = replyJob{d.hub.tool(c.s.Tool).(speaker), c.s.Path, c.lastSaid(), d.hub.askRule, d.hub.index}
	}
	return jobs, stored
}

// fetch 在背景一批一批讀其餘的回覆
func (d *desk) fetch() tea.Cmd {
	if len(d.pending) == 0 {
		return nil
	}
	batch := d.pending[:min(max(256, len(d.convos)/6), len(d.pending))]
	d.pending = d.pending[len(batch):]
	jobs, stored := d.jobs(batch)
	generation := d.generation
	return func() tea.Msg { return repliesMsg{generation, batch, readReplies(jobs, stored)} }
}

func (d *desk) answers(cs []*convo, stored []storedReply) {
	for i, c := range cs {
		d.talks.replies[c.s.Key()] = stored[i]
		c.answer(stored[i].reply)
	}
	d.refreshStatus()
	// 最後一批讀完就存，不把磁碟寫入留到終端機已經關閉之後。
	if len(d.pending) == 0 {
		d.pending = nil
		if d.hub.index != nil {
			d.hub.index.save()
		}
	}
}

// 回覆、日期和等待天數都會改變問號。頂欄合計和各處標記一起更新。
func (d *desk) refreshStatus() {
	d.plan, d.pages, d.counted, d.dirty = nil, pageCache{}, false, true
	clear(d.visible)
}

// askOf 是這段是不是還在等你回；超過設定的天數就不算
func (d *desk) askOf(c *convo) string {
	if c.reply.ask == "" {
		return ""
	}
	if days := d.hub.conf.Ask.days(); days > 0 && !d.now.IsZero() {
		at := c.reply.at
		if at.IsZero() {
			at = c.when
		}
		if !at.IsZero() && d.now.Sub(at) > time.Duration(days)*24*time.Hour {
			return ""
		}
	}
	return c.reply.ask
}

func (d *desk) peeking() bool {
	_, talk, past := d.widths()
	return talk > 0 && d.tops[onTalk].peek || past > 0 && d.tops[onPast].peek
}

func (c *convo) answer(r reply) {
	c.reply, c.known, c.spans = r, true, nil
}

// 搜尋對上的地方，越前面越可能是你要找的那段
const (
	hitName = iota
	hitPlace
	hitSaid
	hitReply
	noHit
)

func hitNames() []string {
	return []string{tr("名稱", "Name"), tr("專案、工具", "Project or tool"), tr("你說過的", "Your messages"), tr("它的回覆", "Replies")}
}

// search 找名稱、你說過的、它回的；每個詞都要有。對上的地方分組，組內新的在前
func (d *desk) search(query string) {
	d.searchIn(query, d.convos)
}

func (d *desk) searchIn(query string, candidates []*convo) {
	if !d.searching() && strings.TrimSpace(query) != "" && d.cur != nil {
		d.origin = d.cur.s.Key()
	}
	d.query, d.terms, d.hits, d.matches = query, searchTerms(query), nil, nil
	if !d.searching() {
		d.findScoped = false
	}
	if d.scope() != d.listed {
		d.expand() // 讀完會再呼叫一次 search
		return
	}
	for _, t := range d.terms {
		d.hits = append(d.hits, []rune(t.text))
	}
	if d.searching() {
		d.rank(candidates)
		d.rankResults()
	} else {
		d.found = d.convos
		d.chartFound, d.origin = false, ""
	}
	d.view = chartView{top: d.view.top}
	d.pages, d.tops = pageCache{}, [3]offset{}
	d.regroup()
	if len(d.found) == 0 {
		if !d.charting() {
			d.focus = onList
		}
	} else if !slices.Contains(d.found, d.cur) {
		d.choose(d.order()[0])
	}
}

// 先依命中欄位和三種優先順序算起點，填入時保留原本的時間順序。
func (d *desk) rankResults() {
	var offsets [noHit * 3]int
	for _, c := range d.convos {
		if c.rank < noHit {
			offsets[3*c.rank+c.tier()]++
		}
	}
	n := 0
	for i, k := range offsets {
		offsets[i], n = n, n+k
	}
	d.ranked = slices.Grow(d.ranked[:0], n)[:n]
	for _, c := range d.convos {
		if c.rank < noHit {
			idx := 3*c.rank + c.tier()
			d.ranked[offsets[idx]] = c
			offsets[idx]++
		}
	}
	d.found = d.ranked
}

func (d *desk) updateHits(batch []*convo) {
	for _, c := range batch {
		delete(d.matches, c)
	}
	if !d.rank(batch) {
		return
	}
	d.rankResults()
	d.regroup()
	if len(d.found) > 0 && !slices.Contains(d.found, d.cur) {
		d.view = chartView{top: d.view.top}
		d.choose(d.found[0])
	}
}

// hit 是對上的地方；好幾個詞對在不同地方時，算最後面的那個
func (c *convo) hit(terms []searchTerm) int {
	at := hitName
	for i := range terms {
		t := &terms[i]
		switch {
		case t.contains(c.name) || t.contains(c.s.Name) || !c.untitled() && t.contains(c.title):
		case t.contains(c.s.Tool) || t.contains(c.s.Cwd) || t.contains(c.s.ID):
			at = max(at, hitPlace)
		case slices.ContainsFunc(c.said, func(s said) bool { return t.contains(s.text) }) || t.contains(c.s.First) || t.contains(c.s.Title):
			at = max(at, hitSaid)
		case t.contains(c.reply.text):
			at = hitReply
		default:
			return noHit
		}
	}
	return at
}

// untitled 是工具沒取標題，拿第一句話當標題
func (c *convo) untitled() bool { return c.s.Title == c.s.First }

// match 是搜尋對上的那一句
type match struct {
	tag  int // 你說過的第幾句，-1 是它的回覆，0 是名稱、資料夾這些
	text string
}

// matched 找出該給你看的那一句：清單那一列看不到的詞，哪一句有最多個就是哪一句，一樣多就取新的
func (d *desk) matched(c *convo) match {
	if m, ok := d.matches[c]; ok {
		return m
	}
	best, most := match{}, 0
	terms := d.unseen(c)
	try := func(tag int, text string) {
		if most == len(terms) {
			return
		}
		n := 0
		for i := range terms {
			if terms[i].contains(text) {
				n++
			}
		}
		if n > most {
			best, most = match{tag, text}, n
		}
	}
	try(0, c.name)
	try(0, c.s.Name)
	if !c.untitled() {
		try(0, c.title)
	}
	try(0, c.s.Tool+"  "+shortPath(c.s.Cwd))
	for i := len(c.said) - 1; i >= 0; i-- {
		try(i+1, c.said[i].text)
	}
	if most < len(terms) {
		try(0, oneLine(c.s.First))
		try(0, oneLine(c.s.Title))
		for l := range strings.SplitSeq(c.reply.text, "\n") {
			if most == len(terms) {
				break
			}
			try(-1, l)
		}
	}
	try(0, c.s.ID)
	if d.matches == nil {
		d.matches = map[*convo]match{}
	}
	d.matches[c] = best
	return best
}

func (d *desk) regroup() {
	d.groups, d.plan, d.dirty = nil, nil, true
	d.ordered = d.found
	d.layoutKey = listLayout{}
	if d.searching() {
		names := hitNames()
		for rest := d.found; len(rest) > 0; {
			n := 1
			for n < len(rest) && rest[n].rank == rest[0].rank {
				n++
			}
			d.groups = append(d.groups, &group{name: names[rest[0].rank], convos: rest[:n:n]})
			rest = rest[n:]
		}
		return
	}
	at := map[string]*group{}
	var name, id string
	lastDay := 0
	for _, c := range d.found {
		if d.byProj {
			name, id = c.proj, cmp.Or(c.s.cwdKey, c.s.Cwd)
		} else if day := dayOf(c.when); day != lastDay || name == "" {
			name, lastDay = d.bucket(day), day
			id = name
		}
		g := at[id]
		if g == nil {
			key := "time " + name
			if d.byProj {
				key = "path " + id
			}
			g = &group{key: key, name: name, folded: d.folds[key]}
			at[id] = g
			d.groups = append(d.groups, g)
		}
		g.convos = append(g.convos, c)
	}
	if d.byProj {
		projectLabels(d.groups)
	}
	d.ordered = make([]*convo, 0, len(d.found))
	for _, g := range d.groups {
		d.ordered = append(d.ordered, g.convos...)
	}
}

func (d *desk) order() []*convo { return d.ordered }

func (d *desk) toggleFold(g *group) {
	g.folded = !g.folded
	if g.folded || d.byProj && len(d.legacyFolds) > 0 {
		d.folds[g.key] = g.folded
	} else {
		delete(d.folds, g.key)
	}
}

func (d *desk) fold(key string) {
	i := slices.IndexFunc(d.groups, func(g *group) bool { return g.key == key })
	if i < 0 {
		return
	}
	g := d.groups[i]
	d.toggleFold(g)
	d.layout = nil
	d.list.top = min(d.list.top, slices.IndexFunc(d.entries(), func(e entry) bool { return e.group == g })) // 從釘著的組名收起來，也看得到它
	d.dirty = true
	d.remember()
}

func (d *desk) foldGroups(key string) {
	changed := false
	for _, g := range d.groups {
		if key == "-" && g.folded || key == "+" && !g.folded {
			continue
		}
		d.toggleFold(g)
		changed = true
	}
	if changed {
		d.list, d.layout, d.dirty = listView{}, nil, true
		d.remember()
	}
}

// foldedHere 是選中那段所在、又收起來的那一組：選中的就是那個組名
func (d *desk) foldedHere() *group {
	for _, g := range d.groups {
		if g.folded && slices.Contains(g.convos, d.cur) {
			return g
		}
	}
	return nil
}

// steps 是 ↑↓ 會停的地方，收起來的組只停一次
func (d *desk) steps() []*convo {
	if !slices.ContainsFunc(d.groups, func(g *group) bool { return g.folded }) {
		return d.order()
	}
	out := make([]*convo, 0, len(d.found))
	for _, g := range d.groups {
		switch {
		case !g.folded:
			out = append(out, g.convos...)
		case slices.Contains(g.convos, d.cur):
			out = append(out, d.cur)
		default:
			out = append(out, g.convos[0])
		}
	}
	return out
}

func (d *desk) choose(c *convo) {
	if c == d.cur || c == nil {
		return
	}
	d.dirty = true
	if d.cur == nil {
		d.settle(c)
		return
	}
	from, to := d.cur.when, c.when
	skyFrom := d.skyTime()
	d.atNow = false
	d.glide(skyFrom, to)
	if d.dir = -1; to.Before(from) {
		d.dir = 1
	}
	for k, at := range d.trail {
		if d.t-at > .5 || k == c {
			delete(d.trail, k)
		}
	}
	d.trail[d.cur] = d.t
	// 按住方向鍵時內容即時跟著走，天空等選定才轉場，避免日夜來回閃動。
	if d.was != nil && d.t-d.movedAt < .24 {
		d.movedAt = d.t + .17
		if !d.skyNow() {
			d.sun.from, d.sun.v = d.movedAt, 0
		}
	} else {
		d.was, d.movedAt = d.cur, d.t
	}
	d.cur, d.tops = c, [3]offset{}
}

// turn 換到另一個畫面，從上往下重新亮起來
func (d *desk) turn(mode deskMode) {
	d.hadChart = d.chartShown()
	d.mode, d.turnedAt, d.scroll, d.dirty = mode, d.t, 0, true
}

// swap 做完 change，要是在作息圖和三欄之間換過，一樣重新亮起來
func (d *desk) swap(change func()) {
	before := d.chartShown()
	change()
	if d.dirty = true; d.chartShown() != before {
		d.hadChart, d.turnedAt = before, d.t
	}
}

// focusOn 換到某一欄。作息圖開著時，離開清單那欄就是把三欄叫出來，回去就是回作息圖
func (d *desk) focusOn(c column) {
	_, talk, past := d.widths()
	if c == onPast && past == 0 {
		c = onTalk
	}
	if c == d.focus || d.cur == nil || c != onList && !d.hasSelection() {
		return
	}
	d.tops[c].peek = false
	if c == onList {
		d.tops[onTalk].peek, d.tops[onPast].peek = false, false
	}
	d.swap(func() { d.focus = c })
	if talk == 0 { // 一次只放得下一欄，等於換了畫面
		d.turnedAt = d.t
	}
}

func (d *desk) relay() {
	d.pages, d.matches, d.dirty = pageCache{}, nil, true
}
