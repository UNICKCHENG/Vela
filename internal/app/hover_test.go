package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Moving between the label and the padding of one language should produce
// the same frame, including after a fast move from its neighbor.
func TestLanguageHover(t *testing.T) {
	for _, screen := range []string{"settings", "welcome"} {
		t.Run(screen, func(t *testing.T) {
			a := newApp(nil)
			view := a.languageSetting
			var w, h float32 = 486, 44
			if screen == "welcome" {
				a.lang.Set("")
				w, h = 930, 620
				view = func() {
					a.setupPanel(ui.NewSignal(""), ui.NewSignal(true), true, func() {})
				}
			}
			initial := a.lang.Peek()
			tt := ui.NewTester(view, w, h)
			defer tt.Close()
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.Advance(350 * time.Millisecond)
				for _, label := range languageNames {
					r, ok := tt.Find(label)
					if !ok {
						t.Fatal(label)
					}
					p := r.Center()
					p.X = r.X + 6
					tt.MoveTo(p)
					hover := tt.Image()
					tt.MoveTo(r.Center())
					if !slices.Equal(hover.Pix, tt.Image().Pix) {
						t.Fatalf("%s changed while crossing its label (dark=%v)", label, dark)
					}
					p.X = r.X + r.W - 6
					tt.MoveTo(p)
					tt.Advance(300 * time.Millisecond)
					if !slices.Equal(hover.Pix, tt.Image().Pix) || a.lang.Peek() != initial {
						t.Fatalf("%s hover did not stay stable (dark=%v)", label, dark)
					}
				}
			}
			if screen == "settings" {
				if err := tt.Click("繁體中文"); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyRight)
				tt.Advance(300 * time.Millisecond)
				if a.lang.Peek() != "ja" {
					t.Fatal("keyboard selection did not follow click", a.lang.Peek())
				}
			}
		})
	}
}
