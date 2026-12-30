// The two programs of the outside world. Each runs in a container of its own, from the program of the
// stand itself.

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
	// keysPath is where the outer edge of K01 shows the keys of K02.
	keysPath = "/v1/client-keys"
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
	inner.Handle("GET "+keysPath, keys)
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

// Edge answers as the outer edge of K01 until the context ends, as far as signing in needs it: it lets
// browsers and the identity provider through to K02. The transport is the one of K01, inside the
// address of K02. It goes when K01 is there.
func Edge(ctx context.Context, directory string, transport http.RoundTripper, inside string) error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	own, ownErr := shown(directory)
	target, targetErr := url.Parse(inside)
	if err := errors.Join(ownErr, targetErr); err != nil {
		return err
	}
	through := &httputil.ReverseProxy{
		Rewrite:   func(request *httputil.ProxyRequest) { request.SetURL(target) },
		Transport: transport, ErrorLog: server.ConnectionLog(log),
	}
	doors := http.NewServeMux()
	for _, path := range []string{"/v1/authorize", "/v1/callback/", keysPath} {
		doors.Handle("GET "+path, through)
	}
	listener, err := net.Listen("tcp", ":443") //nolint:gosec // its container has only the networks it needs
	if err != nil {
		return err
	}
	return server.Listen(ctx, listener, own, doors, log)
}
