// Collect license texts for the requested build targets.
package main

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

func main() {
	modules := map[string]string{"Go " + runtime.Version(): runtime.GOROOT()}
	targets := os.Args[1:]
	if len(targets) == 0 {
		targets = []string{"darwin/arm64", "windows/amd64", "linux/amd64", "android/arm64", "ios/arm64"}
	}
	for _, target := range targets {
		platform, arch, _ := strings.Cut(target, "/")
		cmd := exec.Command("go", "list", "-mod=readonly", "-deps", "-f", "{{if .Module}}{{.Module.Path}}@{{.Module.Version}}|{{.Module.Dir}}{{end}}", ".")
		cmd.Env = append(os.Environ(), "GOOS="+platform, "GOARCH="+arch, "CGO_ENABLED=1")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			panic(err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			if name, dir, ok := strings.Cut(line, "|"); ok && name != "vela@" {
				modules[name] = dir
			}
		}
	}
	var buf bytes.Buffer
	for _, module := range slices.Sorted(maps.Keys(modules)) {
		fmt.Fprintf(&buf, "\n====== %s ======\n\n", module)
		dir := modules[module]
		files, e := os.ReadDir(dir)
		if e != nil {
			panic(e)
		}
		licensed := false
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			base, _, _ := strings.Cut(strings.ToUpper(f.Name()), ".")
			switch base {
			case "LICENSE", "LICENCE", "COPYING", "LICENSE-MIT", "LICENSE-APACHE":
				licensed = true
			case "NOTICE", "COPYRIGHT":
			default:
				continue
			}
			data, e := os.ReadFile(filepath.Join(dir, f.Name()))
			if e != nil {
				panic(e)
			}
			buf.Write(data)
			buf.WriteByte('\n')
		}
		if !licensed {
			panic("missing license for " + module)
		}
	}
	if e := os.WriteFile("build/THIRD_PARTY.txt", buf.Bytes(), 0644); e != nil {
		panic(e)
	}
	fmt.Println("Included license notices for", len(modules), "components")
}
