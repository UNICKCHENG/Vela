package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

// Conflict copies are named in the language Vela is shown in.
func TestConflictCopiesFollowLanguage(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	service, root, err := syncer.NewLocalTest()
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	a := newApp(service)
	a.testRoot = root
	a.chooseLanguage("ja")
	tt := ui.NewTester(a.view, 930, 620)
	defer tt.Close()
	local, cloud := filepath.Join(root, "Local"), filepath.Join(root, "Cloud", "Demo")
	id, err := service.Add(t.Context(), syncer.Spec{Cloud: "TestCloud", Remote: "Demo", Local: local, Direction: "both", Frequency: syncer.Manual}, "")
	if err != nil {
		t.Fatal(err)
	}
	sync := func(approval, want string) {
		t.Helper()
		if err := service.Start(id, "", approval); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(15 * time.Second); ; {
			if st := service.Statuses()[0]; st.State != "run" {
				if st.State != want {
					t.Fatalf("want %s, got %s %s", want, st.State, st.Message)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("timeout")
			}
			time.Sleep(20 * time.Millisecond)
			tt.Advance(100 * time.Millisecond)
		}
	}
	sync("", "review")
	sync(service.Plan(id).Digest, "ok")
	for _, tag := range []string{"ja", "en"} {
		a.chooseLanguage(tag)
		tt.Advance(100 * time.Millisecond)
		for dir, content := range map[string]string{local: "mine", cloud: "theirs"} {
			if err := os.WriteFile(filepath.Join(dir, "Hello.txt"), []byte(content+" "+tag), 0600); err != nil {
				t.Fatal(err)
			}
		}
		sync("", "ok")
		kept, _ := filepath.Glob(filepath.Join(local, "Hello ("+a.tr("conflictCopy")+" *).txt"))
		if len(kept) != 1 {
			t.Fatalf("%s: no copy named with %q", tag, a.tr("conflictCopy"))
		}
	}
}

// The review lists a conflict as keeping both versions, beside the other
// changes. It no longer stops the folder.
func TestReviewShowsKeepBoth(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := preview()
		a.chooseLanguage("en")
		st := a.tasks.Peek()[1]
		plan := syncer.Plan{Risk: true, Total: 2 << 20, Changes: []syncer.Change{
			{Path: "notes.txt", Action: "conflict", Size: 2 << 20, Copy: "notes (conflict 2026-12-14 093000).txt"},
			{Path: "drafts/a.txt", Action: "removeRemote", Size: 1 << 10},
			{Path: "drafts/b.txt", Action: "removeRemote", Size: 1 << 10},
			{Path: "drafts/c.txt", Action: "removeRemote", Size: 1 << 10},
		}}
		tt := ui.NewTester(func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(12), s.Background(bg)).Children(func() {
				a.reviewPlan(st, plan, func() {}, func() {})
			})
		}, 560, 480)
		tt.SetDark(dark)
		tt.Advance(100 * time.Millisecond)
		if !tt.HasExactText(a.tr("keepBoth")) || !tt.HasExactText(a.tr("risk")) || !tt.HasExactText(a.tr("confirm")) {
			t.Fatal(tt.Texts())
		}
		capture(t, "review-keep-both-"+map[bool]string{false: "light", true: "dark"}[dark], tt.Image)
		tt.Close()
	}
}
