package app

import (
	"runtime"
	"runtime/debug"
	"strings"

	"vela/internal/engine"
)

// `make app` and `make windows` set this from scripts/version.sh. A plain go run has no release version.
var appVersion = "dev"
var systemName = runtime.GOOS

type buildDetails struct {
	version, revision, system, mygo string
	modified                        bool
}

func currentBuild() buildDetails {
	meta, _ := debug.ReadBuildInfo()
	return describeBuild(appVersion, meta)
}

func describeBuild(version string, meta *debug.BuildInfo) buildDetails {
	info := buildDetails{version: version, system: systemName + " · " + runtime.GOARCH}
	if version != "dev" {
		info.version = "v" + version
	}
	if meta == nil {
		return info
	}
	for _, setting := range meta.Settings {
		switch setting.Key {
		case "vcs.revision":
			info.revision = setting.Value
		case "vcs.modified":
			info.modified = setting.Value == "true"
		}
	}
	for _, dep := range meta.Deps {
		if dep.Path == "github.com/egoist/mygo" {
			info.mygo = dep.Version
			break
		}
	}
	return info
}

func (b buildDetails) label() string {
	label := b.version
	if b.revision != "" {
		label += " · " + b.revision[:min(8, len(b.revision))]
	}
	if b.modified {
		label += "-dirty"
	}
	return label
}

// Only include version metadata. Never copy arbitrary build settings or runtime paths.
func (b buildDetails) report() string {
	lines := []string{"Vela " + b.label(), b.system, "rclone " + engine.Version}
	if b.mygo != "" {
		lines = append(lines, "MyGo "+b.mygo)
	}
	lines = append(lines, "Go "+strings.TrimPrefix(runtime.Version(), "go"))
	return strings.Join(lines, "\n")
}
