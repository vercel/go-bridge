package bridge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
)

type Request struct {
	Host       string                     `json:"host"`
	Path       string                     `json:"path"`
	Method     string                     `json:"method"`
	Headers    map[string]ReqHeaderValues `json:"headers"`
	Encoding   string                     `json:"encoding,omitempty"`
	Body       string                     `json:"body"`
	RequestURI string
}

type ReqHeaderValues []string

func (h *ReqHeaderValues) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*h = ReqHeaderValues([]string{s})
		return nil
	}
	var strs []string
	if err := json.Unmarshal(b, &strs); err != nil {
		return err
	}
	*h = strs
	return nil
}

type Response struct {
	StatusCode int                 `json:"statusCode"`
	Headers    map[string][]string `json:"headers"`
	Encoding   string              `json:"encoding,omitemtpy"`
	Body       string              `json:"body"`
}

type ResponseWriter struct {
	http.ResponseWriter
	statusCode int
	headers    http.Header
	committed  http.Header
	body       *bytes.Buffer
}

func (w *ResponseWriter) Header() http.Header {
	return w.headers
}

func (w *ResponseWriter) Write(p []byte) (n int, err error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(p)
}

func (w *ResponseWriter) WriteHeader(statusCode int) {
	// The bridge can only return one response. Skip interim headers and
	// snapshot the first final response, as a net/http server does.
	if w.committed != nil || (statusCode >= 100 && statusCode < 200 && statusCode != http.StatusSwitchingProtocols) {
		return
	}
	w.statusCode = statusCode
	w.committed = w.headers.Clone()
}

var userHandler http.Handler

func Serve(handler http.Handler, req *Request) (res Response, err error) {
	var body []byte
	if req.Encoding == "base64" {
		body, err = base64.StdEncoding.DecodeString(req.Body)
		if err != nil {
			return
		}
	} else {
		body = []byte(req.Body)
	}

	r, err := http.NewRequest(req.Method, req.Path, bytes.NewReader(body))

	// NewRequest does not populate	RequestURI,
	// but some Go modules still expect this to exist
	r.RequestURI = r.URL.Path

	if err != nil {
		return
	}

	for k, vv := range req.Headers {
		for _, v := range vv {
			r.Header.Add(k, v)
			switch strings.ToLower(k) {
			case "host":
				// we need to set `Host` in the request
				// because Go likes to ignore the `Host` header
				// see https://github.com/golang/go/issues/7682
				r.Host = v
			case "content-length":
				contentLength, _ := strconv.ParseInt(v, 10, 64)
				r.ContentLength = contentLength
			case "x-forwarded-for":
			case "x-real-ip":
				r.RemoteAddr = v
			}
		}
	}

	var bodyBuf bytes.Buffer
	w := &ResponseWriter{
		headers: make(http.Header),
		body:    &bodyBuf,
	}

	handler.ServeHTTP(w, r)
	defer r.Body.Close()

	// A handler may return without writing a status or body.
	w.WriteHeader(http.StatusOK)

	res = Response{
		StatusCode: w.statusCode,
		Headers:    w.committed,
		Encoding:   "base64",
		Body:       base64.StdEncoding.EncodeToString(bodyBuf.Bytes()),
	}
	return
}

// Maps the `APIGatewayProxyRequest` to a `Request` instance and invokes `Serve()`
func handler(event events.APIGatewayProxyRequest) (res Response, err error) {
	req, err := ParseJsonIntoRequest(event.Body)
	if err != nil {
		return
	}
	res, err = Serve(userHandler, &req)
	return
}

func ParseJsonIntoRequest(body string) (Request, error) {
	var req Request
	err := json.Unmarshal([]byte(body), &req)
	req.RequestURI = req.Path

	return req, err
}

// Starts the Lambda
func Start(h http.Handler) {
	userHandler = h
	lambda.Start(handler)
}
