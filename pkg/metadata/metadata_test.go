package metadata

import "testing"

// a program that "go tool" built knows its version from its module
func TestFromModule(t *testing.T) {
	was := []string{Name, Description, Copyright, License, Version, GitTag, VersionMajor, VersionMinor, VersionPatch}
	t.Cleanup(func() {
		for i, p := range []*string{&Name, &Description, &Copyright, &License, &Version, &GitTag, &VersionMajor, &VersionMinor, &VersionPatch} {
			*p = was[i]
		}
	})
	for _, c := range []struct{ in, version, patch string }{
		{"v1.2.3", "1.2.3", "3"},
		{"v0.1.1-0.20261229090000-abcdefabcdef", "0.1.1-0.20261229090000-abcdefabcdef", "1"},
		{"(devel)", "0.0.0", "0"},
		{"", "0.0.0", "0"},
	} {
		Version, VersionPatch = "0.0.0", "0"
		fromModule(c.in)
		if Version != c.version || VersionPatch != c.patch || License != "MIT" {
			t.Errorf("%q: %s, patch %s, %s", c.in, Version, VersionPatch, License)
		}
	}
}
