package src

import (
	"math"
	"strings"
	"testing"
	"time"
)

// 頂欄改成現在的時間：換段時太陽不動，過一分鐘才走；點是今天說過的每一句
func TestSkyNow(t *testing.T) {
	d := fakeDesk(t, 40, 5)
	d.resize(181, 53)
	d.hub.conf.Sky = "now"
	d.shine()
	for range 5 {
		press(d, "down")
	}
	if d.t += 9; wrapHour(d.sun.to) != 15 || !strings.Contains(screen(d), "現在 15:00") {
		t.Errorf("太陽在 %v：\n%s", d.sun.to, screen(d)[:900])
	}
	if d.handle(minuteMsg{}); math.Abs(wrapHour(d.sun.to)-hourOf(time.Now())) > .02 {
		t.Errorf("過一分鐘，太陽在 %v", d.sun.to)
	}
	d.hub.conf.Sky = ""
	if d.shine(); math.Abs(wrapHour(d.sun.to)-hourOf(d.cur.when)) > .001 {
		t.Errorf("換回來，太陽在 %v，這段是 %v", wrapHour(d.sun.to), d.cur.when)
	}
}
