// Package databases makes the databases of an installation and their logins, where they are missing, and says
// what it has made and found (K18 LLD part 5). It changes and deletes nothing that is there.
package databases

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/i3-inidin/Mycelvion/libs/go-installation"
)

// noRight is the code with which PostgreSQL refuses a statement that somebody has no right to.
const noRight = "42501"

// closing takes from every login the right to connect to a database. The owner keeps it.
const closing = "REVOKE CONNECT ON DATABASE %s FROM PUBLIC"

// ErrFileMissing means that a login exists, but not its password. Nobody can find it out from the server.
var ErrFileMissing = errors.New("the login exists, but its password is not there. Put the file back from a backup")

// ErrFileUnfit means that there is a file for the password of a login that is still missing, but that nobody
// may use what is in it: the program ended while it wrote the file, somebody else wrote it, or others can read
// it. Whoever chose the password of a login could sign in with it.
var ErrFileUnfit = errors.New("there is no such login yet, and the file for its password cannot be used. No " +
	"login needs this file: delete it and start again, then the login gets a new password")

// Name returns the name of the database of a unit, which is that of its login as well.
func Name(workload string) string {
	return strings.ReplaceAll(workload, "-", "_")
}

// preparation is one call of Prepare.
type preparation struct {
	server    *pgx.Conn
	directory string
	items     []installation.Item
}

// Prepare gives every unit that has a database one login and one database of its own. Server is the connection
// of an administrator. The password of a login is in <directory>/<workload>/password: Prepare makes it when
// there is neither a file nor a login, and the server never gets it. A login without its file is an error, and
// so is a file that Prepare cannot have written before the login. Only one preparation works on a server at a
// time; another one gets ErrAtWork. After an error the items say how far it came.
func Prepare(
	ctx context.Context, server *pgx.Conn, workloads []string, directory string,
) ([]installation.Item, error) {
	release, err := alone(ctx, server)
	if err != nil {
		return nil, err
	}
	defer release()
	work := &preparation{server: server, directory: directory}
	for _, workload := range workloads {
		if err := work.prepare(ctx, workload); err != nil {
			return work.items, fmt.Errorf("database of %s: %w", workload, explain(err))
		}
	}
	return work.items, nil
}

// explain says for people that a right is missing.
func explain(err error) error {
	var refused *pgconn.PgError
	if errors.As(err, &refused) && refused.Code == noRight {
		return fmt.Errorf("the administrator has no right to do this; it needs that of a superuser: %w", err)
	}
	return err
}

// prepare makes the login and the database of one unit.
func (p *preparation) prepare(ctx context.Context, workload string) error {
	name := Name(workload)
	found, err := p.prepareLogin(ctx, name, file(p.directory, workload))
	if err != nil {
		return err
	}
	existing, err := p.findDatabase(ctx, name)
	if err != nil {
		return err
	}
	if existing == nil {
		if err := p.makeDatabase(ctx, name); err != nil {
			return err
		}
	}
	// A login can sign in only when its database is there. If that cannot be tried, the items still say what
	// was made.
	var tried error
	if found != nil {
		var differences []string
		if differences, tried = p.compare(ctx, *found, name); tried == nil {
			p.add("login "+name, false, differences)
		}
	}
	if existing == nil {
		p.add("database "+name, true, nil)
	} else {
		p.add("database "+name, false, existing.differences(name))
	}
	return tried
}

// prepareLogin makes a login that is missing. It returns one that was there already, with its password.
func (p *preparation) prepareLogin(ctx context.Context, name, path string) (*login, error) {
	found, err := p.findLogin(ctx, name)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, p.makeLogin(ctx, name, path)
	}
	password, open, err := keptPassword(path)
	if open {
		found.Differences = append(found.Differences, "everybody on this machine can read the file with its password")
	}
	found.Password = password
	return found, err
}

// makeDatabase makes a database into which only its owner comes. PostgreSQL lets every login connect to a new
// one. If the program ends between the two statements, the next start says that the database is open.
func (p *preparation) makeDatabase(ctx context.Context, name string) error {
	if err := p.execute(ctx, "CREATE DATABASE %s OWNER %s", name, name); err != nil {
		return err
	}
	if err := p.execute(ctx, closing, name); err != nil {
		return fmt.Errorf("the database is made, but every login may connect to it: %w", err)
	}
	return nil
}

// makeLogin makes a login, with the password of its file or with a new one that it keeps there first. If the
// program ends in between, the next start finds the file and uses it.
func (p *preparation) makeLogin(ctx context.Context, name, path string) error {
	password, err := firstPassword(path)
	if err != nil {
		return err
	}
	kept, err := verifier(password, newSalt())
	if err != nil {
		return err
	}
	// The verifier has only characters of Base64, dollars and colons, so it cannot end the text.
	if err := p.execute(ctx, "CREATE ROLE %s LOGIN PASSWORD '"+kept+"'", name); err != nil {
		return err
	}
	p.add("login "+name, true, nil)
	return nil
}

// execute carries out a statement in which every %s is a name.
func (p *preparation) execute(ctx context.Context, statement string, names ...string) error {
	_, err := p.server.Exec(ctx, inserted(statement, names...))
	return err
}

// inserted returns a statement with these names, as PostgreSQL wants them.
func inserted(statement string, names ...string) string {
	quoted := make([]any, len(names))
	for index, name := range names {
		quoted[index] = pgx.Identifier{name}.Sanitize()
	}
	return fmt.Sprintf(statement, quoted...)
}

// add records what was made or found.
func (p *preparation) add(name string, made bool, differences []string) {
	state := installation.Right
	switch {
	case made:
		state = installation.Made
	case len(differences) > 0:
		state = installation.Different
	}
	p.items = append(p.items, installation.Item{Name: name, State: state, Differences: differences})
}
