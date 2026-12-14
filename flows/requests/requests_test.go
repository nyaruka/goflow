package requests_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/requests"
	"github.com/nyaruka/goflow/test"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTrace(t *testing.T) {
	u, _ := url.Parse("https://example.com/path?q=1")
	start := time.Date(2025, 5, 4, 12, 30, 0, 0, time.UTC)

	roundTrip := func(ht *httpx.Trace) *httpx.Trace {
		tr := &requests.Trace{}
		require.NoError(t, json.Unmarshal(jsonx.MustMarshal(requests.NewTrace(ht)), tr))
		return tr.HTTP()
	}

	// a connection error has no response
	ht := &httpx.Trace{
		Request:      &http.Request{Method: "POST", URL: u},
		RequestTrace: []byte("POST /path?q=1 HTTP/1.1\r\nHost: example.com\r\n\r\n{}"),
		StartTime:    start,
		EndTime:      start.Add(time.Second),
		Retries:      2,
	}
	rt := roundTrip(ht)
	assert.Equal(t, "POST", rt.Request.Method)
	assert.Equal(t, "https://example.com/path?q=1", rt.Request.URL.String())
	assert.Nil(t, rt.Response)
	assert.Equal(t, httpx.NewLogWithoutTime(ht, 2048, 10000, nil), httpx.NewLogWithoutTime(rt, 2048, 10000, nil))

	// a response with a body
	ht.Response = &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, ContentLength: 11}
	ht.ResponseTrace = []byte("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n")
	ht.ResponseBody = []byte(`{"ok":true}`)

	rt = roundTrip(ht)
	assert.Equal(t, 200, rt.Response.StatusCode)
	assert.Equal(t, "application/json", rt.Response.Header.Get("Content-Type"))
	assert.Equal(t, []byte(`{"ok":true}`), rt.ResponseBody)
	assert.Equal(t, httpx.NewLogWithoutTime(ht, 2048, 10000, nil), httpx.NewLogWithoutTime(rt, 2048, 10000, nil))

	// a body discarded for exceeding the limit is still nil, so its size comes from the declared length
	ht.Response.ContentLength = 5000
	ht.ResponseBody = nil

	rt = roundTrip(ht)
	assert.Nil(t, rt.ResponseBody)
	assert.Equal(t, ht.ResponseSize(), rt.ResponseSize())

	// whereas an empty body stays empty
	ht.ResponseBody = []byte{}

	rt = roundTrip(ht)
	assert.Equal(t, []byte{}, rt.ResponseBody)
	assert.Equal(t, ht.ResponseSize(), rt.ResponseSize())
}

func TestReadRequests(t *testing.T) {
	_, err := requests.Read([]byte(`{"type": "fax"}`))
	assert.EqualError(t, err, "unknown type: 'fax'")

	_, err = requests.Read([]byte(`{"type": "model_generate"}`))
	assert.Error(t, err)
}

func TestRoundTrips(t *testing.T) {
	ctx := t.Context()
	sa, _, _ := test.NewSessionBuilder().MustBuild()
	eng := test.NewEngine()

	gpt := sa.Models().Get("14115c03-b4c5-49e2-b9ac-390c43e9d7ce")
	require.NotNil(t, gpt)

	tcs := []struct {
		request  flows.ServiceRequest
		response *flows.ServiceResponse
	}{
		{
			request:  requests.NewModelGenerate(gpt.Reference(), "Translate to French", "Hello", 100),
			response: &flows.ServiceResponse{Result: &core.ModelResponse{Output: "Bonjour", Tokens: core.ModelTokens{Input: 4, Output: 2}}, ElapsedMS: 12},
		},
		{
			request:  requests.NewModelClassify(gpt.Reference(), "I want pizza", []*core.ClassifierOption{{Name: "Food"}, {Name: "Drink"}}),
			response: &flows.ServiceResponse{Result: &core.Classification{Option: "Food", Confidence: "high", Tokens: core.ModelTokens{Input: 4, Output: 2}}},
		},
		{
			request:  requests.NewWebhookCall("POST", "https://example.com", map[string]string{"Accept": "application/json"}, `{}`),
			response: &flows.ServiceResponse{Result: &requests.WebhookCallResult{ResponseLimit: 1000}},
		},
		{
			request:  requests.NewResthookCall([]string{"https://example.com/1", "://"}, `{}`),
			response: &flows.ServiceResponse{Result: &requests.ResthookCallResult{Calls: []*requests.WebhookCallResult{{Error: &flows.ServiceError{Text: "bad URL"}}}}},
		},
		{
			request:  requests.NewEmailSend([]string{"bob@example.com"}, "Hi", "Hello"),
			response: &flows.ServiceResponse{},
		},
		{
			request:  requests.NewAirtimeCreate("01969b47-2c93-76f8-8f41-6b2d9f33d623", "", "tel:+593979123456", map[string]decimal.Decimal{"USD": decimal.RequireFromString("1.5")}),
			response: &flows.ServiceResponse{Result: &requests.AirtimeCreateResult{Transfer: &core.AirtimeTransfer{Recipient: "tel:+593979123456", Currency: "USD", Amount: decimal.RequireFromString("1.5")}}},
		},
		{
			request:  requests.NewModelGenerate(gpt.Reference(), "Translate to French", "Hello", 100),
			response: &flows.ServiceResponse{Error: flows.NewServiceError("boom", "llm:failed", "model", "gpt")},
		},
	}

	for _, tc := range tcs {
		request, err := requests.Read(jsonx.MustMarshal(tc.request))
		require.NoError(t, err, "%s: error reading request", tc.request.Type())
		assert.Equal(t, tc.request, request, "%s: request mismatch", tc.request.Type())

		response, err := requests.ReadResponse(request, jsonx.MustMarshal(tc.response))
		require.NoError(t, err, "%s: error reading response", tc.request.Type())
		assert.Equal(t, tc.response, response, "%s: response mismatch", tc.request.Type())
	}

	// a request done for real can be read back too
	request := requests.NewModelGenerate(gpt.Reference(), "Translate to French", "Hello", 100)
	response := flows.DoRequest(ctx, eng.Services(), sa, request)
	require.Nil(t, response.Error)

	test.AssertEqualJSON(t, []byte(`{
		"type": "model_generate",
		"model": {"uuid": "14115c03-b4c5-49e2-b9ac-390c43e9d7ce", "name": "GPT-4"},
		"instructions": "Translate to French",
		"input": "Hello",
		"max_tokens": 100
	}`), jsonx.MustMarshal(request))
	test.AssertEqualJSON(t, []byte(`{"result": {"output": "H3110", "tokens": {"input": 45, "output": 78}}}`), jsonx.MustMarshal(response))

	read, err := requests.ReadResponse(request, jsonx.MustMarshal(response))
	require.NoError(t, err)
	assert.Equal(t, response, read)

	_, err = requests.ReadResponse(request, []byte(`{"result": "nonsense"}`))
	assert.EqualError(t, err, "error reading result of model_generate request: json: cannot unmarshal string into Go value of type core.ModelResponse")
}
