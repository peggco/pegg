package binary

import "testing"

func TestParseVersion(t *testing.T) {
	cases := map[string]string{
		"pegg version 0.2.2\n": "0.2.2",
		"0.2.2\n":              "0.2.2",
		"":                     "",
	}
	for input, want := range cases {
		if got := parseVersion(input); got != want {
			t.Errorf("parseVersion(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestAssetName(t *testing.T) {
	d := &Downloader{GOOS: "linux", GOARCH: "arm64"}
	name, ext := d.assetName()
	if name != "pegg_linux_arm64.tar.gz" || ext != "tar.gz" {
		t.Fatalf("asset = %q %q", name, ext)
	}
	d = &Downloader{GOOS: "windows", GOARCH: "amd64"}
	name, ext = d.assetName()
	if name != "pegg_windows_amd64.zip" || ext != "zip" {
		t.Fatalf("asset = %q %q", name, ext)
	}
	d = &Downloader{GOOS: "linux", GOARCH: "arm64", Offline: true}
	name, ext = d.assetName()
	if name != "pegg-offline_linux_arm64.tar.gz" || ext != "tar.gz" {
		t.Fatalf("offline asset = %q %q", name, ext)
	}
	if got := d.binaryName(); got != "pegg-offline" {
		t.Fatalf("offline binary = %q", got)
	}
}

func TestParseProbeOutputOffline(t *testing.T) {
	version, offline := parseProbeOutput("pegg-offline version 0.2.5\n")
	if version != "0.2.5" || !offline {
		t.Fatalf("offline probe = (%q, %v), want (0.2.5, true)", version, offline)
	}
	version, offline = parseProbeOutput("pegg version 0.2.5\n")
	if version != "0.2.5" || offline {
		t.Fatalf("online probe = (%q, %v), want (0.2.5, false)", version, offline)
	}
}
