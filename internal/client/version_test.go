package client

import (
	"os"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	data, err := os.ReadFile(fixtureDir + "show_version.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseVersion(string(data))
	if err != nil {
		t.Fatalf("ParseVersion: %v", err)
	}
	want := Version{
		Version:         "08.0.95rT211",
		ImageLabel:      "SPS08095r",
		BuildDate:       "Jan 16 2025 at 22:42:45",
		BootCode:        "10.1.27T225",
		Model:           "ICX7150-C12-POE",
		Serial:          "FEK3851P3FZ",
		SoftwarePackage: "BASE_SOFT_PACKAGE",
		License:         "2X10GR",
	}
	if got != want {
		t.Errorf("ParseVersion() = %+v, want %+v", got, want)
	}
}

func TestParseVersionCRLF(t *testing.T) {
	data, err := os.ReadFile(fixtureDir + "show_version.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseVersion(strings.ReplaceAll(string(data), "\n", "\r\n"))
	if err != nil || got.Version != "08.0.95rT211" || got.Model != "ICX7150-C12-POE" {
		t.Fatalf("ParseVersion with CRLF = %+v, %v", got, err)
	}
}

func TestParseVersionRejectsOtherOutput(t *testing.T) {
	for name, out := range map[string]string{
		"empty": "",
		"error": "Invalid input -> version\nType ? for a list\n",
	} {
		if _, err := ParseVersion(out); err == nil {
			t.Errorf("%s: ParseVersion succeeded, want an error", name)
		}
	}
}
