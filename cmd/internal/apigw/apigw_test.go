// Copyright 2026 CruxStack
// SPDX-License-Identifier: Apache-2.0

package apigw

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func restRequest() events.APIGatewayProxyRequest {
	return events.APIGatewayProxyRequest{
		Resource:   "/sts/{proxy+}",
		Path:       "/sts/exchange",
		HTTPMethod: "GET",
		RequestContext: events.APIGatewayProxyRequestContext{
			AccountID:        "123456789012",
			APIID:            "abc123",
			DomainName:       "sts.example.com",
			DomainPrefix:     "sts",
			RequestID:        "req-1",
			Stage:            "default",
			Protocol:         "HTTP/1.1",
			RequestTime:      "04/Dec/2026:12:00:00 +0000",
			RequestTimeEpoch: 1796385600000,
			Identity: events.APIGatewayRequestIdentity{
				SourceIP:  "203.0.113.7",
				UserAgent: "curl/8.0",
			},
		},
	}
}

func TestRequestToV2(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edit  func(*events.APIGatewayProxyRequest)
		check func(*testing.T, events.APIGatewayV2HTTPRequest)
	}{{
		name: "route, path and request context",
		check: func(t *testing.T, got events.APIGatewayV2HTTPRequest) {
			want := events.APIGatewayV2HTTPRequestContext{
				RouteKey:     "GET /sts/{proxy+}",
				AccountID:    "123456789012",
				APIID:        "abc123",
				DomainName:   "sts.example.com",
				DomainPrefix: "sts",
				RequestID:    "req-1",
				Stage:        "default",
				Time:         "04/Dec/2026:12:00:00 +0000",
				TimeEpoch:    1796385600000,
				HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
					Method:    "GET",
					Path:      "/sts/exchange",
					Protocol:  "HTTP/1.1",
					SourceIP:  "203.0.113.7",
					UserAgent: "curl/8.0",
				},
			}
			if !reflect.DeepEqual(got.RequestContext, want) {
				t.Errorf("RequestContext = %+v, want %+v", got.RequestContext, want)
			}
			if got.Version != "2.0" || got.RouteKey != "GET /sts/{proxy+}" || got.RawPath != "/sts/exchange" {
				t.Errorf("Version, RouteKey, RawPath = %q, %q, %q", got.Version, got.RouteKey, got.RawPath)
			}
		},
	}, {
		name: "source IP",
		edit: func(e *events.APIGatewayProxyRequest) { e.RequestContext.Identity.SourceIP = "2001:db8::1" },
		check: func(t *testing.T, got events.APIGatewayV2HTTPRequest) {
			if got.RequestContext.HTTP.SourceIP != "2001:db8::1" {
				t.Errorf("SourceIP = %q", got.RequestContext.HTTP.SourceIP)
			}
		},
	}, {
		name: "multi-value query",
		edit: func(e *events.APIGatewayProxyRequest) {
			e.QueryStringParameters = map[string]string{"scope": "org/repo", "tag": "b"}
			e.MultiValueQueryStringParameters = map[string][]string{"scope": {"org/repo"}, "tag": {"a", "b"}}
		},
		check: func(t *testing.T, got events.APIGatewayV2HTTPRequest) {
			if got.RawQueryString != "scope=org%2Frepo&tag=a&tag=b" {
				t.Errorf("RawQueryString = %q", got.RawQueryString)
			}
			want := map[string]string{"scope": "org/repo", "tag": "a,b"}
			if !reflect.DeepEqual(got.QueryStringParameters, want) {
				t.Errorf("QueryStringParameters = %v, want %v", got.QueryStringParameters, want)
			}
		},
	}, {
		name: "cookies move out of headers",
		edit: func(e *events.APIGatewayProxyRequest) {
			e.MultiValueHeaders = map[string][]string{
				"Cookie":          {"a=1; b=2", "c=3"},
				"Accept":          {"text/html", "application/json"},
				"X-Forwarded-For": {"203.0.113.7"},
			}
		},
		check: func(t *testing.T, got events.APIGatewayV2HTTPRequest) {
			if want := []string{"a=1", "b=2", "c=3"}; !reflect.DeepEqual(got.Cookies, want) {
				t.Errorf("Cookies = %v, want %v", got.Cookies, want)
			}
			want := map[string]string{"accept": "text/html,application/json", "x-forwarded-for": "203.0.113.7"}
			if !reflect.DeepEqual(got.Headers, want) {
				t.Errorf("Headers = %v, want %v", got.Headers, want)
			}
		},
	}, {
		name: "single-value headers when multi-value are absent",
		edit: func(e *events.APIGatewayProxyRequest) {
			e.Headers = map[string]string{"Authorization": "Bearer t", "Cookie": "a=1"}
		},
		check: func(t *testing.T, got events.APIGatewayV2HTTPRequest) {
			if want := map[string]string{"authorization": "Bearer t"}; !reflect.DeepEqual(got.Headers, want) {
				t.Errorf("Headers = %v, want %v", got.Headers, want)
			}
			if want := []string{"a=1"}; !reflect.DeepEqual(got.Cookies, want) {
				t.Errorf("Cookies = %v, want %v", got.Cookies, want)
			}
		},
	}, {
		name: "path parameters and stage variables",
		edit: func(e *events.APIGatewayProxyRequest) {
			e.PathParameters = map[string]string{"proxy": "exchange"}
			e.StageVariables = map[string]string{"env": "prod"}
		},
		check: func(t *testing.T, got events.APIGatewayV2HTTPRequest) {
			if got.PathParameters["proxy"] != "exchange" || got.StageVariables["env"] != "prod" {
				t.Errorf("PathParameters = %v, StageVariables = %v", got.PathParameters, got.StageVariables)
			}
		},
	}, {
		name: "base64 request body",
		edit: func(e *events.APIGatewayProxyRequest) {
			e.HTTPMethod = "POST"
			e.Body = base64.StdEncoding.EncodeToString([]byte(`{"action":"created"}`))
			e.IsBase64Encoded = true
		},
		check: func(t *testing.T, got events.APIGatewayV2HTTPRequest) {
			if !got.IsBase64Encoded {
				t.Error("IsBase64Encoded = false, want true")
			}
			body, err := Body(got)
			if err != nil {
				t.Fatalf("Body() = %v", err)
			}
			if string(body) != `{"action":"created"}` {
				t.Errorf("Body() = %q", body)
			}
		},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			e := restRequest()
			if tc.edit != nil {
				tc.edit(&e)
			}
			tc.check(t, RequestToV2(e))
		})
	}
}

func TestBody(t *testing.T) {
	for _, tc := range []struct {
		name    string
		req     events.APIGatewayV2HTTPRequest
		want    string
		wantErr bool
	}{
		{name: "plain", req: events.APIGatewayV2HTTPRequest{Body: "hello"}, want: "hello"},
		{name: "base64", req: events.APIGatewayV2HTTPRequest{Body: "aGVsbG8=", IsBase64Encoded: true}, want: "hello"},
		{name: "invalid base64", req: events.APIGatewayV2HTTPRequest{Body: "%%%", IsBase64Encoded: true}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Body(tc.req)
			if (err != nil) != tc.wantErr {
				t.Fatalf("Body() error = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && string(got) != tc.want {
				t.Errorf("Body() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResponseToV1(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0xff}
	pngB64 := base64.StdEncoding.EncodeToString(png)

	for _, tc := range []struct {
		name string
		in   events.APIGatewayV2HTTPResponse
		want events.APIGatewayProxyResponse
	}{{
		name: "headers and cookies",
		in: events.APIGatewayV2HTTPResponse{
			StatusCode: 302,
			Headers:    map[string]string{"Location": "/setup"},
			Cookies:    []string{"a=1; Path=/", "b=2; HttpOnly"},
		},
		want: events.APIGatewayProxyResponse{
			StatusCode: 302,
			MultiValueHeaders: map[string][]string{
				"Location":   {"/setup"},
				"Set-Cookie": {"a=1; Path=/", "b=2; HttpOnly"},
			},
		},
	}, {
		name: "text response that was base64",
		in: events.APIGatewayV2HTTPResponse{
			StatusCode:      200,
			Headers:         map[string]string{"Content-Type": "application/json; charset=utf-8"},
			Body:            base64.StdEncoding.EncodeToString([]byte(`{"ok":true}`)),
			IsBase64Encoded: true,
		},
		want: events.APIGatewayProxyResponse{
			StatusCode:        200,
			MultiValueHeaders: map[string][]string{"Content-Type": {"application/json; charset=utf-8"}},
			Body:              `{"ok":true}`,
		},
	}, {
		name: "base64 without content type is text",
		in: events.APIGatewayV2HTTPResponse{
			StatusCode:      200,
			Body:            base64.StdEncoding.EncodeToString([]byte("ok")),
			IsBase64Encoded: true,
		},
		want: events.APIGatewayProxyResponse{
			StatusCode:        200,
			MultiValueHeaders: map[string][]string{},
			Body:              "ok",
		},
	}, {
		name: "png stays base64",
		in: events.APIGatewayV2HTTPResponse{
			StatusCode:      200,
			Headers:         map[string]string{"content-type": "image/png"},
			Body:            pngB64,
			IsBase64Encoded: true,
		},
		want: events.APIGatewayProxyResponse{
			StatusCode:        200,
			MultiValueHeaders: map[string][]string{"content-type": {"image/png"}},
			Body:              pngB64,
			IsBase64Encoded:   true,
		},
	}, {
		name: "plain text body",
		in: events.APIGatewayV2HTTPResponse{
			StatusCode: 404,
			Headers:    map[string]string{"Content-Type": "application/json"},
			Body:       `{"error":"not_found"}`,
		},
		want: events.APIGatewayProxyResponse{
			StatusCode:        404,
			MultiValueHeaders: map[string][]string{"Content-Type": {"application/json"}},
			Body:              `{"error":"not_found"}`,
		},
	}} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ResponseToV1(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ResponseToV1() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestIsText(t *testing.T) {
	for ct, want := range map[string]bool{
		"":                                  true,
		"text/html; charset=utf-8":          true,
		"application/json":                  true,
		"application/problem+json":          true,
		"application/xml":                   true,
		"application/javascript":            true,
		"application/yaml":                  true,
		"application/x-www-form-urlencoded": true,
		"application/x-sh":                  true,
		"application/graphql":               true,
		"image/png":                         false,
		"application/octet-stream":          false,
	} {
		if got := isText(ct); got != want {
			t.Errorf("isText(%q) = %t, want %t", ct, got, want)
		}
	}
}

func TestWrap(t *testing.T) {
	var seen events.APIGatewayV2HTTPRequest
	h := Wrap(func(_ context.Context, req events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		seen = req
		return events.APIGatewayV2HTTPResponse{
			StatusCode: 200,
			Headers:    map[string]string{"Content-Type": "text/plain"},
			Body:       "ok",
			Cookies:    []string{"s=1"},
		}, nil
	})

	t.Run("rest event", func(t *testing.T) {
		raw, err := json.Marshal(restRequest())
		if err != nil {
			t.Fatal(err)
		}
		out, err := h(context.Background(), raw)
		if err != nil {
			t.Fatalf("handler = %v", err)
		}
		resp, ok := out.(events.APIGatewayProxyResponse)
		if !ok {
			t.Fatalf("response type = %T, want events.APIGatewayProxyResponse", out)
		}
		if resp.StatusCode != 200 || resp.Body != "ok" || resp.MultiValueHeaders["Set-Cookie"][0] != "s=1" {
			t.Errorf("response = %+v", resp)
		}
		if seen.RawPath != "/sts/exchange" || seen.RequestContext.HTTP.Method != "GET" {
			t.Errorf("handler saw RawPath=%q Method=%q", seen.RawPath, seen.RequestContext.HTTP.Method)
		}
	})

	t.Run("http api event takes the old path", func(t *testing.T) {
		in := events.APIGatewayV2HTTPRequest{
			Version:  "2.0",
			RouteKey: "ANY /webhook",
			RawPath:  "/webhook",
			Headers:  map[string]string{"x-github-event": "push"},
			Body:     `{"zen":"ok"}`,
			RequestContext: events.APIGatewayV2HTTPRequestContext{
				HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{Method: "POST", Path: "/webhook", SourceIP: "203.0.113.7"},
			},
		}
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		out, err := h(context.Background(), raw)
		if err != nil {
			t.Fatalf("handler = %v", err)
		}
		resp, ok := out.(events.APIGatewayV2HTTPResponse)
		if !ok {
			t.Fatalf("response type = %T, want events.APIGatewayV2HTTPResponse", out)
		}
		if resp.StatusCode != 200 || !reflect.DeepEqual(resp.Cookies, []string{"s=1"}) {
			t.Errorf("response = %+v", resp)
		}
		if !reflect.DeepEqual(seen, in) {
			t.Errorf("handler saw %+v, want %+v", seen, in)
		}
	})

	t.Run("invalid json", func(t *testing.T) {
		if _, err := h(context.Background(), json.RawMessage(`[`)); err == nil {
			t.Error("handler accepted invalid JSON")
		}
	})
}
