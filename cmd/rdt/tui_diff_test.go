package main

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestDiffView(t *testing.T) {
	lines := []struct {
		text  string
		color tcell.Color
	}{
		{"--- a/[blue].yaml", tcell.ColorAqua},
		{"+++ b/[blue].yaml", tcell.ColorAqua},
		{},
		{"@@ -1,3 +1,2 @@", tcell.ColorYellow},
		{" [red] context", tview.Styles.PrimaryTextColor},
		{"-[redacted]", tcell.ColorRed},
		{"--- removed content", tcell.ColorRed},
		{`+++ added [red][-]["region"][blue[] [:::https://example.com/a[b]]`, tcell.ColorLime},
		{`\ No newline at end of file`, tview.Styles.PrimaryTextColor},
		{"--- /dev/null", tcell.ColorAqua},
		{"+++ b/config.yaml", tcell.ColorAqua},
		{},
		{"@@ -0,0 +1,1 @@", tcell.ColorYellow},
		{"+last line", tcell.ColorLime},
	}
	var diff strings.Builder
	for _, line := range lines {
		diff.WriteString(line.text)
		diff.WriteByte('\n')
	}
	view := newDiffView(diff.String())
	if got := view.GetText(true); got != diff.String() {
		t.Fatalf("preview text = %q, want %q", got, diff.String())
	}

	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(screen.Fini)
	const width = 100
	screen.SetSize(width, len(lines))
	view.SetRect(0, 0, width, len(lines))
	view.Draw(screen)
	for y, line := range lines {
		for x, want := range line.text {
			got, style, _ := screen.Get(x, y)
			color, _, _ := style.Decompose()
			if got != string(want) || color != line.color {
				t.Fatalf("cell (%d, %d) = %q (%v), want %q (%v)", x, y, got, color, want, line.color)
			}
		}
	}

	view.SetRect(0, 0, width, 3)
	view.InputHandler()(tcell.NewEventKey(tcell.KeyEnd, 0, tcell.ModNone), nil)
	view.Draw(screen)
	got, style, _ := screen.Get(0, 1)
	color, _, _ := style.Decompose()
	if got != "+" || color != tcell.ColorLime {
		t.Fatalf("expected the styled last line after scrolling, got %q (%v)", got, color)
	}
}
