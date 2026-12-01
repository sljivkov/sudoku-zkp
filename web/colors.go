package web

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// colorNames match --c1 … --c9 in static/style.css.
var colorNames = []string{"red", "teal", "yellow", "purple", "blue", "pink", "green", "brown", "grey"}

// ColorName is the on-screen name of color c (1-based), e.g. 3 → "yellow".
func ColorName(c int) string {
	if c >= 1 && c <= len(colorNames) {
		return colorNames[c-1]
	}
	return fmt.Sprintf("color %d", c)
}

var (
	shareColor = regexp.MustCompile(`share color (\d+)`)
	anyColor   = regexp.MustCompile(`color (\d+)`)
)

// Explain turns a protocol rejection reason into page text: it drops the
// "proof rejected: " prefix (the page already says REJECTED) and names colors
// the way they look ("C4 and D4 are both yellow", not "share color 3").
// Colors outside the palette, e.g. a cheater's invalid color, keep their number.
func Explain(reason string) string {
	reason = strings.TrimPrefix(reason, "proof rejected: ")
	reason = shareColor.ReplaceAllStringFunc(reason, func(m string) string {
		if c, _ := strconv.Atoi(shareColor.FindStringSubmatch(m)[1]); c >= 1 && c <= len(colorNames) {
			return "are both " + colorNames[c-1]
		}
		return m
	})
	return anyColor.ReplaceAllStringFunc(reason, func(m string) string {
		if c, _ := strconv.Atoi(anyColor.FindStringSubmatch(m)[1]); c >= 1 && c <= len(colorNames) {
			return colorNames[c-1]
		}
		return m
	})
}

// Funcs are the template helpers shared by both pages.
var Funcs = map[string]any{"colorName": ColorName}
