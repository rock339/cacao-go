package candy

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/rock339/cacao-go/internal/store"
)

func TestStartSkipsInvalidNetwork(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.EnsureSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id   int
		dhcp string
	}{
		{1, "192.168.202.0/31"},
		{2, "192.168.203.0/24"},
	} {
		if _, err := st.DB().Exec(`INSERT INTO nets (id, created_at, updated_at, user_id, name, password, dhcp, broadcast, lease)
			VALUES (?, datetime('now'), datetime('now'), 1, '@', 'netpass', ?, 1, 0)`, row.id, row.dhcp); err != nil {
			t.Fatal(err)
		}
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runtime := NewRuntime(st, nil, logger)
	if err := runtime.Start(context.Background()); err != nil {
		t.Fatalf("startup failed because of one invalid network: %v", err)
	}
	defer runtime.Stop()
	if runtime.NetByID(1) != nil {
		t.Fatal("invalid network was registered")
	}
	if runtime.NetByID(2) == nil {
		t.Fatal("valid network was skipped")
	}
}

func TestInsertNetNormalizesLegacyDHCPHostBits(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runtime := NewRuntime(nil, nil, logger)
	if err := runtime.InsertNet(store.Net{ID: 1, UserID: 1, Name: "@", DHCP: "192.168.202.1/24"}); err != nil {
		t.Fatal(err)
	}
	network := runtime.NetByID(1)
	if network == nil {
		t.Fatal("network not registered")
	}
	if network.net != 0xC0A8CA00 || network.mask != 0xFFFFFF00 {
		t.Fatalf("legacy CIDR not normalized: net=%08x mask=%08x", network.net, network.mask)
	}
	runtime.Stop()
}

func TestInsertNetRejectsUnusablePrefix(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runtime := NewRuntime(nil, nil, logger)
	for _, cidr := range []string{"192.168.202.0/31", "::1/64", "not-a-cidr"} {
		if err := runtime.InsertNet(store.Net{ID: 1, DHCP: cidr}); err == nil {
			t.Fatalf("unusable prefix accepted: %s", cidr)
		}
	}
}
