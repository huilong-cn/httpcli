package httpcli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ziipin-server/niuhe"
)

type testCtxKey string

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestJsonPostContext(t *testing.T) {
	cli := DefaultHttpClient()
	origTransport := cli.Transport
	cli.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if v, ok := req.Context().Value(testCtxKey("trace")).(string); ok {
			req.Header.Set("X-Test-Trace", v)
		}
		return origTransport.RoundTrip(req)
	})
	t.Cleanup(func() {
		cli.Transport = origTransport
	})

	var gotTrace, gotServerType string
	var returnBizErr bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTrace = r.Header.Get("X-Test-Trace")
		gotServerType = r.Header.Get("Server-Type")
		w.Header().Set("Content-Type", "application/json")
		if returnBizErr {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"result":  1001,
				"message": "biz err",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"result": 0,
			"data":   map[string]interface{}{"ok": true},
		})
	}))
	defer srv.Close()

	// 1. 携带 ctx 透传到 Transport
	ctx := context.WithValue(context.Background(), testCtxKey("trace"), "trace-123")
	header := Header()
	header.Add("Server-Type", "user_svr")
	var rsp struct {
		OK bool `json:"ok"`
	}
	if err := cli.JsonPostContext(ctx, srv.URL, map[string]int{"a": 1}, &rsp, header); err != nil {
		t.Fatalf("JsonPostContext failed: %v", err)
	}
	if !rsp.OK || gotTrace != "trace-123" || gotServerType != "user_svr" {
		t.Fatalf("unexpected result: ok=%v trace=%q serverType=%q", rsp.OK, gotTrace, gotServerType)
	}

	// 2. nil ctx 与旧 JsonPost 兼容
	gotTrace = ""
	if err := cli.JsonPostContext(nil, srv.URL, map[string]int{"b": 2}, &rsp, header); err != nil {
		t.Fatalf("JsonPostContext(nil, ...) failed: %v", err)
	}
	if err := cli.JsonPost(srv.URL, map[string]int{"c": 3}, &rsp, header); err != nil {
		t.Fatalf("legacy JsonPost failed: %v", err)
	}

	// 3. 业务错误解包为 niuhe.ICommError
	returnBizErr = true
	err := cli.JsonPostContext(ctx, srv.URL, map[string]int{"d": 4}, &rsp, header)
	var commErr niuhe.ICommError
	if !errors.As(err, &commErr) || commErr.GetCode() != 1001 {
		t.Fatalf("expected niuhe.ICommError(1001), got %T %v", err, err)
	}
}
