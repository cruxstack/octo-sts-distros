// Copyright 2026 CruxStack
// SPDX-License-Identifier: Apache-2.0

// Package apigw lets a Lambda handler written for API Gateway HTTP API events
// (payload format 2.0) also serve REST API proxy events (payload format 1.0).
package apigw

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"sort"
	"strings"

	"github.com/aws/aws-lambda-go/events"
)

// Handler handles an HTTP API or function URL (payload format 2.0) request.
type Handler func(context.Context, events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error)

// Wrap returns a Lambda handler that takes the raw event, converts a REST API
// event to payload format 2.0 for h, and converts the response back. Payload
// format 2.0 events pass through unchanged.
func Wrap(h Handler) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var probe struct {
			HTTPMethod string `json:"httpMethod"`
			RawPath    string `json:"rawPath"`
		}
		if err := json.Unmarshal(raw, &probe); err != nil {
			return nil, err
		}

		if probe.HTTPMethod == "" || probe.RawPath != "" {
			var req events.APIGatewayV2HTTPRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				return nil, err
			}
			return h(ctx, req)
		}

		var req events.APIGatewayProxyRequest
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		resp, err := h(ctx, RequestToV2(req))
		if err != nil {
			return nil, err
		}
		return ResponseToV1(resp), nil
	}
}

// Body returns the request body, decoding it when API Gateway sent it base64
// encoded.
func Body(req events.APIGatewayV2HTTPRequest) ([]byte, error) {
	if !req.IsBase64Encoded {
		return []byte(req.Body), nil
	}
	return base64.StdEncoding.DecodeString(req.Body)
}

// RequestToV2 converts a REST API proxy request to payload format 2.0.
func RequestToV2(e events.APIGatewayProxyRequest) events.APIGatewayV2HTTPRequest {
	routeKey := e.HTTPMethod + " " + e.Resource

	var query map[string]string
	if len(e.MultiValueQueryStringParameters) > 0 {
		query = make(map[string]string, len(e.MultiValueQueryStringParameters))
		for k, v := range e.MultiValueQueryStringParameters {
			query[k] = strings.Join(v, ",")
		}
	}

	headers, cookies := requestHeaders(e)

	return events.APIGatewayV2HTTPRequest{
		Version:               "2.0",
		RouteKey:              routeKey,
		RawPath:               e.Path,
		RawQueryString:        url.Values(e.MultiValueQueryStringParameters).Encode(),
		Cookies:               cookies,
		Headers:               headers,
		QueryStringParameters: query,
		PathParameters:        e.PathParameters,
		StageVariables:        e.StageVariables,
		Body:                  e.Body,
		IsBase64Encoded:       e.IsBase64Encoded,
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			RouteKey:     routeKey,
			AccountID:    e.RequestContext.AccountID,
			APIID:        e.RequestContext.APIID,
			DomainName:   e.RequestContext.DomainName,
			DomainPrefix: e.RequestContext.DomainPrefix,
			RequestID:    e.RequestContext.RequestID,
			Stage:        e.RequestContext.Stage,
			Time:         e.RequestContext.RequestTime,
			TimeEpoch:    e.RequestContext.RequestTimeEpoch,
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method:    e.HTTPMethod,
				Path:      e.Path,
				Protocol:  e.RequestContext.Protocol,
				SourceIP:  e.RequestContext.Identity.SourceIP,
				UserAgent: e.RequestContext.Identity.UserAgent,
			},
		},
	}
}

// requestHeaders lower-cases header names, joins repeated values with ",",
// and moves cookies out of the headers, as payload format 2.0 does.
func requestHeaders(e events.APIGatewayProxyRequest) (map[string]string, []string) {
	multi := e.MultiValueHeaders
	if len(multi) == 0 {
		multi = make(map[string][]string, len(e.Headers))
		for k, v := range e.Headers {
			multi[k] = []string{v}
		}
	}

	names := make([]string, 0, len(multi))
	for k := range multi {
		names = append(names, k)
	}
	sort.Strings(names)

	merged := make(map[string][]string, len(multi))
	var cookies []string
	for _, k := range names {
		name := strings.ToLower(k)
		if name == "cookie" {
			for _, v := range multi[k] {
				for _, c := range strings.Split(v, ";") {
					if c = strings.TrimSpace(c); c != "" {
						cookies = append(cookies, c)
					}
				}
			}
			continue
		}
		merged[name] = append(merged[name], multi[k]...)
	}

	headers := make(map[string]string, len(merged))
	for k, v := range merged {
		headers[k] = strings.Join(v, ",")
	}
	return headers, cookies
}

// ResponseToV1 converts a payload format 2.0 response to a REST API proxy
// response.
func ResponseToV1(r events.APIGatewayV2HTTPResponse) events.APIGatewayProxyResponse {
	headers := make(map[string][]string, len(r.Headers)+1)
	contentType := ""
	for k, v := range r.Headers {
		headers[k] = []string{v}
		if strings.EqualFold(k, "content-type") {
			contentType = v
		}
	}
	if len(r.Cookies) > 0 {
		headers["Set-Cookie"] = append(headers["Set-Cookie"], r.Cookies...)
	}

	body, isBase64 := r.Body, r.IsBase64Encoded
	if isBase64 && isText(contentType) {
		if b, err := base64.StdEncoding.DecodeString(r.Body); err == nil {
			body, isBase64 = string(b), false
		}
	}

	return events.APIGatewayProxyResponse{
		StatusCode:        r.StatusCode,
		MultiValueHeaders: headers,
		Body:              body,
		IsBase64Encoded:   isBase64,
	}
}

// textMarkers mark a Content-Type as text. REST APIs turn a base64 body back
// into bytes only when the request's Accept header matches binaryMediaTypes,
// so text bodies are returned decoded.
var textMarkers = []string{"json", "xml", "javascript", "yaml", "x-www-form-urlencoded", "x-sh", "graphql"}

func isText(contentType string) bool {
	ct := strings.ToLower(strings.TrimSpace(contentType))
	if ct == "" || strings.HasPrefix(ct, "text/") {
		return true
	}
	for _, m := range textMarkers {
		if strings.Contains(ct, m) {
			return true
		}
	}
	return false
}
