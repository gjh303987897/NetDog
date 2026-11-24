package domain

import "testing"

func TestHostIconOS(t *testing.T) {
	for _, tc := range []struct {
		name string
		host Host
		want HostOS
	}{
		{"unset remote", Host{}, ""},
		{"legacy metadata", Host{OS: " Darwin "}, HostOSMacOS},
		{"automatic refines legacy hint", Host{OS: "linux", OSOverride: "auto", DetectedOS: HostOSDebian}, HostOSDebian},
		{"manual override", Host{DetectedOS: HostOSUbuntu, OSOverride: HostOSWindows}, HostOSWindows},
		{"generic override", Host{DetectedOS: HostOSDebian, OSOverride: HostOSUnknown}, HostOSUnknown},
		{"local uses local platform", Host{Protocol: ProtocolLocal, OS: "linux"}, HostOSWindows},
		{"local can be customized", Host{Protocol: ProtocolLocal, OSOverride: HostOSFreeBSD}, HostOSFreeBSD},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.host.IconOS("windows"); got != tc.want {
				t.Errorf("IconOS = %q, want %q", got, tc.want)
			}
		})
	}
}
