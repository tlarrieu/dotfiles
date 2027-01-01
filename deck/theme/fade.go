package theme

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

var SgrSeq = regexp.MustCompile(`\x1b\[([0-9;:]*)m`)

// fadeBy: how much of a color is left under a peek
const fadeBy = 0.4

// Fade: l (styled) faded into the background, all colors alike; no theme:
// its colors dropped, dimmed
func Fade(l string) string {
	if FadeBg == "" {
		return Dim.Render(ansi.Strip(l))
	}
	faded := func(c string) string {
		var r, g, b int
		fmt.Sscanf(Blend(c, FadeBg, fadeBy), "#%02x%02x%02x", &r, &g, &b)
		return fmt.Sprintf("%d;%d;%d", r, g, b)
	}
	text := "" // text with no color of its own: the foreground's, faded
	if c := FadeTones[-1]; c != "" {
		text = "38;2;" + faded(c)
	}
	tone := func(kind string, i int) (string, bool) {
		if c := FadeTones[i]; c != "" {
			return kind + ";2;" + faded(c), true
		}
		return "", false
	}
	out := SgrSeq.ReplaceAllStringFunc(l, func(seq string) string {
		params := strings.Split(SgrSeq.FindStringSubmatch(seq)[1], ";")
		var next []string
		take := func(layer string, c int, was ...string) {
			if t, ok := tone(layer, c); ok && c < 16 {
				was = []string{t}
			}
			next = append(next, was...)
		}
		for i := 0; i < len(params); i++ {
			n, err := strconv.Atoi(cmp.Or(params[i], "0"))
			switch {
			case err != nil:
				next = append(next, params[i])
			case n == 0 || n == 39:
				next = append(next, params[i])
				if text != "" {
					next = append(next, text)
				}
			case n >= 30 && n <= 37 || n >= 90 && n <= 97:
				take("38", (n%10)+n/90*8, params[i])
			case n >= 40 && n <= 47 || n >= 100 && n <= 107:
				take("48", (n%10)+n/100*8, params[i])
			case (n == 38 || n == 48) && i+2 < len(params) && params[i+1] == "5":
				c, _ := strconv.Atoi(params[i+2])
				take(params[i], c, params[i:i+3]...)
				i += 2
			case (n == 38 || n == 48) && i+4 < len(params) && params[i+1] == "2":
				r, _ := strconv.Atoi(params[i+2])
				g, _ := strconv.Atoi(params[i+3])
				b, _ := strconv.Atoi(params[i+4])
				next = append(next, params[i]+";2;"+faded(fmt.Sprintf("#%02x%02x%02x", r, g, b)))
				i += 4
			default:
				next = append(next, params[i])
			}
		}
		return "\x1b[" + strings.Join(next, ";") + "m"
	})
	if text != "" {
		out = "\x1b[" + text + "m" + out
	}
	return out + "\x1b[0m"
}
