package client

import (
	"errors"
	"regexp"
	"strings"
)

// Version is the parsed "show version" output. In a stack the output
// repeats per unit; the values here are those of the first unit that
// reports them, which is the active controller's chassis in the usual
// case of identical members.
type Version struct {
	// Version is the software release, "08.0.95rT211".
	Version string
	// ImageLabel is the image the release was built from, "SPS08095r".
	ImageLabel string
	// BuildDate is when the image was compiled, "Jan 16 2025 at 22:42:45".
	BuildDate string
	// BootCode is the boot code version, "10.1.27T225".
	BootCode string
	// Model is the chassis, "ICX7150-C12-POE".
	Model string
	// Serial is the serial number of the first module.
	Serial string
	// SoftwarePackage is "BASE_SOFT_PACKAGE" on an L2 image.
	SoftwarePackage string
	// License is the current license, "2X10GR".
	License string
}

// show version prints one block per fact, indented differently on every
// platform, so each fact is found on its own line. Values are not
// anchored to a column. Trailing spaces are common ("08.0.95rT211 "),
// which \S+ leaves out.
var versionRes = []struct {
	re  *regexp.Regexp
	set func(*Version, string)
}{
	{regexp.MustCompile(`(?m)^\s*SW:\s+Version\s+(\S+)`), func(v *Version, s string) { v.Version = s }},
	{regexp.MustCompile(`(?m)labeled as\s+(\S+)`), func(v *Version, s string) { v.ImageLabel = s }},
	{regexp.MustCompile(`(?m)^\s*UNIT \d+: compiled on\s+(.+?)\s+labeled as`), func(v *Version, s string) { v.BuildDate = s }},
	{regexp.MustCompile(`(?m)Boot Code size\s*=\s*\d+,\s*Version:(\S+)`), func(v *Version, s string) { v.BootCode = s }},
	{regexp.MustCompile(`(?m)^\s*HW:\s+(?:Stackable\s+)?(\S+)`), func(v *Version, s string) { v.Model = s }},
	{regexp.MustCompile(`(?m)^\s*Serial\s+#:\s*(\S+)`), func(v *Version, s string) { v.Serial = s }},
	{regexp.MustCompile(`(?m)^\s*Software Package:\s*(\S+)`), func(v *Version, s string) { v.SoftwarePackage = s }},
	{regexp.MustCompile(`(?m)^\s*Current License:\s*(\S+)`), func(v *Version, s string) { v.License = s }},
}

// ParseVersion parses "show version". The release is required: output
// without it is not a show version.
func ParseVersion(output string) (Version, error) {
	var v Version
	output = strings.ReplaceAll(output, "\r", "")
	for _, p := range versionRes {
		if m := p.re.FindStringSubmatch(output); m != nil {
			p.set(&v, m[1])
		}
	}
	if v.Version == "" {
		return Version{}, errors.New("fastiron: no software version in show version output")
	}
	return v, nil
}
