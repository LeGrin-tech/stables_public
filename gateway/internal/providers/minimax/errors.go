package minimax

import (
	"encoding/json"
	"fmt"
)

// SECTION: base_resp error handling

// baseResp is the MiniMax error envelope included in HTTP 200 responses.
type baseResp struct {
	StatusCode interface{} `json:"status_code"` // int or empty string
	StatusMsg  string      `json:"status_msg"`
}

// checkBaseResp inspects the MiniMax base_resp field in the response body.
// Returns a non-nil error if the status_code signals a problem.
func checkBaseResp(body []byte) error {
	var envelope struct {
		BaseResp *baseResp `json:"base_resp"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.BaseResp == nil {
		return nil
	}

	br := envelope.BaseResp

	// status_code may be an int or an empty string — normalise to int
	var code int
	switch v := br.StatusCode.(type) {
	case float64:
		code = int(v)
	case string:
		if v == "" || v == "0" {
			return nil
		}
		return fmt.Errorf("minimax base_resp error: %s", v)
	}

	if code == 0 {
		return nil
	}

	switch code {
	case 1004:
		return fmt.Errorf("minimax auth error (1004): %s", br.StatusMsg)
	case 1008:
		return fmt.Errorf("minimax quota exhausted (1008): %s", br.StatusMsg)
	case 1002:
		return fmt.Errorf("minimax rate limit (1002): %s", br.StatusMsg)
	default:
		return fmt.Errorf("minimax upstream error (%d): %s", code, br.StatusMsg)
	}
}
