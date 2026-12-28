// Package buildinfo reports which Conduit build is running.
package buildinfo

import (
	"runtime/debug"
	"strings"
)

const developmentVersion = "0.0.0-dev"

// version is set by release builds with
// -ldflags "-X github.com/MartinAndreev/conduit/internal/buildinfo.version=X.Y.Z".
var version string

// Version returns the release version without a leading "v", or a development
// version with the source commit when the build is not a release.
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return developmentVersion
	}
	return fromSettings(info.Settings)
}

// IsDevelopment reports whether this build is not a release.
func IsDevelopment() bool { return strings.HasPrefix(Version(), developmentVersion) }

func fromSettings(settings []debug.BuildSetting) string {
	var revision, dirty string
	for _, setting := range settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value[:min(len(setting.Value), 7)]
		case "vcs.modified":
			if setting.Value == "true" {
				dirty = ".dirty"
			}
		}
	}
	if revision == "" {
		return developmentVersion
	}
	return developmentVersion + "+" + revision + dirty
}
