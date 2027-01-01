// How a tool is reached.

package installation

// Way is how to reach a tool.
type Way struct {
	// Adapter is the unit that reaches it, by the name in its certificate.
	Adapter string
	// Tool is the ID of the tool, and Version the declared one.
	Tool    string
	Version string
	// Endpoint is that of the guardian, if there is one. Guardian is its name.
	Endpoint string
	Guardian string
	// IdempotencyHeader and CorrelationField are where the tool takes the key and the correlation value.
	IdempotencyHeader string
	CorrelationField  string
}

// WayTo returns the way to a tool, with what its manifest says and what the operator has configured.
func WayTo(tool Tool, version string, manifest Manifest) Way {
	way := Way{
		Adapter: tool.Adapter, Tool: tool.ID, Version: version, Endpoint: manifest.Endpoint,
		IdempotencyHeader: manifest.Outcome.IdempotencyHeader, CorrelationField: manifest.Outcome.CorrelationField,
	}
	if tool.Guardian != nil {
		way.Endpoint, way.Guardian = tool.Guardian.Endpoint, tool.Guardian.Name
	}
	return way
}
