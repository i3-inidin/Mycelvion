// What the server has although no unit needs it.

package databases

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

// Unneeded names the logins and databases of a server that no unit with a database needs: those of an older
// release, and those that somebody has made by hand. It changes nothing. Others are logins that belong to the
// operation of the server, e.g. for a replica. The first login of the server (the one with the number 10), the
// administrator of this connection and the databases that PostgreSQL brings along are not named.
func Unneeded(
	ctx context.Context, server *pgx.Conn, workloads, others []string,
) ([]installation.Item, error) {
	needed := make([]string, len(workloads))
	for index, workload := range workloads {
		needed[index] = Name(workload)
	}
	var items []installation.Item
	for _, each := range []struct {
		kind, statement string
		known           []string
	}{
		{"login", "SELECT rolname::text FROM pg_roles WHERE rolcanlogin AND oid <> 10 AND rolname <> session_user",
			slices.Concat(needed, others)},
		{"database", "SELECT datname::text FROM pg_database " +
			"WHERE datname NOT IN ('postgres', 'template0', 'template1')", needed},
	} {
		names, err := list(ctx, server, each.statement)
		if err != nil {
			return items, fmt.Errorf("list each %s of the database server: %w", each.kind, err)
		}
		for _, name := range names {
			if !slices.Contains(each.known, name) {
				items = append(items, installation.Item{
					Name: each.kind + " " + name, State: installation.Different,
					Differences: []string{"no unit of this release needs it"},
				})
			}
		}
	}
	return items, nil
}

// list returns the names that a question finds, in the order of the alphabet.
func list(ctx context.Context, server *pgx.Conn, question string, arguments ...any) ([]string, error) {
	rows, err := server.Query(ctx, question, arguments...)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	slices.Sort(names)
	return names, err
}
