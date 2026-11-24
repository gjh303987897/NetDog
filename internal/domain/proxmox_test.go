package domain

import "testing"

func TestProxmoxConnectionNormalization(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{" pve.internal ", "https://pve.internal:8006"},
		{"https://pve.example.com:443/", "https://pve.example.com:443"},
		{"fd00::8", "https://[fd00::8]:8006"},
		{"[fd00::8]:8443", "https://[fd00::8]:8443"},
		{"http://pve.internal:8006", ""},
		{"https://user:pass@pve.internal", ""},
		{"https://pve.internal/api2/json", ""},
		{"https://pve.internal?token=secret", ""},
		{"https://pve.internal#", ""},
		{"https://pve.internal:65536", ""},
		{"https://2001:db8::1", ""},
	} {
		t.Run(tc.input, func(t *testing.T) {
			connection, err := (ProxmoxConnection{
				Endpoint: tc.input, TokenID: " operator@pve!netdog ", TokenSecret: " secret ",
			}).Normalize()
			if tc.want == "" {
				if err == nil {
					t.Fatal("invalid address was accepted")
				}
				return
			}
			if err != nil || connection.Endpoint != tc.want || connection.Name == "" ||
				connection.TokenID != "operator@pve!netdog" || connection.TokenSecret != "secret" {
				t.Fatalf("endpoint = %q, want %q (%v)", connection.Endpoint, tc.want, err)
			}
		})
	}
}

func TestProxmoxRejectsMalformedToken(t *testing.T) {
	for _, tokens := range [][2]string{
		{"operator@pve", "secret"},
		{"operator@pve!na=me", "secret"},
		{"operator@pve!netdog", ""},
		{"operator@pve!netdog", "secret\r\nAuthorization: other"},
	} {
		if _, err := (ProxmoxConnection{
			Endpoint: "pve.internal", TokenID: tokens[0], TokenSecret: tokens[1],
		}).Normalize(); err == nil {
			t.Fatal("malformed API credentials were accepted")
		}
	}
}
