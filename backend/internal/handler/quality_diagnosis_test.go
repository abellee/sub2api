package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestQualityDiagnosisRejectsInvalidParameters(t *testing.T) {
	h := &QualityHandler{}
	for _, query := range []string{
		"group=0&minutes=30&cache=70&first=5&error=5",
		"group=2&minutes=45&cache=70&first=5&error=5",
		"group=2&minutes=30&cache=101&first=5&error=5",
		"group=2&minutes=30&cache=70&first=0&error=5",
		"group=2&minutes=30&cache=70&first=5&error=-1",
		"group=2&minutes=30&first=5&error=5",
		"group=2&minutes=30&cache=70&first=5",
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/diagnosis?"+query, nil)
		h.Diagnose(c)
		require.Equal(t, http.StatusBadRequest, w.Code, query)
	}
}
