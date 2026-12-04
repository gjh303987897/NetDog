package ssh

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"netdog/internal/domain"
)

func TestDialRequiresHostname(t *testing.T) {
	if _, err := Dial(context.Background(), domain.Host{}, filepath.Join(t.TempDir(), "known_hosts"), false); err == nil {
		t.Fatal("expected missing hostname error")
	}
}

func TestAuthMethods(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	if _, _, err := authMethods(t.Context(), domain.Host{}, true); err == nil {
		t.Fatal("expected missing auth error")
	}
	methods, release, err := authMethods(t.Context(), domain.Host{Password: "secret"}, true)
	defer release()
	if err != nil || len(methods) != 1 {
		t.Fatalf("methods=%d err=%v", len(methods), err)
	}
	if _, _, err := authMethods(t.Context(), domain.Host{PrivateKey: "bad key"}, true); err == nil {
		t.Fatal("expected private key parse error")
	}
}

func TestHostKeyCallbackCreatesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "known_hosts")
	if _, err := hostKeyCallback(t.Context(), path, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
