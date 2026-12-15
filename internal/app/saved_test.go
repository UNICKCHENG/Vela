package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"vela/internal/syncer"
)

// savedTask is a task file as Vela saved it before 2026-12, with Chinese
// schedule, status and history. The verbs fill the history, name, local
// and cloud folders, schedule, ID, state and message.
const savedTask = `{"History":%s,"Name":%q,"Local":%q,"Cloud":"Amazon S3","Remote":%q,"Direction":"both","Frequency":%q,` +
	`"ID":%q,"State":%q,"Message":%q,"Updated":1765000300,"Marker":{"Version":1,"ID":"","Mode":""},"LocalID":"","Base":null}`

// The folders, history and details of tasks saved before 2026-12 read in
// the app's language.
func TestSavedTextTranslated(t *testing.T) {
	for _, lang := range languages {
		t.Run(lang, func(t *testing.T) {
			home := t.TempDir()
			config := filepath.Join(home, "accounts.conf")
			write := func(name, text string) {
				t.Helper()
				if err := os.WriteFile(name, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(config, "[Amazon S3]\ntype = s3\nprovider = AWS\nregion = us-east-1\naccess_key_id = demo\nsecret_access_key = demo\n")
			state := filepath.Join(home, "state")
			for _, dir := range []string{state, filepath.Join(home, "Photos"), filepath.Join(home, "Notes")} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			const failed, paused = "0123456789abcdef0123456789abcdef", "fedcba9876543210fedcba9876543210"
			history := `[{"At":1765000300,"Name":"Photos","Message":"已校验 3 项变更"},{"At":1765000200,"Name":"Photos","Message":"云端目录不存在"},{"At":1765000100,"Name":"Photos","Message":"open /Users/me/Photos: no space left on device"}]`
			write(filepath.Join(state, failed+".json"), fmt.Sprintf(savedTask, history, "Photos", filepath.Join(home, "Photos"), "vela-demo/Photos", "手动", failed, "error", "本地目录已替换或无法访问"))
			write(filepath.Join(state, paused+".json"), fmt.Sprintf(savedTask, "[]", "Notes", filepath.Join(home, "Notes"), "vela-demo/Notes", "每小时", paused, "pause", "已暂停"))
			service, err := syncer.New(config, state)
			if err != nil {
				t.Fatal(err)
			}
			a := newApp(service)
			a.chooseLanguage(lang)
			tt := ui.NewTester(a.view, 930, 620)
			defer func() {
				tt.Close()
				a.jobs.Wait()
				service.Close()
			}()
			show := func(want ...string) {
				t.Helper()
				for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(15 * time.Millisecond) {
					tt.Advance(100 * time.Millisecond)
					missing := ""
					for _, text := range want {
						if !tt.HasExactText(text) {
							missing = text
						}
					}
					if missing == "" {
						break
					}
					if time.Now().After(deadline) {
						t.Fatalf("missing %q in %q", missing, tt.Texts())
					}
				}
				for _, saved := range []string{"已校验 3 项变更", "云端目录不存在", "本地目录已替换或无法访问", "手动", "每小时", "已暂停"} {
					if lang != "zh-Hans" && tt.HasText(saved) {
						t.Fatalf("shows %q untranslated in %q", saved, tt.Texts())
					}
				}
			}
			show("Photos", a.tr("failed"), "Notes", a.tr("paused"))
			capture(t, "saved-overview-"+lang, tt.Image)

			a.navigate("history")
			show(a.msg("verifiedChanges", map[string]any{"count": 3}), a.tr("missingRemote"), a.tr("rcloneError"))
			capture(t, "saved-history-"+lang, tt.Image)

			a.dialog.Set("detail:" + failed)
			show(a.tr("replaced"), a.tr("manual"))
			capture(t, "saved-detail-"+lang, tt.Image)
			a.dialog.Set("detail:" + paused)
			show(a.tr("paused"), a.tr("hourly"))
		})
	}
}
