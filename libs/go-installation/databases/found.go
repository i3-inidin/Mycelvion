// What the server has already, and whether it is right.

package databases

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The codes with which PostgreSQL refuses a login that is not as it has to be: a wrong password, and
// everything else that keeps this login out.
const (
	wrongPassword = "28P01"
	notAllowed    = "28000"
)

// login is a login as the server has it.
type login struct {
	// SignsIn is false for a role that only collects rights.
	SignsIn bool
	// Differences are sentences about what is not right about it, such as rights beyond its own database.
	Differences []string
	// Password is what its file holds.
	Password string
}

// findLogin returns a login, or nothing if there is none with this name.
func (p *preparation) findLogin(ctx context.Context, name string) (*login, error) {
	var found login
	var superuser, databases, logins, replication, unchecked bool
	err := p.server.QueryRow(ctx, `SELECT rolcanlogin, rolsuper, rolcreatedb, rolcreaterole, rolreplication,
		rolbypassrls FROM pg_roles WHERE rolname = $1`, name).Scan(&found.SignsIn, &superuser, &databases, &logins,
		&replication, &unchecked)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("look for the login: %w", err)
	}
	for _, each := range []struct {
		has  bool
		says string
	}{
		{superuser, "it is a superuser"},
		{databases, "it may make databases"},
		{logins, "it may make logins"},
		{replication, "it may read everything as a replica"},
		{unchecked, "the rules for single rows do not bind it"},
	} {
		if each.has {
			found.Differences = append(found.Differences, each.says)
		}
	}
	members, err := p.findMembers(ctx, name)
	found.Differences = append(found.Differences, members...)
	return &found, err
}

// findMembers says to whom a login belongs and who belongs to it. Either way one of the two can use the rights
// of the other, whatever the options of the membership are: they can be changed at any time.
func (p *preparation) findMembers(ctx context.Context, name string) ([]string, error) {
	rows, err := p.server.Query(ctx, `SELECT pg_get_userbyid(roleid)::text, pg_get_userbyid(member)::text
		FROM pg_auth_members WHERE pg_get_userbyid(roleid) = $1 OR pg_get_userbyid(member) = $1
		ORDER BY 1, 2`, name)
	if err != nil {
		return nil, fmt.Errorf("look for the memberships of the login: %w", err)
	}
	var said []string
	var of, member string
	_, err = pgx.ForEachRow(rows, []any{&of, &member}, func() error {
		if member == name {
			said = append(said, fmt.Sprintf("it is a member of %q and can use its rights", of))
		} else {
			said = append(said, fmt.Sprintf("%q is a member of it and can use its rights", member))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("look for the memberships of the login: %w", err)
	}
	return said, nil
}

// database is a database as the server has it.
type database struct {
	Owner string
	// Open is true when every login of the server may connect to it.
	Open bool
	// Visitors are the other logins that may connect to it, when it is not open.
	Visitors []string
}

// findDatabase returns a database, or nothing if there is none with this name.
func (p *preparation) findDatabase(ctx context.Context, name string) (*database, error) {
	var found database
	err := p.server.QueryRow(ctx, `SELECT pg_get_userbyid(datdba)::text,
		has_database_privilege('public'::name, oid, 'CONNECT')
		FROM pg_database WHERE datname = $1`, name).Scan(&found.Owner, &found.Open)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("look for the database: %w", err)
	case found.Open:
		return &found, nil
	}
	// A superuser comes in everywhere; whether the server needs it is a question of Unneeded.
	found.Visitors, err = list(ctx, p.server, `SELECT login.rolname::text
		FROM pg_roles AS login CROSS JOIN pg_database AS one
		WHERE one.datname = $1 AND login.rolname <> $1 AND login.oid <> one.datdba
		AND login.rolcanlogin AND NOT login.rolsuper AND has_database_privilege(login.oid, one.oid, 'CONNECT')`, name)
	if err != nil {
		return nil, fmt.Errorf("look for who may connect to the database: %w", err)
	}
	return &found, nil
}

// differences says what is not right about a database.
func (d database) differences(name string) []string {
	var said []string
	if d.Owner != name {
		said = append(said, fmt.Sprintf("its owner is %q, not %q", d.Owner, name))
	}
	if d.Open {
		said = append(said, "every login of the server may connect to it; this statement ends that: "+
			inserted(closing, name))
	}
	for _, each := range d.Visitors {
		said = append(said, fmt.Sprintf("the login %q may connect to it", each))
	}
	return said
}

// compare says what is not right about a login. Whether the password in the file is that of the login shows
// only when somebody signs in with it.
func (p *preparation) compare(ctx context.Context, found login, name string) ([]string, error) {
	if !found.SignsIn {
		return append(found.Differences, "it may not sign in"), nil
	}
	refusal, err := p.try(ctx, name, found.Password)
	if refusal != "" {
		return append(found.Differences, refusal), nil
	}
	return found.Differences, err
}

// try signs in once as a unit would do it. It returns why the server refuses the login, or why nobody can
// tell whether the password is right.
func (p *preparation) try(ctx context.Context, name, password string) (string, error) {
	settings := p.server.Config()
	settings.User, settings.Database, settings.Password = name, name, password
	connection, err := signIn(ctx, settings)
	var refused *pgconn.PgError
	switch {
	case err == nil:
		return "", connection.Close(ctx)
	case errors.Is(err, ErrMethod):
		return ErrMethod.Error(), nil
	case !errors.As(err, &refused):
		return "", fmt.Errorf("try the login: %w", err)
	case refused.Code == wrongPassword:
		return "the password in its file is not that of the login", nil
	case refused.Code == notAllowed, refused.Code == noRight:
		return "the server refuses it: " + refused.Message, nil
	default:
		return "", fmt.Errorf("try the login: %w", err)
	}
}
