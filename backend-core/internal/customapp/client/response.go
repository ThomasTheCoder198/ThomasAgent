package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	// thomasKey holds the App's hints for core; it never reaches the UI part (R18).
	thomasKey      = "_thomas"
	modelOutputKey = "modelOutput"

	// The App's error code and message are untrusted text that reaches the model and the Tools page.
	appMessageMaxRunes = 500
	appCodeMaxRunes    = 64
	unknownAppCode     = "UNKNOWN"

	detailAppCode    = "appCode"
	detailAppMessage = "appMessage"

	reasonContentType = "content_type"
	reasonNotJSON     = "not_json"
	reasonNotObject   = "not_object"
	reasonTooLarge    = "too_large"
	reasonStatus      = "status"

	jsonObjectStart = '{'
	jsonStringStart = '"'
)

func invalidResponse(reason string) *errors.AppError {
	return errors.ErrAppResponseInvalid.WithDetails(map[string]any{detailReason: reason})
}

// successOutcome reads a 2xx answer: JSON object only, at most MaxResponseBytes (one more byte is read to tell), and
// never retried when it is invalid.
func (c *AppClient) successOutcome(ctx context.Context, res *http.Response) outcome {
	if !isJSONMediaType(res.Header.Get(httpx.HeaderContentType)) {
		return terminal(invalidResponse(reasonContentType))
	}
	if res.ContentLength > c.cfg.MaxResponseBytes {
		return terminal(invalidResponse(reasonTooLarge))
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, c.cfg.MaxResponseBytes+1))
	if err != nil {
		// The request was written and the answer broke off: the App may have acted.
		return transportOutcome(ctx, err, true)
	}
	if int64(len(body)) > c.cfg.MaxResponseBytes {
		return terminal(invalidResponse(reasonTooLarge))
	}
	modelOutput, uiOutput, splitErr := splitResult(body)
	if splitErr != nil {
		return terminal(splitErr)
	}
	return outcome{result: AppResult{ModelOutput: modelOutput, UIOutput: uiOutput, Status: res.StatusCode}}
}

// splitResult separates what the model reads from what the UI shows. `_thomas` is for core: `modelOutput` (a string or
// an object) becomes the model's view, the object without `_thomas` is the UI's, and a malformed hint is ignored.
func splitResult(body []byte) (modelOutput, uiOutput json.RawMessage, err *errors.AppError) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil, nil, invalidResponse(reasonNotJSON)
	}
	// "null" and "[…]" are valid JSON that would otherwise decode into an empty map or fail with the wrong reason.
	if trimmed[0] != jsonObjectStart {
		return nil, nil, invalidResponse(reasonNotObject)
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(trimmed, &object) != nil {
		return nil, nil, invalidResponse(reasonNotJSON)
	}
	hints := object[thomasKey]
	delete(object, thomasKey)
	ui, marshalErr := json.Marshal(object)
	if marshalErr != nil {
		return nil, nil, invalidResponse(reasonNotJSON)
	}
	return modelView(hints, ui), ui, nil
}

func modelView(hints json.RawMessage, fallback json.RawMessage) json.RawMessage {
	var parsed map[string]json.RawMessage
	if json.Unmarshal(hints, &parsed) != nil {
		return fallback
	}
	candidate := bytes.TrimSpace(parsed[modelOutputKey])
	if len(candidate) > 0 && (candidate[0] == jsonStringStart || candidate[0] == jsonObjectStart) {
		return candidate
	}
	return fallback
}

// toolFailure turns an App's 4xx into APP_TOOL_FAILED with its standard error body ({"error":{"code","message"}}),
// whatever the body really holds: a missing code is UNKNOWN, text is stripped of control characters and cut.
func (c *AppClient) toolFailureOutcome(ctx context.Context, res *http.Response) outcome {
	failure := toolFailure(res.Body, res.StatusCode, c.cfg.MaxErrorBodyBytes)
	if ctx.Err() != nil {
		return terminal(contextFailure(ctx))
	}
	return terminal(failure)
}

func toolFailure(body io.Reader, status int, limit int64) *errors.AppError {
	raw, _ := io.ReadAll(io.LimitReader(body, limit))
	var parsed struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &parsed)
	code := sanitize(parsed.Error.Code, appCodeMaxRunes)
	if code == "" {
		code = unknownAppCode
	}
	return errors.ErrAppToolFailed.WithDetails(map[string]any{
		detailAppCode: code, detailAppMessage: sanitize(parsed.Error.Message, appMessageMaxRunes), detailStatus: status,
	})
}

func sanitize(value string, maxRunes int) string {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(value, ""))
	if utf8.RuneCountInString(cleaned) <= maxRunes {
		return cleaned
	}
	return string([]rune(cleaned)[:maxRunes])
}

func isJSONMediaType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == httpx.MediaTypeJSON
}
