package qualityd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDeveloperQualityPanel(t *testing.T) {
	for _, role := range []string{"admin", "developer", "user"} {
		t.Run(role, func(t *testing.T) {
			me := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"data":{"id":2,"role":%q}}`, role)
			}))
			defer me.Close()
			s := Server{Origin: me.URL}
			req := httptest.NewRequest("GET", Prefix+"settings", nil)
			req.Header.Set("Authorization", "Bearer test")
			if s.admin(req) != (role != "user") {
				t.Fatalf("unexpected access for %s", role)
			}
		})
	}
}
