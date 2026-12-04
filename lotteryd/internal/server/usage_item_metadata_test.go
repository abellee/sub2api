package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsageItemMetadataRequiresUserAndRejectsInvalidIDs(t *testing.T) {
	h := New(nil, "metadata-test", "test").Handler()
	for _, authenticated := range []bool{false, true} {
		r := httptest.NewRequest(http.MethodPost, "/v1/points/items/metadata", strings.NewReader(`{"ids":[-1]}`))
		if authenticated {
			r.Header.Set("Authorization", "Bearer "+signJWT("metadata-test", 2, "user"))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if authenticated {
			require.Equal(t, 400, w.Code)
		} else {
			require.Equal(t, 401, w.Code)
		}
	}
}
