package requests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/goflow/flows"
)

func init() {
	registerType(TypeWebhookCall, func() flows.ServiceRequest { return &WebhookCall{} })
	registerType(TypeResthookCall, func() flows.ServiceRequest { return &ResthookCall{} })
}

// TypeWebhookCall is the type of a request to make a single HTTP request
const TypeWebhookCall string = "webhook_call"

// WebhookCall is a request to make a single HTTP request. Its result is a *WebhookCallResult.
type WebhookCall struct {
	baseRequest

	Method  string            `json:"method" validate:"required"`
	URL     string            `json:"url"    validate:"required"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// NewWebhookCall creates a new request to make a single HTTP request
func NewWebhookCall(method, url string, headers map[string]string, body string) *WebhookCall {
	return &WebhookCall{baseRequest: newBaseRequest(TypeWebhookCall), Method: method, URL: url, Headers: headers, Body: body}
}

// Do does this request with the webhook service
func (r *WebhookCall) Do(ctx context.Context, svcs flows.Services, sa flows.SessionAssets) (any, error) {
	svc, err := svcs.Webhook(sa)
	if err != nil {
		return nil, err
	}

	req, err := httpx.NewRequest(ctx, r.Method, r.URL, strings.NewReader(r.Body), r.Headers)
	if err != nil {
		return nil, err
	}

	return callWebhook(svc, req), nil
}

// ReadResult reads the result of a response to this request
func (r *WebhookCall) ReadResult(data json.RawMessage) (any, error) {
	return readResult[WebhookCallResult](data)
}

// TypeResthookCall is the type of a request to post a payload to each subscriber of a resthook
const TypeResthookCall string = "resthook_call"

// ResthookCall is a request to post a payload to each subscriber of a resthook. Its result is a
// *ResthookCallResult.
type ResthookCall struct {
	baseRequest

	URLs    []string `json:"urls"    validate:"required,min=1"`
	Payload string   `json:"payload"`
}

// ResthookCallResult is the result of posting to the subscribers of a resthook, with a call for each subscriber
type ResthookCallResult struct {
	Calls []*WebhookCallResult `json:"calls"`
}

// NewResthookCall creates a new request to post the given payload to each of the given subscriber URLs
func NewResthookCall(urls []string, payload string) *ResthookCall {
	return &ResthookCall{baseRequest: newBaseRequest(TypeResthookCall), URLs: urls, Payload: payload}
}

// Do does this request with the webhook service
func (r *ResthookCall) Do(ctx context.Context, svcs flows.Services, sa flows.SessionAssets) (any, error) {
	svc, err := svcs.Webhook(sa)
	if err != nil {
		return nil, err
	}

	result := &ResthookCallResult{Calls: make([]*WebhookCallResult, 0, len(r.URLs))}

	for _, u := range r.URLs {
		req, err := http.NewRequestWithContext(ctx, "POST", u, strings.NewReader(r.Payload))
		if err != nil {
			result.Calls = append(result.Calls, &WebhookCallResult{Error: flows.AsServiceError(err)})
			continue
		}

		req.Header.Add("Content-Type", "application/json")

		result.Calls = append(result.Calls, callWebhook(svc, req))
	}

	return result, nil
}

// ReadResult reads the result of a response to this request
func (r *ResthookCall) ReadResult(data json.RawMessage) (any, error) {
	return readResult[ResthookCallResult](data)
}

// WebhookCallResult is the result of a single HTTP request. Its trace is nil if no request could be made.
type WebhookCallResult struct {
	Trace *Trace              `json:"trace,omitempty"`
	Error *flows.ServiceError `json:"error,omitempty"`

	// the size limit which the response exceeded, in which case its body was discarded
	ResponseLimit int `json:"response_limit,omitempty"`
}

// Failed returns whether this call failed, whether or not it got a response
func (r *WebhookCallResult) Failed() bool { return r.Error != nil || r.ResponseLimit > 0 }

// calls the given HTTP request with the given webhook service
func callWebhook(svc flows.WebhookService, req *http.Request) *WebhookCallResult {
	result := &WebhookCallResult{}

	trace, err := svc.Call(req)
	if trace != nil {
		result.Trace = NewTrace(trace)
	}

	var sizeErr *flows.WebhookResponseSizeError
	if errors.As(err, &sizeErr) {
		result.ResponseLimit = sizeErr.Limit
	} else if err != nil {
		result.Error = flows.AsServiceError(err)
	}
	return result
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
