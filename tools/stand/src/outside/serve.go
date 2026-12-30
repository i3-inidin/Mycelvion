// The programs of the outside world. Each runs in a container of its own, from the program of the stand
// itself.

package outside

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

const (
	// CustomerName is the name of the customer's program in the network of the identity provider.
	CustomerName = "customer"
	// ProviderName is the name of the identity provider in its own network.
	ProviderName = "customer-idm"
	// ProviderPort is where the identity provider answers there.
	ProviderPort = "8080"

	// innerPort is where the customer's program answers inside the customer's network.
	innerPort = "8080"
	// keysPath is where the outer edge of K01 shows the keys of K02, and keysRequest how one asks for them.
	keysPath    = "/v1/client-keys"
	keysRequest = "GET " + keysPath
	// headerWait bounds how long a request may take to begin.
	headerWait = 5 * time.Second
)

// Customer stands before the customer's identity provider until the context ends. Keycloak can neither
// show a certificate that K02 accepts nor check the one of the platform, so this program does both, like
// the proxy of a customer whose identity provider is not that far yet.
func Customer(ctx context.Context, directory string) error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	own, ownErr := shown(directory)
	trust, trustErr := Trust(directory)
	if err := errors.Join(ownErr, trustErr); err != nil {
		return err
	}
	provider := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(&url.URL{Scheme: "http", Host: ProviderName + ":" + ProviderPort})
			request.Out.Host = request.In.Host
			request.SetXForwarded()
		},
		ErrorLog: server.ConnectionLog(log),
	}
	keys := &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(&url.URL{Scheme: "https", Host: PlatformHost})
		},
		Transport: &http.Transport{TLSClientConfig: trust, ForceAttemptHTTP2: true},
		ErrorLog:  server.ConnectionLog(log),
	}
	listener, err := net.Listen("tcp", ":443") //nolint:gosec // its container has only the networks it needs
	if err != nil {
		return err
	}
	inner := http.NewServeMux()
	inner.Handle(keysRequest, keys)
	plain := &http.Server{
		Addr: ":" + innerPort, Handler: inner, ReadHeaderTimeout: headerWait, ErrorLog: server.ConnectionLog(log),
	}
	ctx, stop := context.WithCancel(ctx)
	ended := make(chan error, 1)
	go func() {
		defer stop()
		ended <- plain.ListenAndServe()
	}()
	err = errors.Join(server.Listen(ctx, listener, own, provider, log), plain.Close())
	if inside := <-ended; !errors.Is(inside, http.ErrServerClosed) {
		err = errors.Join(err, inside)
	}
	return err
}

// Supplier answers until the context ends as those from whom the operator buys services: the
// time-stamping authority for the checkpoints of K13.
func Supplier(ctx context.Context, directory string) error {
	own, ownErr := shown(directory)
	signer, signerErr := issued(directory, stampsFile)
	if err := errors.Join(ownErr, signerErr); err != nil {
		return err
	}
	stamps, err := timestamptest.With(signer)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", ":443") //nolint:gosec // its container has only the networks it needs
	if err != nil {
		return err
	}
	hosts := http.NewServeMux()
	hosts.Handle(StampHost+"/", stamps)
	return server.Listen(ctx, listener, own, hosts, slog.New(slog.NewJSONHandler(os.Stderr, nil)))
}

// Door is what the outer edge of K01 lets through to one unit.
type Door struct {
	// Requests are the requests, as net/http writes them, Address and Transport the way to the unit.
	Requests  []string
	Address   string
	Transport http.RoundTripper
}

// What the outer edge lets through: people who sign in, and the identity provider that needs the keys of
// K02 for that; and the identity provider that brings its people.
var (
	SigningIn = []string{"GET /v1/authorize", "GET /v1/callback/", keysRequest}
	Bringing  = []string{"/scim/v2/"}
)

// Edge answers as the outer edge of K01 until the context ends, as far as people have to sign in. It goes
// when K01 is there.
func Edge(ctx context.Context, directory string, doors []Door) error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	own, ownErr := shown(directory)
	inside, insideErr := waysThrough(doors, log)
	if err := errors.Join(ownErr, insideErr); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", ":443") //nolint:gosec // its container has only the networks it needs
	if err != nil {
		return err
	}
	return server.Listen(ctx, listener, own, inside, log)
}

// waysThrough passes every request on to the unit whose door is open for it. Every other one ends here.
func waysThrough(doors []Door, log *slog.Logger) (http.Handler, error) {
	ways := http.NewServeMux()
	for _, each := range doors {
		target, err := url.Parse(each.Address)
		if err != nil {
			return nil, err
		}
		through := &httputil.ReverseProxy{
			Rewrite:   func(request *httputil.ProxyRequest) { request.SetURL(target) },
			Transport: each.Transport, ErrorLog: server.ConnectionLog(log),
		}
		for _, request := range each.Requests {
			ways.Handle(request, through)
		}
	}
	return ways, nil
}
