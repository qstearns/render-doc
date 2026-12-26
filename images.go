package main

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/glamour/v2"
	glamansi "charm.land/glamour/v2/ansi"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

const (
	// maxImageRows keeps a large image from pushing the text around it off
	// the screen. It is glow's default.
	maxImageRows = 20

	// queryTimeout bounds the wait for a terminal that never answers. Nearly
	// all answer within milliseconds; the slack is for slow ssh links, where
	// giving up early would leave the reply to be read as typed input.
	queryTimeout = time.Second

	// graphicsQuery asks whether the terminal speaks the kitty graphics
	// protocol, by offering it a 1x1 image that is never displayed, and then
	// for its device attributes. Every terminal answers the latter, which
	// marks the end of the reply, and it is also where sixel is reported.
	graphicsQuery = "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\" + ansi.RequestPrimaryDeviceAttributes
)

var (
	kittyReply = regexp.MustCompile(`\x1b_G(?:[^;\x1b]*,)?i=31(?:,[^;\x1b]*)?;OK`)
	attrsReply = regexp.MustCompile(`\x1b\[\?([0-9;]*)c`)
)

// terminalOptions turns on the glamour features that only make sense when a
// terminal is displaying the output: links that hide their URL behind the
// text, and inline images.
func terminalOptions(path string, links bool, images glamansi.ImageProtocol) glamour.TermRendererOption {
	var opts []glamour.TermRendererOption
	if links {
		opts = append(opts, glamour.WithHyperlinkMode(glamansi.HyperlinkModeInline))
	}
	if images != glamansi.ImageProtocolNone {
		opts = append(opts, glamour.WithImageProtocol(images), glamour.WithMaxImageSize(0, maxImageRows))
	}
	if len(opts) > 0 {
		opts = append(opts, glamour.WithBaseURL(baseURL(path)))
	}
	return glamour.WithOptions(opts...)
}

// baseURL is what relative links and image paths resolve against: the
// document's own directory, or the working directory for stdin.
func baseURL(path string) string {
	dir := "."
	if path != "-" {
		dir = filepath.Dir(path)
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	u := url.URL{Scheme: "file", Path: strings.TrimSuffix(filepath.ToSlash(dir), "/") + "/"}
	return u.String()
}

// supportsLinks reports whether to hide URLs behind their link text. There is
// no way to ask a terminal about OSC 8, so this only rules out those known to
// lack it, where a hidden URL would be out of reach.
func supportsLinks() bool {
	switch os.Getenv("TERM") {
	case "dumb", "linux":
		return false
	}
	return os.Getenv("TERM_PROGRAM") != "Apple_Terminal"
}

// mayHaveImages is a cheap check that saves querying the terminal for the
// many documents without any.
func mayHaveImages(md string) bool {
	return strings.Contains(md, "![") || strings.Contains(md, "<img")
}

// imageProtocol picks how to draw images. The viewer needs kitty's Unicode
// placeholders, which are text and so scroll with it; terminals known to
// speak the rest of the protocol but not that part get links instead.
func imageProtocol(viewer bool) glamansi.ImageProtocol {
	kitty, sixel := parseGraphicsReply(queryTerminal(graphicsQuery))
	switch {
	case viewer:
		// Placeholders carry the image's ID in their color.
		if !kitty || os.Getenv("NO_COLOR") != "" ||
			os.Getenv("TERM_PROGRAM") == "WezTerm" || os.Getenv("KONSOLE_VERSION") != "" {
			return glamansi.ImageProtocolNone
		}
		return glamansi.ImageProtocolKittyPlaceholders
	case kitty:
		return glamansi.ImageProtocolKitty
	case sixel:
		return glamansi.ImageProtocolSixel
	}
	return glamansi.ImageProtocolNone
}

func parseGraphicsReply(reply string) (kitty, sixel bool) {
	if m := attrsReply.FindStringSubmatch(reply); m != nil {
		sixel = slices.Contains(strings.Split(m[1], ";"), "4")
	}
	return kittyReply.MatchString(reply), sixel
}

// queryTerminal sends query, which must end by requesting the primary device
// attributes, and returns the reply. It goes through /dev/tty because stdin
// may be the document. The read is cancelable so that a terminal that doesn't
// answer can't leave a reader behind to swallow the viewer's first keypress.
func queryTerminal(query string) string {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return ""
	}
	defer tty.Close()
	r, err := cancelreader.NewReader(tty)
	if err != nil {
		return ""
	}
	defer r.Close()
	state, err := term.MakeRaw(int(tty.Fd()))
	if err != nil {
		return ""
	}
	defer term.Restore(int(tty.Fd()), state)

	if _, err := tty.WriteString(query); err != nil {
		return ""
	}
	defer time.AfterFunc(queryTimeout, func() { r.Cancel() }).Stop()

	var reply []byte
	buf := make([]byte, 256)
	for !attrsReply.Match(reply) {
		n, err := r.Read(buf)
		reply = append(reply, buf[:n]...)
		if err != nil {
			break
		}
	}
	return string(reply)
}
