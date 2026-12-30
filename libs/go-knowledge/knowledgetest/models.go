// The model gateway: a stand-in for K10 that keeps its contract. Its only model knows words and nothing
// else, so that the same text always has the same vector.

package knowledgetest

import (
	"context"
	"hash/crc32"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/embedding"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	// Model is the only model of the stand-in.
	Model = "test/words-1"
	// Dimensions is how many numbers its vectors have.
	Dimensions = 512
)

// meaning has words that mean the same as another one. The model finds a passage about trips for a
// question about journeys; an index of words does not.
var meaning = map[string]string{"journeys": "trips", "gratis": "free", "automobile": "car"}

// Models is the stand-in for K10.
type Models struct {
	// Settings lead a unit to the stand-in.
	Settings map[string]string

	catalogue *problem.Catalogue
	mu        sync.Mutex
	asked     []Asked
	refused   []string
	failure   string
}

// Asked is a request for vectors as the gateway got it.
type Asked struct {
	Call  callctx.Call
	Model string
	Class string
	Texts []string
}

// StartModels starts the stand-in. It has vectors for texts of every class until a test says otherwise.
func StartModels(t *testing.T, kernel *trusttest.Kernel) *Models {
	t.Helper()
	models := &Models{catalogue: servicetest.Catalogue(t, "k10")}
	address := kernel.Serve("k10", server.Settings{
		Catalogue: models.catalogue, Verifier: kernel.Issuer.Verifier("k10"),
		Provided: []server.Provided{{
			Contract: embedding.Contract, Handlers: server.Handlers{"embed": models.embed},
		}},
	})
	models.Settings = map[string]string{"K10_ADDRESS": address}
	return models
}

// Refuse says for which classes there is no model from now on.
func (m *Models) Refuse(classes ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refused = classes
}

// Fail lets every request fail for this reason, e.g. unavailable.provider. An empty one ends that.
func (m *Models) Fail(reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failure = reason
}

// Asked returns the requests that came, also those that were refused.
func (m *Models) Asked() []Asked {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.asked)
}

// embed answers a request for vectors.
func (m *Models) embed(_ context.Context, request *server.Request) (*server.Answer, error) {
	var body struct {
		Inputs    []string `json:"inputs"`
		DataClass string   `json:"data_class"`
		Model     string   `json:"model"`
	}
	if err := request.Decode(&body); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, Asked{request.Call, body.Model, body.DataClass, body.Inputs})
	switch {
	case m.failure != "":
		return nil, m.catalogue.New(m.failure)
	case slices.Contains(m.refused, body.DataClass) || (body.Model != "" && body.Model != Model):
		return nil, m.catalogue.New("forbidden.denied")
	}
	vectors := make([][]float32, len(body.Inputs))
	for index, text := range body.Inputs {
		vectors[index] = VectorOf(text)
	}
	return server.JSON(http.StatusOK, map[string]any{
		"model": Model, "provider": "test", "dimensions": Dimensions, "vectors": vectors,
		"usage":    map[string]any{"input_tokens": len(body.Inputs), "output_tokens": 0, "cost_cents": 0},
		"evidence": wire.EvidenceRef{Sequence: uint64(len(m.asked)), Hash: wire.SHA256(nil)},
	}), nil
}

// VectorOf returns the vector of a text. Every word has its place in it. The last place is never empty, so
// that a text without words has a direction as well.
func VectorOf(text string) []float32 {
	made := make([]float32, Dimensions)
	made[Dimensions-1] = 0.1
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(sign rune) bool {
		return !unicode.IsLetter(sign) && !unicode.IsNumber(sign)
	}) {
		if other, known := meaning[word]; known {
			word = other
		}
		made[crc32.ChecksumIEEE([]byte(word))%(Dimensions-1)]++
	}
	return made
}
