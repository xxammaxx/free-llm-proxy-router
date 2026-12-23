package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponsesSharesModelApproval(t *testing.T) {
	f := newGateFixture(t, false, nil)
	rec := httptest.NewRecorder()
	f.srv.handleResponses(rec, httptest.NewRequest(http.MethodPost, "/v1/responses",
		strings.NewReader(`{"model":"auto","input":"hello","stream":true,"store":false}`)))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "no_approved_models") || f.calls.Load() != 0 {
		t.Fatalf("Responses did not enforce approval: %d %s", rec.Code, rec.Body.String())
	}
}

func TestResponsesTranslatesChatText(t *testing.T) {
	f := newGateFixture(t, true, nil)
	for _, test := range []struct {
		input string
		want  []string
	}{
		{`{"model":"auto","input":"hello"}`, []string{`"object":"response"`, `"type":"output_text"`, `"text":"ok"`}},
		{`{"model":"auto","input":"hello","stream":true}`, []string{"response.created", "response.output_text.delta", "response.completed"}},
	} {
		rec := httptest.NewRecorder()
		f.srv.handleResponses(rec, httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(test.input)))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		for _, want := range test.want {
			if !strings.Contains(rec.Body.String(), want) {
				t.Fatalf("missing %q: %s", want, rec.Body.String())
			}
		}
	}
}

func TestResponsesConvertsStreamedFunction(t *testing.T) {
	rec := httptest.NewRecorder()
	w := &responsesWriter{w: rec, stream: true, model: "test", message: -1,
		calls: make(map[int]int), arguments: make(map[int]*strings.Builder)}
	frames := []string{
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"record","arguments":"{\"value\":"}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"42}"}}]},"finish_reason":"tool_calls"}]}`,
	}
	for _, frame := range frames {
		if _, err := w.Write([]byte("data: " + frame + "\n\n")); err != nil {
			t.Fatal(err)
		}
	}
	w.finish()
	if body := rec.Body.String(); !strings.Contains(body, "response.function_call_arguments.done") ||
		!strings.Contains(body, `"arguments":"{\"value\":42}"`) || !strings.Contains(body, "response.completed") {
		t.Fatalf("function stream was not assembled: %s", body)
	}
}
