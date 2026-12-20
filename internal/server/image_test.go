package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/andboson/pitpat/internal/config"
	"github.com/andboson/pitpat/internal/imgcache"
	"github.com/andboson/pitpat/internal/mapillary"
	"github.com/andboson/pitpat/internal/nominatim"
)

func Test_Image(t *testing.T) {
	var calls int

	var mly *httptest.Server

	mly = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++

		switch r.URL.Path {
		case "/42":
			_, _ = w.Write([]byte(`{"thumb_2048_url":"` + mly.URL + `/cdn"}`))
		case "/cdn":
			_, _ = w.Write([]byte("jpegbytes"))
		case "/denied":
			_, _ = w.Write([]byte(`{"thumb_2048_url":"` + mly.URL + `/cdn403"}`))
		case "/cdn403":
			w.WriteHeader(http.StatusForbidden)
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(mly.Close)

	client := &mapillary.Client{HTTP: mly.Client(), BaseURL: mly.URL}
	cache, err := imgcache.New(t.TempDir(), 1<<20, func(ctx context.Context, id string) ([]byte, error) {
		return client.ImageBytes(ctx, "tok", id)
	})
	require.NoError(t, err)

	h, _ := Handler(NewEvents(), config.NewStore("", config.Config{MapillaryToken: "tok"}), client, nominatim.NewClient("test"), cache, nil, nil, nil)

	get := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		req.Host = localHost
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		return rec
	}

	for _, pass := range []string{"miss", "hit"} {
		rec := get("/img/42")
		require.Equal(t, http.StatusOK, rec.Code, pass)
		require.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"), pass)
		require.Equal(t, "jpegbytes", rec.Body.String(), pass)
	}

	require.Equal(t, 2, calls, "the hit made no request")

	require.Equal(t, http.StatusNotFound, get("/img/99").Code)
	require.Equal(t, http.StatusBadGateway, get("/img/500").Code)
	require.Equal(t, http.StatusBadGateway, get("/img/denied").Code, "a refused CDN link isn't the user's token")
	require.Equal(t, http.StatusBadRequest, get("/img/a.b").Code)
	require.Equal(t, http.StatusBadRequest, get("/img/..%2Fx").Code)
}

func Test_Image_noToken(t *testing.T) {
	cache, err := imgcache.New(t.TempDir(), 1<<20, func(context.Context, string) ([]byte, error) {
		t.Error("fetched without a token")

		return nil, nil
	})
	require.NoError(t, err)

	h, _ := Handler(NewEvents(), config.NewStore("", config.Default()), &mapillary.Client{}, nominatim.NewClient("test"), cache, nil, nil, nil)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/img/42", nil)
	req.Host = localHost
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusConflict, rec.Code)
	require.JSONEq(t, `{"error":"no_token"}`, rec.Body.String())
}
