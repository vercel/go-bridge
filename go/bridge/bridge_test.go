package bridge

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"testing"
)

type HttpHandler struct {
	http.Handler
	t *testing.T
}

func (h *HttpHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("X-RequestURI", r.RequestURI)

	w.Header().Add("X-Foo", "bar")
	w.Header().Add("X-Foo", "baz")
	w.WriteHeader(404)
	w.Write([]byte("test"))
}

func TestServe(t *testing.T) {
	h := &HttpHandler{nil, t}
	req := &Request{
		"test.com",
		"/path?foo=bar",
		"POST",
		map[string]ReqHeaderValues{"Content-Length": ReqHeaderValues{"1"}, "X-Foo": ReqHeaderValues{"bar"}},
		"",
		"a",
		"/path?foo=bar",
	}
	res, err := Serve(h, req)
	if err != nil {
		t.Fail()
	}
	if res.StatusCode != 404 {
		fmt.Printf("status code: %d\n", res.StatusCode)
		fmt.Printf("header: %v\n", res.Headers)
		fmt.Printf("base64 body: %s\n", res.Body)
		t.Fail()
	}

	if res.Headers["X-Requesturi"][0] != "/path" {
		fmt.Printf("expected response header \"X-RequestURI\" == \"%s\"\n", res.Headers["X-RequestURI"][0])
		t.Fail()
	}

	body, err := base64.StdEncoding.DecodeString(res.Body)
	if string(body) != "test" {

		fmt.Printf("body: %s\n", body)
		t.Fail()
	}
}

func TestParseJsonIntoRequest(t *testing.T) {
	body := `{
		"method": "GET",
		"headers": {
		  "host": "example.com",
		  "x-real-ip": "0.0.0.0",
		  "foo": [
			"bar",
			"baz"
		  ],
		  "x-forwarded-host": "example.com",
		  "accept": "*/*",
		  "x-forwarded-proto": "https",
		  "x-vercel-deployment-url": "example.com",
		  "x-forwarded-for": "0.0.0.0",
		  "user-agent": "curl/7.64.1",
		  "x-vercel-forwarded-for": "0.0.0.0",
		  "x-vercel-id": "dev1::pkmmp-1636755907234-8ee8499e420c"
		},
		"path": "/about",
		"host": "example.com"
	  }`
	req, err := ParseJsonIntoRequest(body)

	if err != nil {
		fmt.Printf("err: %v\n", err)
		t.Fail()
	}

	if req.Path != "/about" {
		t.Errorf("Unexpected Path: %s", req.RequestURI)
	}
	if req.RequestURI != "/about" {
		t.Errorf("Unexpected RequestURI: %s", req.RequestURI)
	}

	if req.Host != "example.com" {
		t.Errorf("Unexpected host: %s", req.Host)
	}
	if req.Headers["host"][0] != "example.com" {
		t.Errorf("Unexpected header host: %s", req.Headers["host"][0])
	}
	if req.Headers["foo"][0] != "bar" {
		t.Errorf("Unexpected header foo[0]: %s", req.Headers["foo"][0])
	}
	if req.Headers["foo"][1] != "baz" {
		t.Errorf("Unexpected header foo[1]: %s", req.Headers["foo"][1])
	}
}

func TestServeCommitsResponse(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   int
	}{
		{"explicit", http.StatusCreated, "created", http.StatusCreated},
		{"implicit", 0, "ok", http.StatusOK},
		{"headers only", http.StatusNoContent, "", http.StatusNoContent},
		{"no write", 0, "", http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusEarlyHints)
				h := w.Header()
				h.Add("X-Value", "first")
				h.Add("X-Value", "second")
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				if tt.body != "" {
					w.Write([]byte(tt.body))
				}
				if tt.status != 0 || tt.body != "" {
					h["X-Value"][0] = "changed"
					h.Set("X-Late", "late")
					w.WriteHeader(http.StatusInternalServerError)
				}
			})
			res, err := Serve(handler, &Request{Method: "GET", Path: "/"})
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", res.StatusCode, tt.want)
			}
			if got := res.Headers["X-Value"]; len(got) != 2 || got[0] != "first" || got[1] != "second" {
				t.Errorf("X-Value = %v, want [first second]", got)
			}
			if _, ok := res.Headers["X-Late"]; ok {
				t.Error("response includes a header set after the first write")
			}
			if res.Body != base64.StdEncoding.EncodeToString([]byte(tt.body)) {
				t.Errorf("unexpected encoded body %q", res.Body)
			}
		})
	}
}
