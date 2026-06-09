package minimax

import (
	"encoding/json"
)

// SECTION: temperature clamping

// clampTemperature parses the request body, clamps temperature to (0.0, 1.0],
// and returns the modified body. If temperature is absent or already valid, body is returned unchanged.
func clampTemperature(body []byte) ([]byte, error) {
	var req map[string]json.RawMessage
	if err := json.Unmarshal(body, &req); err != nil {
		return body, nil // not JSON or not an object — pass through unchanged
	}

	raw, ok := req["temperature"]
	if !ok {
		return body, nil // no temperature field — nothing to clamp
	}

	var t float64
	if err := json.Unmarshal(raw, &t); err != nil {
		return body, nil // non-numeric temperature — pass through
	}

	var clamped float64
	switch {
	case t <= 0:
		clamped = 0.01
	case t > 1.0:
		clamped = 1.0
	default:
		return body, nil // already in (0.0, 1.0] — no change needed
	}

	clamped = roundTo2(clamped)
	clampedRaw, err := json.Marshal(clamped)
	if err != nil {
		return body, nil
	}
	req["temperature"] = clampedRaw

	modified, err := json.Marshal(req)
	if err != nil {
		return body, nil
	}
	return modified, nil
}

func roundTo2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

// extractRequestModel gets the model from the request body.
func extractRequestModel(body []byte) (string, bool) {
	var req struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &req) != nil {
		return "", false
	}
	return req.Model, req.Model != ""
}
