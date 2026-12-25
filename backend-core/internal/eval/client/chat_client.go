package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	authutil "github.com/thomasthecoder198/thomastheragx/backend-core/internal/auth/util"
	convmodel "github.com/thomasthecoder198/thomastheragx/backend-core/internal/conversation/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/errors"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/eval/model"
	"github.com/thomasthecoder198/thomastheragx/backend-core/internal/platform/httpx"
)

const (
	loginPath          = "/api/v1/auth/login"
	chatPathFormat     = "/api/v1/orgs/%s/chat"
	inspectorPathFmt   = "/api/v1/orgs/%s/runs/%s/inspector"
	partTypeText       = "text"
	maxErrorBodyBytes  = 1 << 16
	maxResponseBytes   = 8 << 20
	errUnexpectedBody  = "eval: %s answered %d"
	errUnreadableBody  = "eval: unreadable %s response: %w"
	operationLogin     = "login"
	operationChat      = "chat"
	operationInspector = "inspector"
)

// ChatClient is core's HTTP API seen as a black box (index R5): it logs in once, keeps the session cookie in the
// http.Client's jar and the CSRF token it was given, then posts chat messages and reads the Run Inspector.
type ChatClient struct {
	baseURL string
	http    *http.Client
	csrf    string
	now     func() time.Time
}

// NewChatClient takes the API base URL and a client whose cookie jar keeps the session. Tests inject a client that
// already carries an identity and skip Login.
func NewChatClient(baseURL string, httpClient *http.Client) *ChatClient {
	return &ChatClient{baseURL: baseURL, http: httpClient, now: time.Now}
}

// Login posts the credentials. Neither the credentials nor a response body ever appear in the error.
func (c *ChatClient) Login(ctx context.Context, email, password string) error {
	payload, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		return fmt.Errorf("eval: encode login: %w", err)
	}
	var out struct {
		Data struct {
			CSRFToken string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodPost, loginPath, payload, operationLogin, func(r io.Reader) error {
		return json.NewDecoder(io.LimitReader(r, maxResponseBytes)).Decode(&out)
	}); err != nil {
		return err
	}
	c.csrf = out.Data.CSRFToken
	return nil
}

type chatMessage struct {
	ID    string     `json:"id"`
	Role  string     `json:"role"`
	Parts []chatPart `json:"parts"`
}

type chatPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type chatBody struct {
	ID      string      `json:"id"`
	AgentID string      `json:"agentId"`
	Trigger string      `json:"trigger"`
	Message chatMessage `json:"message"`
}

// Ask posts one user message into the conversation and reads the stream to its finish. The run id comes from the
// stream's first chunk (`start.messageMetadata.runId`): the route has no run id header.
func (c *ChatClient) Ask(ctx context.Context, orgID, agentID string, conversationID uuid.UUID, text string) (model.Turn, error) {
	body, err := json.Marshal(chatBody{ID: conversationID.String(), AgentID: agentID, Trigger: convmodel.TriggerSubmitMessage,
		Message: chatMessage{ID: "u-" + uuid.NewString(), Role: convmodel.RoleUser, Parts: []chatPart{{Type: partTypeText, Text: text}}}})
	if err != nil {
		return model.Turn{}, fmt.Errorf("eval: encode chat request: %w", err)
	}
	start := c.now()
	var turn model.Turn
	if err := c.do(ctx, http.MethodPost, fmt.Sprintf(chatPathFormat, url.PathEscape(orgID)), body, operationChat, func(r io.Reader) error {
		var parseErr error
		turn, parseErr = ParseStream(r)
		return parseErr
	}); err != nil {
		return model.Turn{RunID: turn.RunID}, err
	}
	turn.DurationMs = c.now().Sub(start).Milliseconds()
	if err := c.readInspector(ctx, orgID, &turn); err != nil {
		return model.Turn{}, err
	}
	return turn, nil
}

type inspection struct {
	Data struct {
		Run struct {
			Route string `json:"route"`
		} `json:"run"`
		Steps []struct {
			Kind   string `json:"kind"`
			Detail struct {
				Route      string  `json:"route"`
				Confidence float64 `json:"confidence"`
			} `json:"detail"`
		} `json:"steps"`
	} `json:"data"`
}

// readInspector fills route and confidence from the Run Inspector; the router step carries the confidence.
func (c *ChatClient) readInspector(ctx context.Context, orgID string, turn *model.Turn) error {
	var out inspection
	path := fmt.Sprintf(inspectorPathFmt, url.PathEscape(orgID), turn.RunID)
	if err := c.do(ctx, http.MethodGet, path, nil, operationInspector, func(r io.Reader) error {
		return json.NewDecoder(io.LimitReader(r, maxResponseBytes)).Decode(&out)
	}); err != nil {
		return err
	}
	turn.Route = out.Data.Run.Route
	for _, step := range out.Data.Steps {
		if step.Kind == string(convmodel.StepKindRouter) {
			turn.Confidence = step.Detail.Confidence
			break
		}
	}
	return nil
}

// do sends one request; a non-2xx answer becomes the catalog error its body names, and nothing else of the body.
func (c *ChatClient) do(ctx context.Context, method, path string, body []byte, operation string, read func(io.Reader) error) error {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("eval: build %s request: %w", operation, err)
	}
	if body != nil {
		req.Header.Set(httpx.HeaderContentType, httpx.MediaTypeJSON)
	}
	if method != http.MethodGet && c.csrf != "" {
		req.Header.Set(authutil.CSRFHeader, c.csrf)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("eval: %s request failed: %w", operation, err)
	}
	defer res.Body.Close()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return failureOf(res, operation)
	}
	if err := read(res.Body); err != nil {
		return fmt.Errorf(errUnreadableBody, operation, err)
	}
	return nil
}

func failureOf(res *http.Response, operation string) error {
	raw, _ := io.ReadAll(io.LimitReader(res.Body, maxErrorBodyBytes))
	return failureOfBody(raw, res.StatusCode, operation)
}

// failureOfBody is the catalog error a body names; nothing else of the body is kept, so a message can never leak
// into a log or a report.
func failureOfBody(raw []byte, status int, operation string) error {
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &out) == nil && out.Error.Code != "" {
		if code := errors.CodeFromErrorText(out.Error.Code); code != errors.CodeInternalError || out.Error.Code == string(errors.CodeInternalError) {
			return errors.New(code)
		}
	}
	return fmt.Errorf(errUnexpectedBody, operation, status)
}
