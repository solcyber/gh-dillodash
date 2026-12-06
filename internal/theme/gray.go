package theme

import (
	"image/color"
	"math"
	"strconv"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Grayscale (subdued mode): every color the theme or a scene draws is
// replaced by the gray of the same WCAG relative luminance, and a gold
// by a lighter one (goldLift). Contrast is a function of luminance alone,
// so every pair keeps its ratio (to the palette's rounding on the
// 256-color tier) or, where gold sits on black or black on gold, gains,
// and the contrast floors hold. The "look here" styles (MonoBold) draw
// bold too, as in mono. Mono stays mono.

var gray bool // guarded by mu

// SetGray turns grayscale on or off and resets the style caches.
func SetGray(on bool) {
	mu.Lock()
	gray = on
	cache = map[cacheKey]lipgloss.Style{}
	mu.Unlock()
	runMu.Lock()
	runCache = map[runKey]runWrap{}
	runMu.Unlock()
	graySGRCache.Clear()
}

// Gray reports whether grayscale is on.
func Gray() bool {
	mu.RLock()
	defer mu.RUnlock()
	return gray
}

// lumOf is the WCAG relative luminance of an sRGB triple.
func lumOf(r, g, b uint8) float64 {
	lin := func(c uint8) float64 {
		f := float64(c) / 255.0
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(r) + 0.7152*lin(g) + 0.0722*lin(b)
}

// grayLevel is the sRGB level v whose gray (v, v, v) has luminance l.
func grayLevel(l float64) uint8 {
	l = math.Max(0, math.Min(1, l))
	var f float64
	if l <= 0.03928/12.92 {
		f = l * 12.92
	} else {
		f = 1.055*math.Pow(l, 1/2.4) - 0.055
	}
	return uint8(math.Round(math.Max(0, math.Min(1, f)) * 255))
}

// grays are the 256-color palette's neutral entries: black, the ramp and
// white (the cube's other grays repeat these closely).
var grays = func() []int {
	out := []int{K}
	for i := 232; i <= 255; i++ {
		out = append(out, i)
	}
	return append(out, White)
}()

// GrayIndex is the neutral palette entry nearest in luminance to l.
func GrayIndex(l float64) int {
	best, bd := K, math.Inf(1)
	for _, i := range grays {
		if d := math.Abs(Luminance(i) - l); d < bd {
			best, bd = i, d
		}
	}
	return best
}

// grayOf is c as the gray of its luminance on tier: exact RGB on
// truecolor, the nearest neutral index on 256, and on 16 colors black,
// dark gray, light gray or white (blue reads as dark gray, so a blue chip
// keeps a background; yellow as white, so a gold chip outshines a gray
// one).
func grayOf(c color.Color, tier Tier) color.Color {
	switch v := c.(type) {
	case nil:
		return nil
	case ansi.BasicColor:
		switch v {
		case ansi.Blue, ansi.BrightBlue:
			// light gray: the dark-gray slot differs too much between
			// terminal themes to carry chip text either way
			return ansi.White
		case ansi.Yellow, ansi.BrightYellow:
			return ansi.BrightWhite
		case ansi.Red, ansi.Green, ansi.Magenta, ansi.Cyan:
			return ansi.White
		case ansi.BrightRed, ansi.BrightGreen, ansi.BrightMagenta, ansi.BrightCyan:
			return ansi.BrightWhite
		}
		return v
	case ansi.IndexedColor:
		l := Luminance(int(v))
		if IsGold(int(v)) {
			l = goldLift(l)
		}
		if tier == TrueColor {
			g := grayLevel(l)
			return lipgloss.RGBColor{R: g, G: g, B: g}
		}
		return lipgloss.ANSIColor(GrayIndex(l))
	}
	r, g, b, _ := c.RGBA()
	r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(b>>8)
	l := lumOf(r8, g8, b8)
	if yellowish(r8, g8, b8) {
		l = goldLift(l)
	}
	if tier == TrueColor {
		v := grayLevel(l)
		return lipgloss.RGBColor{R: v, G: v, B: v}
	}
	return lipgloss.ANSIColor(GrayIndex(l))
}

// goldLift raises a gold's gray toward white: the theme's golds and its
// pale blues share a lightness, so mapped plainly a failing chip and a
// passing one came out the same gray. Gold is always the lighter, and
// lighter only raises its contrast against the black that sits on or
// under it.
func goldLift(l float64) float64 { return 0.8 + 0.2*l }

// yellowish reports a color of the gold family (red and green well over
// blue), in a scene's raw colors or the theme's own.
func yellowish(r, g, b uint8) bool {
	return int(r) > int(b)+60 && int(g) > int(b)+40
}

// grayed is a resolved style in grayscale, with "look here" in bold.
func grayed(r resolved, name string, tier Tier) resolved {
	if tier == Mono {
		return r
	}
	r.fg, r.bg = grayOf(r.fg, tier), grayOf(r.bg, tier)
	if tier == Color16 && (r.bg == ansi.White || r.bg == ansi.BrightWhite) && (r.fg == ansi.White || r.fg == ansi.BrightWhite) {
		// a blue chip's white text on its light-gray stand-in: black
		r.fg, r.bold = ansi.Black, MonoBold[name]
	}
	if MonoBold[name] || MonoBold[strings.TrimPrefix(name, "cap:")] {
		r.bold = true
	}
	return r
}

var graySGRCache sync.Map // string -> string

// GraySGR rewrites a literal SGR prefix (a scene's exact colors: 24-bit,
// 256-color or ANSI) into the grays of the same luminance, for the
// current tier. Anything that is not a color passes through.
func GraySGR(sgr string) string {
	if v, ok := graySGRCache.Load(sgr); ok {
		return v.(string)
	}
	tier := Current()
	var b strings.Builder
	rest := sgr
	for {
		i := strings.Index(rest, "\x1b[")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		j := strings.IndexByte(rest[i+2:], 'm')
		if j < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		b.WriteString("\x1b[")
		b.WriteString(graySGRParams(rest[i+2:i+2+j], tier))
		b.WriteByte('m')
		rest = rest[i+2+j+1:]
	}
	out := b.String()
	graySGRCache.Store(sgr, out)
	return out
}

// defaultColor is the SGR code that puts a foreground (38) or background
// (48) back to the terminal's own.
var defaultColor = map[int]string{38: "39", 48: "49"}

// graySGRParams rewrites one SGR parameter list.
func graySGRParams(p string, tier Tier) string {
	ps := strings.Split(p, ";")
	var out []string
	num := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			return -1
		}
		return n
	}
	// u8 reads a color channel or a palette index: 0..255, or not a color
	u8 := func(s string) (uint8, bool) {
		n, err := strconv.ParseUint(s, 10, 8)
		return uint8(n), err == nil
	}
	emit := func(lead int, c color.Color) {
		g := grayOf(c, tier)
		switch v := g.(type) {
		case lipgloss.RGBColor:
			out = append(out, strconv.Itoa(lead), "2", strconv.Itoa(int(v.R)), strconv.Itoa(int(v.G)), strconv.Itoa(int(v.B)))
		case ansi.IndexedColor:
			out = append(out, strconv.Itoa(lead), "5", strconv.Itoa(int(v)))
		}
	}
	for i := 0; i < len(ps); i++ {
		n := num(ps[i])
		switch {
		case (n == 38 || n == 48) && i+4 < len(ps) && ps[i+1] == "2":
			r, okR := u8(ps[i+2])
			g, okG := u8(ps[i+3])
			bl, okB := u8(ps[i+4])
			if okR && okG && okB {
				emit(n, lipgloss.RGBColor{R: r, G: g, B: bl})
			} else { // out of range: no color a terminal would draw
				out = append(out, defaultColor[n])
			}
			i += 4
		case (n == 38 || n == 48) && i+2 < len(ps) && ps[i+1] == "5":
			idx, ok := u8(ps[i+2])
			switch {
			case !ok:
				out = append(out, defaultColor[n])
			case idx < 16:
				c := grayOf(ansi.BasicColor(idx), tier).(ansi.BasicColor)
				out = append(out, strconv.Itoa(n), "5", strconv.Itoa(int(c)))
			default:
				emit(n, ansi.IndexedColor(idx))
			}
			i += 2
		case n >= 30 && n <= 37, n >= 40 && n <= 47:
			base := n / 10 * 10
			c := grayOf(ansi.BasicColor(n-base), tier).(ansi.BasicColor)
			out = append(out, strconv.Itoa(basicCode(base, c)))
		case n >= 90 && n <= 97, n >= 100 && n <= 107:
			base := 40
			if n < 100 {
				base = 30
			}
			c := grayOf(ansi.BasicColor(n-base-60+8), tier).(ansi.BasicColor)
			out = append(out, strconv.Itoa(basicCode(base, c)))
		default:
			out = append(out, ps[i])
		}
	}
	return strings.Join(out, ";")
}

// basicCode is the SGR code of a 16-color c as a foreground (base 30)
// or background (base 40).
func basicCode(base int, c ansi.BasicColor) int {
	if c >= 8 {
		return base + 60 + int(c) - 8
	}
	return base + int(c)
}
