package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// AnnualRecap serves only the signed-in user's precomputed report. The offline
// publisher atomically swaps current after writing the entire generation.
func AnnualRecap(root string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok {
			response.Unauthorized(c, "User not authenticated")
			return
		}
		version, err := os.ReadFile(filepath.Join(root, "current"))
		if errors.Is(err, os.ErrNotExist) {
			response.Success(c, gin.H{"state": "pending"})
			return
		}
		if err == nil && len(version) == 32 && filepath.IsLocal(string(version)) && filepath.Base(string(version)) == string(version) {
			data, readErr := os.ReadFile(filepath.Join(root, string(version), strconv.FormatInt(subject.UserID, 10)+".json"))
			if errors.Is(readErr, os.ErrNotExist) {
				response.Success(c, gin.H{"state": "empty"})
				return
			}
			if readErr == nil && json.Valid(data) {
				response.Success(c, json.RawMessage(data))
				return
			}
		}
		response.Error(c, http.StatusServiceUnavailable, "Report unavailable")
	}
}
