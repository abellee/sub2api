package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestAnnualRecap(t *testing.T) {
	root := t.TempDir()
	get := func(auth bool) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/v1/usage/recap/2026?user_id=100", nil)
		if auth {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		}
		AnnualRecap(root)(c)
		require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
		return w
	}
	require.Equal(t, 401, get(false).Code)
	require.Contains(t, get(true).Body.String(), "pending")
	v := "abcdef0123456789abcdef0123456789"
	require.NoError(t, os.Mkdir(filepath.Join(root, v), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(root, "current"), []byte(v), 0600))
	require.Contains(t, get(true).Body.String(), "empty")
	file := filepath.Join(root, v, "2.json")
	require.NoError(t, os.WriteFile(file, []byte("{\"state\":\"ready\",\"calls\":42}"), 0600))
	require.JSONEq(t, "{\"code\":0,\"message\":\"success\",\"data\":{\"state\":\"ready\",\"calls\":42}}", get(true).Body.String())
	require.NoError(t, os.WriteFile(file, []byte("{"), 0600))
	require.Equal(t, 503, get(true).Code)
}
