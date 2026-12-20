package replay

import (
	"fmt"
	"math"
	"strings"
)

// Boot output is not part of the timed four-prompt total.
func (p *report) hardware() {
	for i, dir := range []string{"ten", "hundred", "merged"} {
		name := []string{"10M", "100M", "45M"}[i]
		var tokens, chars, us, n, checks int
		for _, line := range strings.Split(string(read("ja/"+dir+"/hardware.log")), "\n") {
			if strings.HasPrefix(line, "Total ") {
				var a, b float64
				_, e := fmt.Sscanf(line, "Total %f tok/s, %f chars/s", &a, &b)
				check(e)
				require(n == 5 && us > 0, "%s: unexpected timing count", name)
				for j, v := range []int{tokens, chars} {
					rate := float64(v) * 1e6 / float64(us)
					require(math.Abs(rate-[]float64{a, b}[j]) < .0051, "%s: invalid rate", name)
					p.value("hardware", []string{"トークン/秒", "文字/秒"}[j], "4件合計", name, "", rate, rescored)
				}
				checks++
			} else if strings.Contains(line, " tokens, ") {
				var t, c, u int
				_, e := fmt.Sscanf(line, "%d tokens, %d chars, %d us,", &t, &c, &u)
				check(e)
				require(t > 0 && c >= t && u > 0 && n < 5, "invalid timing %s", line)
				if n > 0 {
					tokens += t
					chars += c
					us += u
				}
				label := []string{"起動時", "黒猫", "宇宙飛行士", "ロボット", "北海道"}[n]
				p.value("hardware", "トークン/秒", label, name, "", float64(t)*1e6/float64(u), rescored)
				p.value("hardware", "文字/秒", label, name, "", float64(c)*1e6/float64(u), rescored)
				n++
			}
		}
		require(checks == 1, "missing hardware total for %s", name)
	}
}
