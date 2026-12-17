package inventory

import "testing"

func TestParseSourceRPM(t *testing.T) {
	cases := []struct{ srpm, epoch, name, version string }{
		{"openssl-3.0.7-27.el9.src.rpm", "1", "openssl", "1:3.0.7-27.el9"},
		{"bash-5.1.8-9.el9.src.rpm", "(none)", "bash", "5.1.8-9.el9"},
		{"python-urllib3-1.26.5-5.el9.src.rpm", "0", "python-urllib3", "1.26.5-5.el9"},
		{"(none)", "(none)", "", ""},
		{"", "", "", ""},
		{"broken.src.rpm", "", "", ""},
	}
	for _, c := range cases {
		n, v := ParseSourceRPM(c.srpm, c.epoch)
		if n != c.name || v != c.version {
			t.Errorf("ParseSourceRPM(%q,%q) = %q,%q ; attendu %q,%q", c.srpm, c.epoch, n, v, c.name, c.version)
		}
	}
}
