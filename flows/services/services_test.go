package services_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/services"
	"github.com/nyaruka/goflow/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTrace(t *testing.T) {
	u, _ := url.Parse("https://example.com/path?q=1")
	start := time.Date(2025, 5, 4, 12, 30, 0, 0, time.UTC)

	roundTrip := func(ht *httpx.Trace) *httpx.Trace {
		tr := &services.Trace{}
		require.NoError(t, json.Unmarshal(jsonx.MustMarshal(services.NewTrace(ht)), tr))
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

func TestClients(t *testing.T) {
	ctx := t.Context()
	sa, _, _ := test.NewSessionBuilder().MustBuild()
	eng := test.NewEngine()

	for _, svc := range []string{services.LLM, services.Webhook, services.Email, services.Airtime} {
		ref := ""
		if svc == services.LLM {
			ref = "14115c03-b4c5-49e2-b9ac-390c43e9d7ce"
		}

		client, err := eng.Services().Client(sa, &flows.ServiceRequest{Service: svc, Ref: ref})
		require.NoError(t, err, "%s: unexpected error", svc)

		_, err = client.Do(ctx, "dance", nil)
		assert.EqualError(t, err, "no such function dance", "%s: error mismatch", svc)
	}
}
