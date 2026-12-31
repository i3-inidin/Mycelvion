// What the nodes ask each other beside the messages of raft: commands for the leader, how far the log
// is, and what a node knows of a cluster.

package replica

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k14-halt/src/domain/halts"
)

const (
	pathStanding = "/standing"
	pathProgress = "/progress"
	pathCommands = "/commands"

	// maxMessage bounds a question and its answer. A command is some kilobytes long.
	maxMessage = 256 << 10
	// maxReason bounds what is read of the reason why a node does not answer a question.
	maxReason = 1 << 10

	readTime  = 5 * time.Second
	writeTime = 10 * time.Second
	idleTime  = 90 * time.Second
)

// standing is what a node knows of a cluster.
type standing struct {
	// Data says that the node has the data of a cluster.
	Data bool `json:"data"`
	// Permission is the name of the cluster that the node may form, or nothing.
	Permission string `json:"permission,omitzero"`
}

// progress is how far the log of a cluster is.
type progress struct {
	Cluster  string `json:"cluster"`
	Position uint64 `json:"position"`
}

// peers are the nodes by their names, as places to ask.
type peers struct {
	client *http.Client
	nodes  map[string]string
}

// newPeers returns the way to the other nodes.
func newPeers(own Own, nodes map[string]string) *peers {
	transport := own.Identity.Transport(own.Identity.Name().Component)
	return &peers{client: &http.Client{Transport: transport}, nodes: nodes}
}

// ask sends a question to a node; a nil question is one without content. The path names the node, so
// that another one at the same address does not answer for it.
func (p *peers) ask(ctx context.Context, node, path string, question, answer any) error {
	method, body := http.MethodGet, []byte(nil)
	if question != nil {
		text, err := json.Marshal(question)
		if err != nil {
			return fmt.Errorf("encode a question to node %s: %w", node, err)
		}
		method, body = http.MethodPost, text
	}
	address := "https://" + p.nodes[node] + "/" + node + path
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("ask node %s: %w", node, err)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return fmt.Errorf("ask node %s: %w", node, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		reason, _ := io.ReadAll(io.LimitReader(response.Body, maxReason))
		return fmt.Errorf("node %s answers %d: %s", node, response.StatusCode, bytes.TrimSpace(reason))
	}
	if err := json.UnmarshalRead(io.LimitReader(response.Body, maxMessage), answer); err != nil {
		return fmt.Errorf("answer of node %s: %w", node, err)
	}
	return nil
}

// newAnswers returns the server for the questions of other nodes.
func (n *Node) newAnswers() *http.Server {
	routes, own := http.NewServeMux(), "/"+n.settings.Node
	routes.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "this is node "+n.settings.Node, http.StatusMisdirectedRequest)
	})
	routes.HandleFunc("GET "+own+pathStanding, answering(func(*http.Request) (standing, error) {
		return n.standing(), nil
	}))
	routes.HandleFunc("GET "+own+pathProgress, answering(func(r *http.Request) (progress, error) {
		return n.verify(r.Context())
	}))
	routes.HandleFunc("POST "+own+pathCommands, answering(func(r *http.Request) (applied, error) {
		var command halts.Command
		if err := json.UnmarshalRead(r.Body, &command, json.RejectUnknownMembers(true)); err != nil {
			return applied{}, fmt.Errorf("read the command: %w", err)
		}
		return n.write(r.Context(), command)
	}))
	return &http.Server{
		Handler:           http.MaxBytesHandler(routes, maxMessage),
		ReadHeaderTimeout: readTime, ReadTimeout: readTime, WriteTimeout: writeTime, IdleTimeout: idleTime,
		ErrorLog: slog.NewLogLogger(n.log.Handler(), slog.LevelWarn),
	}
}

// answering makes a handler of a function. An error says that this node cannot answer; the node that
// asked decides whether it asks again.
func answering[T any](find func(*http.Request) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		found, err := find(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.MarshalWrite(w, found) // without an answer the other node asks again
	}
}
