package helper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHttpHelperImpl_DoRequest_ContentType(t *testing.T) {
	t.Run("json content type for request with body", func(t *testing.T) {
		var contentType, requestBody string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			contentType = r.Header.Get("Content-Type")
			bs, _ := io.ReadAll(r.Body)
			requestBody = string(bs)
			w.WriteHeader(http.StatusCreated)
		}))
		t.Cleanup(srv.Close)

		body := map[string]string{"routing_key": "key"}
		_, err := NewHttpHelper().DoRequest(context.Background(), http.MethodPost, srv.URL+"/api/bindings/vhost/e/exchange/q/queue",
			"guest", "guest", body, []int{http.StatusCreated}, "error creating binding")

		assert.NoError(t, err)
		assert.Equal(t, "application/json", contentType)
		assert.JSONEq(t, `{"routing_key":"key"}`, requestBody)
	})

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		t.Run("no content type for "+method+" without body", func(t *testing.T) {
			var contentType, requestBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				contentType = r.Header.Get("Content-Type")
				bs, _ := io.ReadAll(r.Body)
				requestBody = string(bs)
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(srv.Close)

			_, err := NewHttpHelper().DoRequest(context.Background(), method, srv.URL+"/api/vhosts/vhost",
				"guest", "guest", nil, []int{http.StatusOK}, "error requesting vhost")

			assert.NoError(t, err)
			assert.Empty(t, contentType)
			assert.Empty(t, requestBody)
		})
	}
}
