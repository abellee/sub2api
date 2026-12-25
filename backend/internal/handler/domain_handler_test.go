package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDomainAccessGate(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	h := DomainHandler{Service: service.NewDomainService(db, nil, &service.UserService{})}
	for _, tc := range []struct {
		fn   gin.HandlerFunc
		role string
		code int
	}{
		{h.Access, "user", 200}, {h.Apply, "user", 403}, {h.Search, "user", 403}, {h.Check, "user", 403}, {h.Mine, "user", 403}, {h.Access, "admin", 200}, {h.Search, "admin", 503},
	} {
		mock.ExpectQuery("SELECT visibility").WillReturnRows(sqlmock.NewRows([]string{"visibility", "user_ids", "account_id", "token_encrypted", "multiplier", "fee", "suffixes", "usd_to_cny_rate", "round_up"}).AddRow("selected", "{}", "", "", "1", "0", "{}", "0", false))
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/?q=test.com", nil)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		c.Set(string(middleware.ContextKeyUserRole), tc.role)
		tc.fn(c)
		require.Equal(t, tc.code, w.Code, w.Body.String())
		if tc.code == 200 {
			if tc.role == "admin" {
				require.Contains(t, w.Body.String(), `"visible":true`)
			} else {
				require.Contains(t, w.Body.String(), `"visible":false`)
			}
			require.NotContains(t, w.Body.String(), "user_ids")
		}
	}
	require.NoError(t, mock.ExpectationsWereMet())
}
