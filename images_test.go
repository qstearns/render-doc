package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	glamansi "charm.land/glamour/v2/ansi"
	"charm.land/glamour/v2/styles"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestParseGraphicsReply(t *testing.T) {
	tests := []struct {
		name, reply  string
		kitty, sixel bool
	}{
		{"no answer", "", false, false},
		{"attributes only", "\x1b[?62;22c", false, false},
		{"sixel", "\x1b[?62;4;22c", false, true},
		{"attribute that merely contains a 4", "\x1b[?64;14c", false, false},
		{"kitty", "\x1b_Gi=31;OK\x1b\\\x1b[?62;22c", true, false},
		{"kitty error", "\x1b_Gi=31;ENOTSUPPORTED\x1b\\\x1b[?62c", false, false},
		{"both", "\x1b_Gi=31;OK\x1b\\\x1b[?62;4c", true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kitty, sixel := parseGraphicsReply(tt.reply)
			if kitty != tt.kitty || sixel != tt.sixel {
				t.Errorf("got kitty=%v sixel=%v, want %v %v", kitty, sixel, tt.kitty, tt.sixel)
			}
		})
	}
}

func TestLinksHideURLsAndResolveAgainstTheDocument(t *testing.T) {
	style := glamour.WithOptions(glamour.WithStandardStyle(styles.DarkStyle),
		terminalOptions("/docs/my notes/a.md", true, glamansi.ImageProtocolNone))
	out, _, err := renderMarkdown("[web](https://example.com/x) and [file](b.md)", style, 80)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{";https://example.com/x\x07", ";file:///docs/my%20notes/b.md\x07"} {
		if !strings.Contains(out, want) {
			t.Errorf("no link to %q in %q", want, out)
		}
	}
	if plain := (selection{cursor: cell{9, 0}, active: true}).text(strings.Split(out, "\n")); strings.Contains(plain, "example.com") {
		t.Errorf("URL is visible in %q", plain)
	}
}

func TestViewerImages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pic.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 60, 12))); err != nil {
		t.Fatal(err)
	}
	f.Close()

	style := glamour.WithOptions(glamour.WithStandardStyle(styles.DarkStyle),
		terminalOptions(filepath.Join(filepath.Dir(path), "doc.md"), true, glamansi.ImageProtocolKittyPlaceholders))
	m, err := newViewerModel("before\n\n![alt](pic.png)\n\nafter", style, 0, 80)
	if err != nil {
		t.Fatal(err)
	}
	if m.Init() == nil {
		t.Fatal("the image was never sent to the terminal")
	}
	if _, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 40}); cmd != nil {
		t.Error("image sent again though the width didn't change")
	}
	if _, cmd := m.Update(tea.WindowSizeMsg{Width: 40, Height: 40}); cmd == nil {
		t.Error("image not sent again at its new size")
	}

	before := m.View().Content
	if !strings.ContainsRune(before, kitty.Placeholder) {
		t.Fatal("no image in the view")
	}
	m.selection = selection{cursor: cell{len(m.lines) - 1, 39}, active: true}
	// Everything from an image row's color to its last cell has to survive.
	for i, row := range strings.Split(m.View().Content, "\n") {
		if strings.ContainsRune(row, kitty.Placeholder) && row != strings.Split(before, "\n")[i] {
			t.Errorf("selecting restyled image row %d", i)
		}
	}
	text := m.selection.text(m.lines)
	if strings.ContainsRune(text, kitty.Placeholder) || strings.ContainsRune(text, kitty.Diacritic(0)) {
		t.Errorf("image characters in copied text %q", text)
	}
	if !strings.Contains(text, "before") || !strings.Contains(text, "after") {
		t.Errorf("copied text lost the words around the image: %q", text)
	}
}
