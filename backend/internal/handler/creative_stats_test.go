package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestCreativeAdminDailyStats(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer db.Close()
	h := MediaHubController{creative: &Creative{db: db}}
	router := gin.New()
	h.RegisterAdmin(router.Group("/admin"))
	get := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/admin/media-service/creative/stats", nil))
		return w
	}
	start := timezone.Today()
	mock.ExpectQuery("WITH calls AS").WithArgs(start, start.AddDate(0, 0, 1)).WillReturnRows(
		sqlmock.NewRows([]string{"total", "succeeded", "failed", "images", "videos"}).AddRow(12, 7, 3, 8, 4))
	w := get()
	require.Equal(t, http.StatusOK, w.Code)
	data := gjson.Get(w.Body.String(), "data")
	require.Equal(t, start.Format("2006-01-02"), data.Get("date").String())
	require.Equal(t, start.Location().String(), data.Get("timezone").String())
	for key, n := range map[string]int64{"total": 12, "succeeded": 7, "failed": 3, "pending": 2, "images": 8, "videos": 4, "unclassified": 0} {
		require.Equal(t, gjson.Number, data.Get(key).Type, key)
		require.Equal(t, n, data.Get(key).Int(), key)
	}
	mock.ExpectQuery("WITH calls AS").WillReturnError(errors.New("database unavailable"))
	w = get()
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.NotContains(t, w.Body.String(), "database unavailable")
	require.NoError(t, mock.ExpectationsWereMet())
}
