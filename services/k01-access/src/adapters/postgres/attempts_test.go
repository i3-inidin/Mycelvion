package postgres_test

import (
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-store"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/signin"
)

func TestMain(m *testing.M) { os.Exit(storetest.Main(m)) }

// open returns an empty database of the unit and the box for what is sealed in it.
func open(t *testing.T) (*store.Store, *keys.Box) {
	t.Helper()
	database, kernel := installed(t)
	return database, boxOf(t, kernel)
}

// installed returns an empty database of the unit and the kernel of its installation.
func installed(t *testing.T) (*store.Store, *trusttest.Kernel) {
	t.Helper()
	kernel := trusttest.New(t)
	steps, err := postgres.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	return storetest.Open(t, kernel.Installation, steps), kernel
}

// boxOf returns the box of an instance that has just started, so it knows no key yet.
func boxOf(t *testing.T, kernel *trusttest.Kernel) *keys.Box {
	t.Helper()
	vault := kernel.Client("k01", keys.Provider(kernel.Vault.Address), nil)
	return keys.NewService(vault, servicetest.Catalogue(t, "k01")).Box("k01.data")
}

func TestAnAttemptIsGoodOnceForItsBrowser(t *testing.T) {
	attempts, ctx := postgres.NewAttempts(open(t)), servicetest.Run(t)
	begun := signin.Attempt{
		Wish:  signin.Wish{Page: "/spaces", Fresh: true},
		Proof: signin.Proof{Nonce: "nonce", Verifier: "verifier", Seed: []byte("seed")},
		Run:   wire.NewID(),
	}
	if err := attempts.Put(ctx, "state", "browser", begun); err != nil {
		t.Fatal(err)
	}
	for _, each := range []struct {
		state, browser string
		found          bool
	}{
		{"state", "another", false}, {"another", "browser", false},
		{"state", "browser", true}, {"state", "browser", false},
	} {
		found, err := attempts.Take(ctx, each.state, each.browser)
		if err != nil {
			t.Fatal(err)
		}
		if (found != nil) != each.found || found != nil && !reflect.DeepEqual(*found, begun) {
			t.Errorf("%s of %s leads to %+v", each.state, each.browser, found)
		}
	}
}

func TestAnAttemptDoesNotWaitForever(t *testing.T) {
	database, box := open(t)
	attempts, ctx := postgres.NewAttempts(database, box), servicetest.Run(t)
	for _, state := range []string{"first", "second"} {
		if err := attempts.Put(ctx, state, "browser", signin.Attempt{}); err != nil {
			t.Fatal(err)
		}
	}
	left := 0
	expire := func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE attempt SET expires = now()")
		return err
	}
	count := func(tx pgx.Tx) error { return tx.QueryRow(ctx, "SELECT count(*) FROM attempt").Scan(&left) }
	if err := database.Write(ctx, expire); err != nil {
		t.Fatal(err)
	}
	if found, err := attempts.Take(ctx, "first", "browser"); found != nil || err != nil {
		t.Errorf("an expired attempt goes on: %+v, %v", found, err)
	}
	if err := attempts.Put(ctx, "third", "browser", signin.Attempt{}); err != nil {
		t.Fatal(err)
	}
	if err := database.Read(ctx, count); err != nil || left != 1 {
		t.Errorf("%d attempts are left, %v", left, err)
	}
}
