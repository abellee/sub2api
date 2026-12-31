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
		reports, err := os.OpenRoot(root)
		if errors.Is(err, os.ErrNotExist) {
			response.Success(c, gin.H{"state": "pending"})
			return
		}
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "Report unavailable")
			return
		}
		defer func() { _ = reports.Close() }()
		version, err := reports.ReadFile("current")
		if errors.Is(err, os.ErrNotExist) {
			response.Success(c, gin.H{"state": "pending"})
			return
		}
		if err == nil && len(version) == 32 && filepath.IsLocal(string(version)) && filepath.Base(string(version)) == string(version) {
			data, readErr := reports.ReadFile(filepath.Join(string(version), strconv.FormatInt(subject.UserID, 10)+".json"))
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

// ClaimAnnualRecapPrompt records the first visit or prompt across sessions.
// Keep the marker outside the read-only snapshots so a refresh cannot reset it.
func ClaimAnnualRecapPrompt(directory string) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok {
			response.Unauthorized(c, "User not authenticated")
			return
		}
		err := os.MkdirAll(directory, 0700)
		if err == nil {
			err = os.Mkdir(filepath.Join(directory, strconv.FormatInt(subject.UserID, 10)), 0700)
			if err == nil || errors.Is(err, os.ErrExist) {
				response.Success(c, gin.H{"show": err == nil})
				return
			}
		}
		response.Error(c, http.StatusServiceUnavailable, "Report reminder unavailable")
	}
}

// AnnualRecapInvite returns only the current invitation code. Opening a poster
// does not need the invitee list or a settlement of frozen affiliate balances.
func (h *UserHandler) AnnualRecapInvite(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	affiliate, err := h.affiliateService.EnsureUserAffiliate(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"aff_code": affiliate.AffCode})
}
