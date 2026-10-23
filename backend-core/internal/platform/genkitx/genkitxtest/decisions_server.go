package genkitxtest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

const (
	decisionInputTokens  = 5
	decisionOutputTokens = 1
)

// DecisionsServer answers System One requests (`POST /api/alpha/decisions` for OpenRouter) with scripted answers:
// one map per request, keyed by question id.
type DecisionsServer struct {
	URL      string
	mu       sync.Mutex
	answers  []map[string]any
	requests []Request
	status   int
	hold     time.Duration
	cost     *float64
	hook     RequestHook
}

func NewDecisionsServer(t testing.TB, answers ...map[string]any) *DecisionsServer {
	t.Helper()
	s := &DecisionsServer{answers: answers}
	server := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

func (s *DecisionsServer) Push(answers ...map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, answers...)
}

// Fail makes every later request answer status.
func (s *DecisionsServer) Fail(status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

// ReportCost makes every later answer carry usage.cost, as OpenRouter's Decisions API does.
func (s *DecisionsServer) ReportCost(usd float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cost = &usd
}

// Hold makes every later request wait first (it gives up as soon as the client does), for timeout and Stop tests.
func (s *DecisionsServer) Hold(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hold = d
}

// OnRequest makes every later request run hook first, as OpenAIServer.OnRequest does.
func (s *DecisionsServer) OnRequest(hook RequestHook) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = hook
}

func (s *DecisionsServer) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// decisionPlan is what one request will be answered with: the state read under the lock.
type decisionPlan struct {
	req     Request
	status  int
	hold    time.Duration
	cost    *float64
	hook    RequestHook
	answers map[string]any
}

func (s *DecisionsServer) next(r *http.Request, body map[string]any) decisionPlan {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := Request{Path: r.URL.Path, Header: r.Header.Clone(), Body: body}
	s.requests = append(s.requests, req)
	plan := decisionPlan{req: req, status: s.status, hold: s.hold, cost: s.cost, hook: s.hook}
	if plan.status == 0 && len(s.answers) > 0 {
		plan.answers, s.answers = s.answers[0], s.answers[1:]
	}
	return plan
}

func (s *DecisionsServer) serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	body := map[string]any{}
	_ = json.Unmarshal(raw, &body)
	plan := s.next(r, body)
	status, hold, cost, hook, answers, req := plan.status, plan.hold, plan.cost, plan.hook, plan.answers, plan.req
	if hook != nil {
		hook(r.Context(), req)
	}
	if hold > 0 {
		select {
		case <-time.After(hold):
		case <-r.Context().Done():
			return
		}
	}
	if status != 0 || answers == nil {
		if status == 0 {
			status = http.StatusInternalServerError
		}
		writeError(w, status)
		return
	}
	usage := map[string]any{"input_tokens": decisionInputTokens, "output_tokens": decisionOutputTokens}
	if cost != nil {
		usage["cost"] = *cost
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"model": body["model"], "answers": answers, "usage": usage})
}
