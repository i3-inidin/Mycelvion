// One TLS connection with the settings every component uses: 1.3, X25519MLKEM768, ML-DSA-65.

package main

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"
)

// peerName is the name in the certificate of every server in these tests.
const peerName = "peer.test"

// limit ends a connection that hangs, so that a test fails instead of waiting.
const limit = 20 * time.Second

// report says what a connection used; the test compares it with what the other side saw.
type report struct {
	Version   string `json:"version"`
	Group     string `json:"group"`
	Peer      string `json:"peer"`
	Signature string `json:"signature"`
}

// settings reads the authority and the certificate of one role: server or client.
func settings(directory *os.Root, role string) (*tls.Config, error) {
	authority, err := directory.ReadFile("authority.pem")
	if err != nil {
		return nil, fmt.Errorf("read authority: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(authority) {
		return nil, errors.New("authority is not a certificate")
	}
	certificate, errCertificate := directory.ReadFile(role + ".pem")
	key, errKey := directory.ReadFile(role + ".key")
	if err := errors.Join(errCertificate, errKey); err != nil {
		return nil, fmt.Errorf("read certificate: %w", err)
	}
	pair, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		return nil, fmt.Errorf("use certificate: %w", err)
	}
	return &tls.Config{
		MinVersion:       tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		Certificates:     []tls.Certificate{pair},
		RootCAs:          pool,
		ClientCAs:        pool,
		ClientAuth:       tls.RequireAndVerifyClientCert,
		ServerName:       peerName,
	}, nil
}

// serve prints its address, accepts one connection, returns the line it reads, and reports.
func serve(directory *os.Root, output io.Writer) error {
	config, err := settings(directory, "server")
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer func() { _ = listener.Close() }()
	if _, err := fmt.Fprintln(output, listener.Addr()); err != nil {
		return fmt.Errorf("print address: %w", err)
	}
	accepted, err := listener.Accept()
	if err != nil {
		return fmt.Errorf("accept: %w", err)
	}
	connection := tls.Server(accepted, config)
	defer func() { _ = connection.Close() }()
	if err := connection.SetDeadline(time.Now().Add(limit)); err != nil {
		return fmt.Errorf("set deadline: %w", err)
	}
	line, err := bufio.NewReader(connection).ReadString('\n')
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if _, err := io.WriteString(connection, line); err != nil {
		return fmt.Errorf("answer: %w", err)
	}
	return describe(connection, output)
}

// dial opens one connection, sends a line, expects it back, and reports.
func dial(directory *os.Root, address string, output io.Writer) error {
	config, err := settings(directory, "client")
	if err != nil {
		return err
	}
	dialer := &tls.Dialer{NetDialer: &net.Dialer{Timeout: limit}, Config: config}
	opened, err := dialer.Dial("tcp", address)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer func() { _ = opened.Close() }()
	connection, isTLS := opened.(*tls.Conn)
	if !isTLS {
		return errors.New("connection is not TLS")
	}
	if err := connection.SetDeadline(time.Now().Add(limit)); err != nil {
		return fmt.Errorf("set deadline: %w", err)
	}
	const greeting = "greetings from go\n"
	if _, err := io.WriteString(connection, greeting); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	answer, err := bufio.NewReader(connection).ReadString('\n')
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if answer != greeting {
		return fmt.Errorf("got %.80q back", answer)
	}
	return describe(connection, output)
}

// describe prints what the connection used.
func describe(connection *tls.Conn, output io.Writer) error {
	state := connection.ConnectionState()
	peer := state.PeerCertificates[0]
	return json.MarshalWrite(output, report{
		Version:   tls.VersionName(state.Version),
		Group:     state.CurveID.String(),
		Peer:      peer.DNSNames[0],
		Signature: peer.SignatureAlgorithm.String(),
	})
}
