package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
)

// Webhook is the service of requests done by the engine's webhook service
const Webhook = "webhook"

const (
	// FunctionWebhookCall is the function of requests which make a single HTTP request
	FunctionWebhookCall = "call"

	// FunctionWebhookResthook is the function of requests which post a payload to each subscriber of a resthook
	FunctionWebhookResthook = "resthook"
)

// WebhookCallParams are the params of a request to make a single HTTP request
type WebhookCallParams struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// WebhookResthookParams are the params of a request to post a payload to each subscriber of a resthook
type WebhookResthookParams struct {
	URLs    []string `json:"urls"`
	Payload string   `json:"payload"`
}

// WebhookResult is the result of a single HTTP request. Its trace is nil if no request could be made. A response
// which exceeded the size limit has an error with the code events.WarningCodeWebhookResponseSize.
type WebhookResult struct {
	Trace *Trace              `json:"trace,omitempty"`
	Error *flows.ServiceError `json:"error,omitempty"`
}

// WebhookResthookResult is the result of posting to the subscribers of a resthook. If posting to a subscriber
// couldn't be attempted, the error says why and no later subscribers were posted to.
type WebhookResthookResult struct {
	Calls []*WebhookResult    `json:"calls"`
	Error *flows.ServiceError `json:"error,omitempty"`
}

// Trace is an HTTP trace in a form which can be stored and read back
type Trace struct {
	Method       string         `json:"method"`
	URL          string         `json:"url"`
	RequestTrace []byte         `json:"request_trace"`
	Response     *TraceResponse `json:"response,omitempty"`
	StartTime    time.Time      `json:"start_time"`
	EndTime      time.Time      `json:"end_time"`
	Retries      int            `json:"retries,omitempty"`
}

// TraceResponse is the response part of a trace. A nil body means it was discarded rather than empty.
type TraceResponse struct {
	StatusCode    int         `json:"status_code"`
	Header        http.Header `json:"header,omitempty"`
	ContentLength int64       `json:"content_length"`
	Trace         []byte      `json:"trace"`
	Body          []byte      `json:"body"`
}

// NewTrace creates a new trace from an HTTP trace
func NewTrace(t *httpx.Trace) *Trace {
	tr := &Trace{
		Method:       t.Request.Method,
		URL:          t.Request.URL.String(),
		RequestTrace: t.RequestTrace,
		StartTime:    t.StartTime,
		EndTime:      t.EndTime,
		Retries:      t.Retries,
	}
	if t.Response != nil {
		tr.Response = &TraceResponse{
			StatusCode:    t.Response.StatusCode,
			Header:        t.Response.Header,
			ContentLength: t.Response.ContentLength,
			Trace:         t.ResponseTrace,
			Body:          t.ResponseBody,
		}
	}
	return tr
}

// HTTP converts this trace back to an HTTP trace
func (t *Trace) HTTP() *httpx.Trace {
	u, _ := url.Parse(t.URL)

	ht := &httpx.Trace{
		Request:      &http.Request{Method: t.Method, URL: u, Header: http.Header{}},
		RequestTrace: t.RequestTrace,
		StartTime:    t.StartTime,
		EndTime:      t.EndTime,
		Retries:      t.Retries,
	}
	if t.Response != nil {
		ht.Response = &http.Response{StatusCode: t.Response.StatusCode, Header: t.Response.Header, ContentLength: t.Response.ContentLength}
		ht.ResponseTrace = t.Response.Trace
		ht.ResponseBody = t.Response.Body
	}
	return ht
}

// NewWebhookCall creates a request to make a single HTTP request
func NewWebhookCall(method, url string, headers map[string]string, body string) *flows.ServiceRequest {
	params := &WebhookCallParams{Method: method, URL: url, Headers: headers, Body: body}

	return &flows.ServiceRequest{Service: Webhook, Function: FunctionWebhookCall, Params: jsonx.MustMarshal(params)}
}

// NewWebhookResthook creates a request to post the given payload to each of the given subscriber URLs
func NewWebhookResthook(urls []string, payload string) *flows.ServiceRequest {
	params := &WebhookResthookParams{URLs: urls, Payload: payload}

	return &flows.ServiceRequest{Service: Webhook, Function: FunctionWebhookResthook, Params: jsonx.MustMarshal(params)}
}

// ReadWebhookCall reads the result of a request to make a single HTTP request
func ReadWebhookCall(response *flows.ServiceResponse) (*WebhookResult, error) {
	return readResult(response, &WebhookResult{})
}

// ReadWebhookResthook reads the result of a request to post to the subscribers of a resthook
func ReadWebhookResthook(response *flows.ServiceResponse) (*WebhookResthookResult, error) {
	return readResult(response, &WebhookResthookResult{})
}

// NewWebhookClient returns a client which does webhook requests with the given webhook service
func NewWebhookClient(svc flows.WebhookService) flows.ServiceClient {
	return &webhookClient{svc: svc}
}

type webhookClient struct {
	svc flows.WebhookService
}

func (c *webhookClient) Do(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
	switch function {
	case FunctionWebhookCall:
		p, err := readParams(params, &WebhookCallParams{})
		if err != nil {
			return nil, err
		}

		req, err := httpx.NewRequest(ctx, p.Method, p.URL, strings.NewReader(p.Body), p.Headers)
		if err != nil {
			return nil, err
		}

		return jsonx.Marshal(c.call(req))

	case FunctionWebhookResthook:
		p, err := readParams(params, &WebhookResthookParams{})
		if err != nil {
			return nil, err
		}

		result := &WebhookResthookResult{Calls: make([]*WebhookResult, 0, len(p.URLs))}

		for _, u := range p.URLs {
			req, err := http.NewRequestWithContext(ctx, "POST", u, strings.NewReader(p.Payload))
			if err != nil {
				result.Error = flows.AsServiceError(err)
				break
			}

			req.Header.Add("Content-Type", "application/json")

			result.Calls = append(result.Calls, c.call(req))
		}

		return jsonx.Marshal(result)
	}

	return nil, fmt.Errorf("no such function %s", function)
}

func (c *webhookClient) call(req *http.Request) *WebhookResult {
	result := &WebhookResult{}

	trace, err := c.svc.Call(req)
	if trace != nil {
		result.Trace = NewTrace(trace)
	}
	if errors.Is(err, httpx.ErrResponseSize) {
		result.Error = flows.NewServiceError(err.Error(), events.WarningCodeWebhookResponseSize)
	} else if err != nil {
		result.Error = flows.AsServiceError(err)
	}
	return result
}
