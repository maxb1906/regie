package software

import "testing"

func TestVersions(t *testing.T) {
	cases := []struct {
		have, want string
		ok         bool
	}{
		{"1.10.2", ">=1.9", true},
		{"1.8", ">=1.9", false},
		{"24.08", "24.08", true},
		{"24.08.1", "24.08", true},
		{"24.081", "24.08", false},
		{"", "", true},
		{"3.0.0-beta", ">=3", true},
	}
	for _, c := range cases {
		if got := VersionMatches(c.have, c.want); got != c.ok {
			t.Errorf("VersionMatches(%q,%q)=%v", c.have, c.want, got)
		}
	}
}

func TestUnzipTraversal(t *testing.T) {
	if safeName(`..\..\evil.exe`) != "evil.exe" || safeName("") != "package.bin" {
		t.Fatal("safeName")
	}
}
