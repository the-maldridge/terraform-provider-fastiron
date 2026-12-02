package provider

import (
	"regexp"
	"strings"
)

// emulate makes f apply the configuration lines it receives to its
// "show running-config" output, for the commands modelled here, the way
// the switch records them. Lines it does not recognize are ignored.
// ignore lists lines the emulated switch accepts but does not act on, to
// test the provider's read-back checks. The emulator models behaviour
// the recording shows (a hostname statement appears and disappears); how
// the real switch orders lines is not modelled.
func emulate(f *fakeSwitch, ignore ...string) {
	f.onConfig = func(input string) {
		rc := f.shows["show running-config"]
		for _, line := range strings.Split(input, "\n") {
			skip := false
			for _, ig := range ignore {
				skip = skip || line == ig
			}
			if !skip {
				rc = emulateLine(rc, line)
			}
		}
		f.shows["show running-config"] = rc
	}
}

var emuHostnameRe = regexp.MustCompile(`(?m)^hostname .*\r?\n`)

func emulateLine(rc, line string) string {
	switch {
	case strings.HasPrefix(line, "hostname "):
		rc = emuHostnameRe.ReplaceAllString(rc, "")
		return addRootLine(rc, line)
	case line == "no hostname":
		return emuHostnameRe.ReplaceAllString(rc, "")
	}
	return rc
}

// addRootLine adds a root-level line just before the closing "end".
func addRootLine(rc, line string) string {
	i := strings.LastIndex(rc, "end")
	if i < 0 {
		return rc + line + "\n"
	}
	return rc[:i] + line + "\n" + rc[i:]
}
