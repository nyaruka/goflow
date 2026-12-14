package webhooks_test

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/excellent/types"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/services/webhooks"
	"github.com/nyaruka/goflow/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type call struct {
	method string
	url    string
	body   string
}

func (c *call) String() string { return c.method + " " + c.url }

type webhook struct {
	request  string
	response string
	body     string
}

func TestWebhookService(t *testing.T) {
	server := test.NewHTTPServer(49994, test.MockWebhooksHandler)
	defer server.Close()

	session, _, err := test.CreateTestSession(server.URL, envs.RedactionPolicyNone)
	require.NoError(t, err)

	testCases := []struct {
		call    call
		webhook webhook
		isError bool
	}{
		{
			// successful GET
			call: call{"GET", "http://127.0.0.1:49994/?cmd=success", ""},
			webhook: webhook{
				request:  "GET /?cmd=success HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Length: 16\r\nContent-Type: text/plain; charset=utf-8\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `{ "ok": "true" }`,
			},
		}, {
			// successful GET with valid JSON response body
			call: call{"GET", "http://127.0.0.1:49994/?cmd=textjs", ""},
			webhook: webhook{
				request:  "GET /?cmd=textjs HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Length: 16\r\nContent-Type: text/javascript; charset=iso-8859-1\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `{ "ok": "true" }`,
			},
		}, {
			// successful POST without request body and valid JSON response body
			call: call{"POST", "http://127.0.0.1:49994/?cmd=success", ""},
			webhook: webhook{
				request:  "POST /?cmd=success HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nContent-Length: 0\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Length: 16\r\nContent-Type: text/plain; charset=utf-8\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `{ "ok": "true" }`,
			},
		}, {
			// successful POST with request body and valid JSON response body
			call: call{"POST", "http://127.0.0.1:49994/?cmd=success", `{"contact": "Bob"}`},
			webhook: webhook{
				request:  "POST /?cmd=success HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nContent-Length: 18\r\nAccept-Encoding: gzip\r\n\r\n{\"contact\": \"Bob\"}",
				response: "HTTP/1.1 200 OK\r\nContent-Length: 16\r\nContent-Type: text/plain; charset=utf-8\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `{ "ok": "true" }`,
			},
		}, {
			// successful GET with JSON response body containing escaped null chars (actual escaped nulls should be replaced with \ufffd)
			call: call{"GET", "http://127.0.0.1:49994/?cmd=badjson", ""},
			webhook: webhook{
				request:  "GET /?cmd=badjson HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Length: 67\r\nContent-Type: application/json\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     "{ \"bad\": \"null=\x00 escaped=\\u0000 double-escaped=\\\\u0000 badseq=\x80\x81\" }",
			},
		}, {
			// successful POST receiving gzipped non-JSON body
			call: call{"POST", "http://127.0.0.1:49994/?cmd=gzipped&content=Hello", ``},
			webhook: webhook{
				request:  "POST /?cmd=gzipped&content=Hello HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nContent-Length: 0\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Type: application/x-gzip\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `Hello`,
			},
		}, {
			// successful POST receiving gzipped JSON body
			call: call{"POST", "http://127.0.0.1:49994/?cmd=gzipped&content=%7B%22contact%22%3A%20%22Bob%22%7D", ``},
			webhook: webhook{
				request:  "POST /?cmd=gzipped&content=%7B%22contact%22%3A%20%22Bob%22%7D HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nContent-Length: 0\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Type: application/x-gzip\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `{"contact": "Bob"}`,
			},
		}, {
			// POST returning 503
			call: call{"POST", "http://127.0.0.1:49994/?cmd=unavailable", ""},
			webhook: webhook{
				request:  "POST /?cmd=unavailable HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nContent-Length: 0\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 503 Service Unavailable\r\nContent-Length: 37\r\nContent-Type: text/plain; charset=utf-8\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `{ "errors": ["service unavailable"] }`,
			},
		}, {
			// GET returning text body larger than allowed
			call:    call{"GET", "http://127.0.0.1:49994/?cmd=binary&size=11000", ""},
			isError: true,
		}, {
			// GET returning non-JSON body
			call: call{"GET", "http://127.0.0.1:49994/?cmd=typeless&content=kthxbai", ""},
			webhook: webhook{
				request:  "GET /?cmd=typeless&content=kthxbai HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Length: 7\r\nContent-Type: \r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     "kthxbai",
			},
		}, {
			// GET returning JSON body but an empty content-type header
			call: call{"GET", "http://127.0.0.1:49994/?cmd=typeless&content=%7B%22msg%22%3A%20%22I%27m%20JSON%22%7D", ""},
			webhook: webhook{
				request:  "GET /?cmd=typeless&content=%7B%22msg%22%3A%20%22I%27m%20JSON%22%7D HTTP/1.1\r\nHost: 127.0.0.1:49994\r\nUser-Agent: goflow-testing\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "HTTP/1.1 200 OK\r\nContent-Length: 19\r\nContent-Type: \r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n",
				body:     `{"msg": "I'm JSON"}`,
			},
		}, {
			// connection error
			call: call{"POST", "http://127.0.0.1:55555/", ""},
			webhook: webhook{
				request:  "POST / HTTP/1.1\r\nHost: 127.0.0.1:55555\r\nUser-Agent: goflow-testing\r\nContent-Length: 0\r\nAccept-Encoding: gzip\r\n\r\n",
				response: "",
				body:     "",
			},
		},
	}

	for _, tc := range testCases {
		request, err := http.NewRequest(tc.call.method, tc.call.url, strings.NewReader(tc.call.body))
		require.NoError(t, err)

		svc, _ := session.Engine().Services().Webhook(session.Assets())
		c, err := svc.Call(request)

		if tc.isError {
			assert.Error(t, err, "expected error for call %s", tc.call)
		} else {
			assert.NoError(t, err, "unexpected error fetching %s", tc.call)

			assert.Equal(t, tc.call.url, c.Request.URL.String(), "URL mismatch for call %s", tc.call)
			assert.Equal(t, tc.call.method, c.Request.Method, "method mismatch for call %s", tc.call)
			assert.Equal(t, tc.webhook.request, string(c.RequestTrace), "request trace mismatch for call %s", tc.call)
			assert.Equal(t, tc.webhook.response, string(c.ResponseTrace), "response mismatch for call %s", tc.call)
			assert.Equal(t, tc.webhook.body, string(c.ResponseBody), "body mismatch for call %s", tc.call)
		}
	}
}

func TestAccessRestrictions(t *testing.T) {
	access := httpx.NewAccessConfig(10, []net.IP{net.IPv4(127, 0, 0, 1)}, nil)
	client := &http.Client{Transport: httpx.WithAccessControl(http.DefaultTransport, access)}

	eng := engine.NewBuilder().WithHTTPClient(client).Build()

	factory := webhooks.NewServiceFactory(map[string]string{"User-Agent": "Foo"}, nil)
	svc, err := factory(eng, nil)
	assert.NoError(t, err)

	request, _ := http.NewRequest("GET", "http://localhost/foo", nil)
	call, err := svc.Call(request)

	// actual error becomes a call with a connection error
	assert.NoError(t, err)

	// should still have a trace.. just no response part
	assert.Equal(t, "GET /foo HTTP/1.1\r\nHost: localhost\r\nUser-Agent: Foo\r\nAccept-Encoding: gzip\r\n\r\n", string(call.RequestTrace))
	assert.Equal(t, "", string(call.ResponseTrace))
}

func TestGzipEncoding(t *testing.T) {
	_, session, _ := test.NewSessionBuilder().MustBuild()

	defer dates.SetNowFunc(time.Now)
	dates.SetNowFunc(dates.NewSequentialNow(time.Date(2019, 10, 7, 15, 21, 30, 123456789, time.UTC), time.Second))

	server := test.NewHTTPServer(52025, test.MockWebhooksHandler)

	request, err := http.NewRequest("GET", server.URL+"?cmd=gzipped&content=Hello", nil)
	require.NoError(t, err)

	request.Header.Set("Accept-Encoding", "gzip")

	svc, _ := session.Engine().Services().Webhook(session.Assets())
	c, err := svc.Call(request)
	require.NoError(t, err)

	// check that gzip decompression happens transparently
	assert.Equal(t, 200, c.Response.StatusCode)
	assert.Equal(t, "GET /?cmd=gzipped&content=Hello HTTP/1.1\r\nHost: 127.0.0.1:52025\r\nUser-Agent: goflow-testing\r\nAccept-Encoding: gzip\r\n\r\n", string(c.RequestTrace))
	assert.Equal(t, "HTTP/1.1 200 OK\r\nContent-Type: application/x-gzip\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\n", string(c.ResponseTrace))
	assert.Equal(t, "Hello", string(c.ResponseBody))

	assert.Equal(t, "GET /?cmd=gzipped&content=Hello HTTP/1.1\r\nHost: 127.0.0.1:52025\r\nUser-Agent: goflow-testing\r\nAccept-Encoding: gzip\r\n\r\n", c.SanitizedRequest("..."))
	assert.Equal(t, "HTTP/1.1 200 OK\r\nContent-Type: application/x-gzip\r\nDate: Wed, 11 Apr 2018 18:24:30 GMT\r\n\r\nHello", c.SanitizedResponse("..."))
}

func TestWebhookResponseWithEscapes(t *testing.T) {
	_, session, _ := test.NewSessionBuilder().
		WithMocks(map[string][]*httpx.MockResponse{
			"http://cheapcontactlookups.com": {
				httpx.NewMockResponse(200, nil, []byte(`{"name": "01\\02\\03", "joined": "04\\05\\06"}`)),
			},
		}).
		WithAssetsPath("testdata/webhook_flow.json").
		WithFlow("bb38eefb-3cd9-4f80-9867-9c84ae276f7a").MustBuild()

	joined := session.Assets().Fields().Get("joined")

	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, `01\02\03`, session.Contact().Name())
	assert.Equal(t, types.NewXText(`04\05\06`), session.Contact().Fields().Get(joined).Text)

	// check nothing became an escaped NULL
	assert.NotContains(t, string(jsonx.MustMarshal(session)), `\u0000`)
}

func TestBlockedDomains(t *testing.T) {
	// a client which never reaches the network, so we can see which requests get as far as being made without making
	// any
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("not blocked")
	})}
	svc := webhooks.NewService(client, nil, []string{"graph.facebook.com", "360dialog.io"}, 1024)

	tcs := []struct {
		url       string
		isBlocked bool
	}{
		{"https://graph.facebook.com/v25.0/1234/messages", true},
		{"https://GRAPH.FACEBOOK.COM/v25.0/1234/messages", true},  // check case insensitivity
		{"https://waba-v2.360dialog.io/messages", true},           // check subdomain matching
		{"https://graph.facebook.com./v25.0/1234/messages", true}, // check trailing dot of a FQDN
		{"https://waba-v2.360dialog.io./messages", true},          // check trailing dot on a subdomain
		{"https://facebook.com/some/page", false},
		{"https://notgraph.facebook.com.evil.com/", false},
		{"https://temba.io/", false},
	}

	for _, tc := range tcs {
		req, err := http.NewRequest("GET", tc.url, nil)
		require.NoError(t, err)

		trace, err := svc.Call(req)

		if tc.isBlocked {
			assert.Nil(t, trace, "expected no trace for %s", tc.url)

			var serr *flows.ServiceError
			if assert.ErrorAs(t, err, &serr, "expected service error for %s", tc.url) {
				assert.Equal(t, events.ErrorCodeURLBlocked, serr.Code, "code mismatch for %s", tc.url)
				assert.Equal(t, map[string]string{"hostname": req.URL.Hostname()}, serr.Extra, "extra mismatch for %s", tc.url)
			}
		} else {
			// the request was made, and its connection error is recorded on the trace
			assert.NotNil(t, trace, "expected trace for %s", tc.url)
			assert.NoError(t, err, "unexpected error for %s", tc.url)
		}
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
