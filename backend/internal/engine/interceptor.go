package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Interceptors mutate request or response in the bounded scenario sandbox.
// Bodies are JSON values; the wrapper captures mutations without an explicit return.
func intercept(code string, data interceptorData, output any, responses []Response, requestContext *RequestContext) error {
	input := newFlowInput(Request{}, 0, "", "", data, Endpoint{Responses: responses}, nil)
	input.Request = data.Request
	input.RequestContext = requestContext
	result, err := runJavaScript("const response = input.data.response; input.data.request = request; const returned = (function() {\n"+code+"\n})(); if (returned !== undefined) { if (response !== undefined) input.data.response = returned.response ?? returned; else input.data.request = returned.request ?? returned; } return {data: input.data};", input)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(result.Data)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, output); err != nil {
		return fmt.Errorf("invalid interceptor result: %w", err)
	}
	return nil
}

type interceptorData struct {
	Request  flowRequest         `json:"request"`
	Response *customHTTPResponse `json:"response,omitempty"`
}

func InterceptRequest(code string, request Request, responses ...Response) (Request, error) {
	data := interceptorData{Request: newFlowInput(request, 0, "", "", nil, Endpoint{}, nil).Request}
	originalBody, _ := json.Marshal(request.Body)
	if err := intercept(code, data, &data, responses, request.Context); err != nil {
		return request, err
	}
	if request.Path != data.Request.Path {
		request.RawPath = ""
	}
	request.Method, request.Path = data.Request.Method, data.Request.Path
	request.Headers, request.Query, request.Body = data.Request.Headers, data.Request.Query, data.Request.Body
	raw, err := json.Marshal(request.Body)
	if !bytes.Equal(originalBody, raw) {
		request.RawBody = raw
	}
	return request, err
}

func InterceptResponse(code string, request Request, response Response, responses ...Response) (Response, error) {
	emptyBody := len(response.Body) == 0
	body := response.Body
	if emptyBody {
		body = json.RawMessage("null")
	}
	data := interceptorData{Request: newFlowInput(request, 0, "", "", nil, Endpoint{}, nil).Request, Response: &customHTTPResponse{Status: response.Status, Headers: response.Headers, Body: body, DelayMS: response.DelayMS}}
	if err := intercept(code, data, &data, responses, request.Context); err != nil {
		return response, err
	}
	if data.Response == nil {
		return response, fmt.Errorf("interceptor removed response")
	}
	result, err := makeCustomResponse(*data.Response)
	if err == nil && emptyBody && bytes.Equal(bytes.TrimSpace(result.Body), []byte("null")) {
		result.Body = nil
	}
	return result, err
}
