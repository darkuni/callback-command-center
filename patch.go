package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Design is what the editor sends for one front screen.
type Design struct {
	Lines  float64 `json:"lines"`  // circuit line strength, 1 = stock
	Ghosts float64 `json:"ghosts"` // unlit segment strength, 1 = stock
	Color  string  `json:"color"`  // "" = follow the phone's own setting
	Image  string  `json:"image"`  // base64 PNG, "" = none
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// swap replaces old with new and insists old is there exactly once, so an
// unknown firmware is refused instead of half-edited.
func swap(src, old, new string) (string, error) {
	if n := strings.Count(src, old); n != 1 {
		return "", fmt.Errorf("this firmware's front screen code is different from the version this app knows (looked for %q, found %d). Nothing was changed", strings.TrimSpace(old), n)
	}
	return strings.Replace(src, old, new, 1), nil
}

func clamp(v float64) float64 { return max(0, min(1, v)) }

func shade(hex string, k float64) string {
	v, _ := strconv.ParseUint(hex[1:], 16, 32)
	f := func(s uint) int { return int(float64((v>>s)&255)*k + 0.5) }
	return fmt.Sprintf("#%02x%02x%02x", f(16), f(8), f(0))
}

func patchDisplay(src string, d Design) (string, error) {
	if d.Color != "" && !hexColor.MatchString(d.Color) {
		return "", fmt.Errorf("bad color %q", d.Color)
	}
	type edit struct{ old, new string }
	edits := []edit{{"        opacity: 0.85\n", fmt.Sprintf("        opacity: %.3f\n", 0.85*clamp(d.Lines))}}
	if d.Image != "" {
		m := "    // Circuit traces, corner rings"
		edits = append(edits, edit{m, "    Image { anchors.fill: parent; source: \"background.png\" }\n\n" + m})
	}
	if d.Color != "" {
		for _, c := range []struct {
			name string
			k    float64
		}{{"lit", 1}, {"unlit", .5}, {"trace", .7}, {"ring", .53}} {
			p := "    readonly property color " + c.name + "Color: "
			edits = append(edits, edit{p + "palette." + c.name + "\n", p + `"` + shade(d.Color, c.k) + "\"\n"})
		}
		edits = append(edits, edit{`rainbow: colorName.value === "rainbow"`, "rainbow: false"})
	}
	var err error
	for _, e := range edits {
		if src, err = swap(src, e.old, e.new); err != nil {
			return "", err
		}
	}
	return src, nil
}

var (
	linesRe  = regexp.MustCompile(`(?m)^ {8}opacity: ([0-9.]+)$`)
	ghostsRe = regexp.MustCompile(`(?m)^ {16}opacity: ([0-9.]+)$`)
	colorRe  = regexp.MustCompile(`litColor: "(#[0-9a-fA-F]{6})"`)
)

// readDesign works a design's settings back out of its files.
func readDesign(display, text, image string) (Design, error) {
	l, g := linesRe.FindStringSubmatch(display), ghostsRe.FindStringSubmatch(text)
	if l == nil || g == nil {
		return Design{}, fmt.Errorf("The phone's current screen was made in a way this editor cannot read.")
	}
	lv, _ := strconv.ParseFloat(l[1], 64)
	gv, _ := strconv.ParseFloat(g[1], 64)
	d := Design{Lines: clamp(lv / 0.85), Ghosts: clamp(gv / 0.9)}
	if c := colorRe.FindStringSubmatch(display); c != nil {
		d.Color = c[1]
	}
	if strings.Contains(display, `"background.png"`) {
		d.Image = image
	}
	return d, nil
}

func patchText(src string, d Design) (string, error) {
	return swap(src, "                opacity: 0.9\n", fmt.Sprintf("                opacity: %.3f\n", 0.9*clamp(d.Ghosts)))
}
