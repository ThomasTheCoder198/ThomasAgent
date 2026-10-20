package dto

// SteerRequest is the body of POST /runs/{runId}/steer (core.v1.yaml SteerRequest).
type SteerRequest struct {
	Text string `json:"text"`
}

// SteerAccepted is its `data`: the text is queued, not yet read by the run.
type SteerAccepted struct {
	Queued bool `json:"queued"`
}
