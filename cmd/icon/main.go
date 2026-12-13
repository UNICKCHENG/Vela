// Command icon renders the app icon at each of the sizes read by iconutil.
package main

import (
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	data, err := os.ReadFile("internal/app/assets/vela.svg")
	if err != nil {
		log.Fatal(err)
	}
	icon := ui.MustParseSVG(data)
	for _, n := range []int{16, 32, 128, 256, 512} {
		for _, scale := range []int{1, 2} {
			file := fmt.Sprintf("icon_%dx%d%s.png", n, n, []string{"", "", "@2x"}[scale])
			img := ui.Render(func() {
				ui.Current().Root().Style(s.Background(s.Transparent))
				ui.Column().Style(s.Width(1024), s.Height(1024), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Box().Style(s.Width(838), s.Height(838), s.Radius(192), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Hex("#eff7ff"))).Children(func() {
						ui.Image(icon).Style(s.Width(620), s.Height(620))
					})
				})
			}, 1024, 1024, float32(n*scale)/1024)
			f, err := os.Create(filepath.Join(os.Args[1], file))
			if err != nil {
				log.Fatal(err)
			}
			if err = png.Encode(f, img); err != nil {
				log.Fatal(err)
			}
			if err = f.Close(); err != nil {
				log.Fatal(err)
			}
		}
	}
}
