package server

import (
	"fmt"
	"net/url"
	"strings"

	"rsc.io/qr"
)

// remoteLink is the address a phone opens from the QR code: the remote URL
// with the PIN in it, so nothing has to be typed.
func remoteLink(base, pin string) string {
	return strings.TrimRight(base, "/") + "/?pin=" + url.QueryEscape(pin)
}

// qrSVG draws text as a QR code in SVG, made here so it works with no internet.
func qrSVG(text string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 4 // white border the phone camera needs
	n := c.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, n, n)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}
