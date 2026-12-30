// The operations for people (RFC 7644, 3).

package scim

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

const (
	listSchema = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	// longestPage is how many people an answer holds at most; it is in the service's configuration.
	longestPage = 100
)

// issuer returns the IDM that sent a request. It sees and changes only its own people.
func (s *Service) issuer(request *server.Request) string {
	return s.idms.Issuer(request.Call.Caller)
}

// known returns the person whom a request names.
func (s *Service) known(ctx context.Context, request *server.Request) (*directory.Person, error) {
	person, err := s.directory.Of(ctx, s.issuer(request), wire.Pseudonym(request.Path["id"]))
	if err != nil {
		return nil, refused(err)
	}
	return person, nil
}

// createUser answers createUser.
func (s *Service) createUser(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var said draft
	if err := said.whole(request.Body); err != nil {
		return nil, refused(err)
	}
	subject := directory.Subject{Issuer: s.issuer(request), ID: said.subject}
	person, err := s.directory.Enrol(ctx, subject, said.Profile)
	if err != nil {
		return nil, refused(err)
	}
	made := chosen(s.resource(person, said.Names), request.Query)
	return answer(http.StatusCreated, made).WithHeader("Location", s.place(person)), nil
}

// getUser answers getUser.
func (s *Service) getUser(ctx context.Context, request *server.Request) (*server.Answer, error) {
	person, err := s.known(ctx, request)
	if err != nil {
		return nil, err
	}
	names, err := s.directory.Names(ctx, person)
	if err != nil {
		return nil, err
	}
	return answer(http.StatusOK, chosen(s.resource(person, names), request.Query)), nil
}

// replaceUser answers replaceUser.
func (s *Service) replaceUser(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return s.revise(ctx, request, func(said *draft) error { return said.whole(request.Body) })
}

// changeUser answers changeUser.
func (s *Service) changeUser(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var changes struct {
		Operations []change `json:"Operations"`
	}
	if err := request.Decode(&changes); err != nil {
		return nil, err
	}
	return s.revise(ctx, request, func(said *draft) error {
		for _, each := range changes.Operations {
			if err := said.apply(each); err != nil {
				return err
			}
		}
		return nil
	})
}

// revise changes a person and answers with what K02 knows afterwards.
func (s *Service) revise(
	ctx context.Context, request *server.Request, edit func(said *draft) error,
) (*server.Answer, error) {
	known, err := s.known(ctx, request)
	if err != nil {
		return nil, err
	}
	var said draft
	person, err := s.directory.Revise(ctx, known.Subject, func(before directory.Profile) (directory.Profile, error) {
		said = draft{Profile: before, subject: known.Subject.ID}
		err := edit(&said)
		return said.Profile, err
	})
	if err != nil {
		return nil, refused(err)
	}
	return answer(http.StatusOK, chosen(s.resource(person, said.Names), request.Query)), nil
}

// deleteUser answers deleteUser.
func (s *Service) deleteUser(ctx context.Context, request *server.Request) (*server.Answer, error) {
	person, err := s.known(ctx, request)
	if err != nil {
		return nil, err
	}
	if _, err := s.directory.Remove(ctx, person.Subject, directory.SCIM); err != nil {
		return nil, refused(err)
	}
	return server.Empty(http.StatusNoContent), nil
}

// listUsers answers listUsers.
func (s *Service) listUsers(ctx context.Context, request *server.Request) (*server.Answer, error) {
	page, err := window(request.Query)
	if err != nil {
		return nil, refused(err)
	}
	people, total, err := s.search(ctx, s.issuer(request), request.Query.Get("filter"), page)
	if err != nil {
		return nil, refused(err)
	}
	resources := make([]map[string]any, len(people))
	for index := range people {
		names, err := s.directory.Names(ctx, &people[index])
		if err != nil {
			return nil, err
		}
		resources[index] = chosen(s.resource(&people[index], names), request.Query)
	}
	return answer(http.StatusOK, map[string]any{
		"schemas": []string{listSchema}, "Resources": resources,
		"totalResults": total, "startIndex": page.Skip + 1, "itemsPerPage": len(resources),
	}), nil
}

// search returns the people of a page who match a filter, and how many match in all.
func (s *Service) search(
	ctx context.Context, issuer, filter string, page directory.Page,
) ([]directory.Person, int, error) {
	if filter == "" {
		return s.directory.List(ctx, issuer, page)
	}
	wanted, err := parseFilter(filter)
	if err != nil {
		return nil, 0, err
	}
	var found []directory.Person
	switch wanted.attribute {
	case "username":
		found, err = s.directory.ByUser(ctx, issuer, wanted.value)
	case "externalid":
		found, err = s.directory.BySubject(ctx, directory.Subject{Issuer: issuer, ID: wanted.value})
	default:
		return nil, 0, &Fault{invalidFilter, "people can be searched by userName and externalId"}
	}
	rest := found[min(page.Skip, len(found)):]
	return rest[:min(page.Limit, len(rest))], len(found), err
}

// window returns the part of a list that a request wants (RFC 7644, 3.4.2.4).
func window(query url.Values) (directory.Page, error) {
	start, err := number(query, "startIndex", 1)
	if err != nil {
		return directory.Page{}, err
	}
	count, err := number(query, "count", longestPage)
	if err != nil {
		return directory.Page{}, err
	}
	return directory.Page{Skip: max(start, 1) - 1, Limit: min(max(count, 0), longestPage)}, nil
}

// number returns a whole number of a query.
func number(query url.Values, name string, missing int) (int, error) {
	if !query.Has(name) {
		return missing, nil
	}
	read, err := strconv.Atoi(query.Get(name))
	if err != nil {
		return 0, &Fault{invalidValue, name + " is no number that K02 can count to"}
	}
	return read, nil
}
