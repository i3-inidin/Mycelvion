// The programs of the outside world. Each runs in a container of its own, from the program of the stand
// itself.

package outside

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-checkpoint/timestamp/timestamptest"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-standins/models"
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
	// keysPath is where K01 passes on the keys of K02.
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

// Supplier answers until the context ends as those from whom the operator buys services: the
// time-stamping authority for the checkpoints of K13, the ERP system behind the guardian K20, and a provider of
// models.
func Supplier(ctx context.Context, directory string) error {
	own, ownErr := shown(directory)
	signer, signerErr := issued(directory, stampsFile)
	access, accessErr := Access(directory)
	credential, credentialErr := fs.ReadFile(os.DirFS(directory), modelsFile)
	if err := errors.Join(ownErr, signerErr, accessErr, credentialErr); err != nil {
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
	hosts.Handle(ToolHost+"/", newERP(access))
	provider := models.New(string(credential))
	provider.Teach(Reader, respond)
	hosts.Handle(ModelsHost+"/", provider)
	return server.Listen(ctx, listener, own, hosts, slog.New(slog.NewJSONHandler(os.Stderr, nil)))
}
