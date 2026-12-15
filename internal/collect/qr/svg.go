package qr

import (
	"fmt"
	"strings"
)

// QuietZone is the light border the standard requires around a symbol, in
// modules. A code printed or shown without it is read unreliably, so it is not
// an option here.
const QuietZone = 4

// SVG draws the symbol as a plain SVG document, sized in module units with the
// viewBox doing the scaling, so it is crisp at whatever size it is shown.
//
// The dark modules go out as one path rather than thousands of rectangles,
// which keeps a version 10 code to a few kilobytes. Colour is set with the
// fill presentation attribute and not with a style attribute, so the page's
// content security policy can forbid inline styles and still show the code.
func (c *Code) SVG(label string) string {
	span := c.Size + 2*QuietZone
	var path strings.Builder
	for row := 0; row < c.Size; row++ {
		for col := 0; col < c.Size; col++ {
			if c.Modules[row][col] {
				fmt.Fprintf(&path, "M%d %dh1v1h-1z", col+QuietZone, row+QuietZone)
			}
		}
	}

	var out strings.Builder
	out.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	fmt.Fprintf(&out, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" shape-rendering="crispEdges" role="img" aria-label="%s">`,
		span, span, span*8, span*8, escapeXML(label))
	fmt.Fprintf(&out, `<title>%s</title>`, escapeXML(label))
	fmt.Fprintf(&out, `<rect width="%d" height="%d" fill="#ffffff"/>`, span, span)
	fmt.Fprintf(&out, `<path fill="#000000" d="%s"/>`, path.String())
	out.WriteString(`</svg>`)
	return out.String()
}

// Text draws the symbol as two characters per module, which is how the tests
// compare a symbol against an independently produced fixture and how a
// terminal can show one.
func (c *Code) Text() string {
	var out strings.Builder
	for _, row := range c.Modules {
		for _, module := range row {
			if module {
				out.WriteString("##")
			} else {
				out.WriteString("..")
			}
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// Rows renders the symbol one line per row as '1' and '0', the compact form the
// golden fixtures are stored in.
func (c *Code) Rows() []string {
	out := make([]string, 0, c.Size)
	for _, row := range c.Modules {
		var line strings.Builder
		for _, module := range row {
			if module {
				line.WriteByte('1')
			} else {
				line.WriteByte('0')
			}
		}
		out = append(out, line.String())
	}
	return out
}

func escapeXML(text string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return replacer.Replace(text)
}
