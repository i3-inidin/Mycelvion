// What the command line says for the preparation of an installation.

package config

import (
	"errors"
	"flag"

	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
)

// administrator is the name in the certificate of the preparation (K22 LLD 3). The event transport lets
// nobody else make streams.
const administrator = "k18-setup"

// Preparation is what the installer needs to know to prepare an installation.
type Preparation struct {
	Access
	// Package is the directory with the descriptions of the units and their contracts.
	Package string
	// Passwords is the directory in which each database has a directory with the password of its login.
	Passwords string
	// User and Password are the login of the administrator of the database server.
	User, Password string
	// OtherLogins belong to the operation of the database server, so no unit needs them.
	OtherLogins []string
	// Limits are those of every stream.
	Limits transport.Limits
}

// newPreparation returns a preparation with what counts without any option.
func newPreparation() *Preparation {
	return &Preparation{User: "postgres", Limits: transport.Defaults()}
}

// usage says what the command does.
func (p *Preparation) usage() string {
	return `mycelvion-installer prepare [options] <installation>

Makes the databases with their logins and the streams that the units need, where they are missing, and says
for each one whether it was made, is right or is different. What no unit needs is different, too. It changes
and deletes nothing that is there.
It makes a password for each new login and keeps it in a file that only you can read; it shows none and
never replaces one. The certificate has the name k18-setup.

`
}

// options adds the options, which write what they say into the configuration.
func (p *Preparation) options(flags *flag.FlagSet) {
	p.files(flags)
	flags.StringVar(&p.Package, "package", "",
		"`directory` of the package with the descriptions of the units and their contracts")
	flags.StringVar(&p.Passwords, "passwords", "",
		"`directory` for the passwords of the logins, each in <workload>/password. Only the owner of a file can\n"+
			"read it; on Windows the rights of this directory decide who can, so set them before")
	flags.StringVar(&p.User, "database-user", p.User, "`name` of the administrator of the database server")
	flags.Func("database-password", "`file` with the password of this administrator; it is only read",
		from(&p.Password, trimmed))
	flags.Func("other-login", "`name` of a login that no unit needs but the operation of the database server does,\n"+
		"e.g. for a replica; may be named several times", func(name string) error {
		p.OtherLogins = append(p.OtherLogins, name)
		return nil
	})
	flags.IntVar(&p.Limits.Replicas, "replicas", p.Limits.Replicas,
		"`number` of servers that keep each stream: 1, or 3 in a cluster")
	flags.DurationVar(&p.Limits.Retention, "retention", p.Limits.Retention, "`time` for which events stay")
	flags.Int64Var(&p.Limits.Bytes, "stream-bytes", p.Limits.Bytes,
		"largest `size` of a stream; the oldest events go first")
}

// complete reads the file about the installation and checks the options.
func (p *Preparation) complete(arguments []string) error {
	if err := p.read(arguments, administrator); err != nil {
		return err
	}
	switch {
	case p.Package == "":
		return errors.New("the option -package is missing; it says what the units need")
	case p.Passwords == "":
		return errors.New("the option -passwords is missing; it says where the passwords of the logins are")
	case p.User == "" || p.Password == "":
		return errors.New("the login of the administrator of the database server is missing (-database-user, " +
			"-database-password)")
	case p.Installation.Database == "":
		return errors.New("the file about the installation does not say where the database server answers (database)")
	case p.Installation.Events == "":
		return errors.New("the file about the installation does not say where the event transport answers (events)")
	case p.Limits.Replicas != 1 && p.Limits.Replicas != 3:
		return errors.New("a stream is kept by 1 or by 3 servers (-replicas)")
	case p.Limits.Bytes <= 0:
		return errors.New("a stream needs a largest size (-stream-bytes)")
	case p.Limits.Retention < p.Limits.Repeats:
		// The transport cannot recognise a repeated event for longer than it keeps events.
		return errors.New("events stay for at least " + p.Limits.Repeats.String() + " (-retention)")
	}
	return nil
}
