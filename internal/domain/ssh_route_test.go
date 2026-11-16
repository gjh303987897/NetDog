package domain

import (
	"errors"
	"slices"
	"testing"
)

func TestSSHRoute(t *testing.T) {
	outer := Host{ID: "outer", Hostname: "gateway"}
	inner := Host{ID: "inner", Hostname: "inner", JumpHostID: "outer"}
	target := Host{ID: "target", Hostname: "device", JumpHostID: "inner"}
	hosts := []Host{target, inner, outer}
	route, err := SSHRoute(target, hosts)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, hop := range route {
		ids = append(ids, hop.ID)
		if hop.Protocol != ProtocolSSH || hop.Port != 22 {
			t.Fatal("route defaults were not normalized")
		}
	}
	if !slices.Equal(ids, []string{"outer", "inner", "target"}) || hosts[0].Port != 0 {
		t.Fatal("incorrect route order or mutated source models")
	}
	target.JumpHostID = ""
	route, err = SSHRoute(target, hosts)
	if err != nil || len(route) != 1 {
		t.Fatal("edited target did not override saved configuration")
	}
}

func TestSSHRouteRejectsBrokenChains(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target Host
		hosts  []Host
		want   error
	}{
		{"missing", Host{ID: "a", JumpHostID: "missing"}, nil, ErrJumpHostMissing},
		{"self", Host{ID: "a", JumpHostID: "a"}, nil, ErrJumpHostCycle},
		{"cycle", Host{ID: "a", JumpHostID: "b"}, []Host{{ID: "b", JumpHostID: "a"}}, ErrJumpHostCycle},
		{"target protocol", Host{ID: "a", Protocol: ProtocolTelnet}, nil, ErrJumpHostProtocol},
		{"jump protocol", Host{ID: "a", JumpHostID: "b"}, []Host{{ID: "b", Protocol: ProtocolLocal}}, ErrJumpHostProtocol},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := SSHRoute(tc.target, tc.hosts); !errors.Is(err, tc.want) {
				t.Fatalf("err=%v want=%v", err, tc.want)
			}
		})
	}
}
