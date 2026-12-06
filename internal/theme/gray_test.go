package theme

import (
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func isNeutral(c color.Color) bool {
	switch v := c.(type) {
	case nil:
		return true
	case lipgloss.RGBColor:
		return v.R == v.G && v.G == v.B
	case ansi.IndexedColor:
		r, g, b := XtermRGB(int(v))
		return r == g && g == b
	case ansi.BasicColor:
		return v == ansi.Black || v == ansi.White || v == ansi.BrightBlack || v == ansi.BrightWhite
	}
	return false
}

// In grayscale every style on every color tier draws in neutrals only,
// "look here" is bold, and truecolor keeps each color's luminance.
func TestGrayStylesAreNeutral(t *testing.T) {
	for _, tier := range []Tier{Color16, Color256, TrueColor} {
		for _, v := range Variants() {
			r := grayed(resolve(v.Name, v.Sel, v.Band, tier), v.Name, tier)
			if !isNeutral(r.fg) || !isNeutral(r.bg) {
				t.Fatalf("%s %+v: %#v on %#v", tier, v, r.fg, r.bg)
			}
			if MonoBold[v.Name] && !r.bold {
				t.Errorf("%s %s: look-here draws bold in gray", tier, v.Name)
			}
		}
	}
	for _, i := range []int{Blue, Sky, Navy2, G4, White, K} {
		g := grayOf(ansi.IndexedColor(i), TrueColor).(lipgloss.RGBColor)
		if d := math.Abs(lumOf(g.R, g.G, g.B) - Luminance(i)); d > 0.004 {
			t.Errorf("truecolor gray of %d is off by %.4f in luminance", i, d)
		}
	}
	// a gold comes out lighter than its luminance: never the gray of a
	// blue beside it
	for _, i := range []int{Gold, GoldBG, Ochre} {
		g := grayOf(ansi.IndexedColor(i), TrueColor).(lipgloss.RGBColor)
		if lumOf(g.R, g.G, g.B) <= Luminance(i)+0.05 {
			t.Errorf("gold %d is not lifted", i)
		}
	}
}

// Contrast is a function of luminance, so in gray every text style still
// clears its floor against every background it lands on (the 256-color
// ramp rounds: 0.25 of slack).
func TestGrayKeepsContrastFloors(t *testing.T) {
	for _, v := range Variants() {
		if strings.HasPrefix(v.Name, "fx.") {
			continue
		}
		s := spec(v.Name)
		bg := s.BG
		fg := s.FG
		if !s.Chip() {
			bg = K
			if v.Sel {
				bg = SelBG
			} else if v.Band {
				bg = BandBG
			}
			fg = StyleFG(v.Name, bg)
		}
		want := Contrast(fg, bg)
		if want < Floor(v.Name) {
			continue // the color theme's own exemption, if any
		}
		gf := int(grayOf(ansi.IndexedColor(fg), Color256).(ansi.IndexedColor))
		gb := int(grayOf(ansi.IndexedColor(bg), Color256).(ansi.IndexedColor))
		if got := Contrast(gf, gb); got < Floor(v.Name)-0.25 {
			t.Errorf("%+v: %.2f in gray (%.2f in color), floor %.1f", v, got, want, Floor(v.Name))
		}
	}
}

func TestSetGrayResetsTheCache(t *testing.T) {
	Setup(colorprofile.ANSI256, false)
	t.Cleanup(func() { SetGray(false); Setup(colorprofile.Ascii, false) })
	color := RenderRun("x", "sum.attn", 0, false, false)
	SetGray(true)
	gray := RenderRun("x", "sum.attn", 0, false, false)
	if color == gray || !strings.Contains(gray, "\x1b[1") {
		t.Errorf("gray renders anew, bold: %q vs %q", color, gray)
	}
	SetGray(false)
	if RenderRun("x", "sum.attn", 0, false, false) != color {
		t.Error("off again: the color run comes back")
	}
}

var sgrNums = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// GraySGR rewrites a scene's literal colors, 24-bit, 256 and ANSI, and
// keeps everything else.
func TestGraySGR(t *testing.T) {
	Setup(colorprofile.TrueColor, false)
	t.Cleanup(func() { Setup(colorprofile.Ascii, false) })
	in := "\x1b[1;38;2;255;0;0;48;5;33m"
	out := GraySGR(in)
	m := sgrNums.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("not an SGR: %q", out)
	}
	ps := strings.Split(m[1], ";")
	if ps[0] != "1" || ps[1] != "38" || ps[2] != "2" || ps[3] != ps[4] || ps[4] != ps[5] || ps[6] != "48" || ps[7] != "2" || ps[8] != ps[9] {
		t.Errorf("bold kept, both colors to equal-channel grays: %q", out)
	}
	r, _ := strconv.Atoi(ps[3])
	if d := math.Abs(lumOf(uint8(r), uint8(r), uint8(r)) - lumOf(255, 0, 0)); d > 0.004 {
		t.Errorf("red's gray keeps its luminance: off by %.4f", d)
	}
	Setup(colorprofile.ANSI256, false)
	graySGRCache.Clear()
	if out := GraySGR("\x1b[38;5;220m"); out != "\x1b[38;5;"+strconv.Itoa(GrayIndex(goldLift(Luminance(220))))+"m" {
		t.Errorf("256: %q", out)
	}
	for in, want := range map[string]string{"\x1b[34m": "\x1b[37m", "\x1b[93;44m": "\x1b[97;47m", "\x1b[31m": "\x1b[37m", "\x1b[0m": "\x1b[0m"} {
		graySGRCache.Clear()
		if got := GraySGR(in); got != want {
			t.Errorf("ANSI %q: %q, want %q", in, got, want)
		}
	}
}

// On 16 colors, every gray chip's text clears 4.5:1 on its background
// (xterm's default RGB for the ANSI slots; bold white read as bright).
func TestGray16ChipsReadable(t *testing.T) {
	rgbOf := func(c color.Color, bold bool) [3]uint8 {
		b := c.(ansi.BasicColor)
		if bold && b < 8 && b != ansi.Black {
			b += 8
		}
		v := ansi16[b]
		return v
	}
	for _, v := range Variants() {
		s := spec(v.Name)
		if !s.Chip() || v.Sel {
			continue
		}
		r := grayed(resolve(v.Name, false, false, Color16), v.Name, Color16)
		f, b := rgbOf(r.fg, r.bold), rgbOf(r.bg, false)
		lf, lb := lumOf(f[0], f[1], f[2]), lumOf(b[0], b[1], b[2])
		if ratio := (math.Max(lf, lb) + 0.05) / (math.Min(lf, lb) + 0.05); ratio < 4.5 {
			t.Errorf("%s: %.2f:1 (%v on %v)", v.Name, ratio, r.fg, r.bg)
		}
	}
}

// A gold chip and a blue chip never land on one gray: the passing and
// the failing chip read apart by lightness, not by their word alone.
func TestGrayChipsKeepGoldApartFromBlue(t *testing.T) {
	var golds, blues []float64
	for _, s := range Styles {
		if !s.Chip() {
			continue
		}
		g := grayOf(ansi.IndexedColor(s.BG), TrueColor).(lipgloss.RGBColor)
		l := lumOf(g.R, g.G, g.B)
		switch {
		case IsGold(s.BG):
			golds = append(golds, l)
		case IsBlue(s.BG):
			blues = append(blues, l)
		}
	}
	for _, gl := range golds {
		for _, bl := range blues {
			if math.Abs(gl-bl) < 0.08 {
				t.Errorf("a gold chip (%.2f) and a blue chip (%.2f) share a gray", gl, bl)
			}
		}
	}
}

// A channel or index out of range is no color: it resets to the default
// rather than wrapping into some other color.
func TestGraySGROutOfRange(t *testing.T) {
	Setup(colorprofile.TrueColor, false)
	t.Cleanup(func() { Setup(colorprofile.Ascii, false) })
	graySGRCache.Clear()
	for in, want := range map[string]string{
		"\x1b[38;2;300;0;0m": "\x1b[39m", "\x1b[48;2;0;-1;0m": "\x1b[49m", "\x1b[38;5;999m": "\x1b[39m", "\x1b[1;48;5;x;4m": "\x1b[1;49;4m",
	} {
		if got := GraySGR(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
