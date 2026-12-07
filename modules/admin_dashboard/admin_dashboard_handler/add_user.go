package admin_dashboard_handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"nudge/modules/admin_dashboard/admin_dashboard_dto"
	"nudge/modules/admin_dashboard/admin_dashboard_service"
)

// CreateUser: POST /api/dashboard/admin/users. 201 + the new user row; 400
// invalid input; 409 already registered; 422 jira_account_not_found (the
// form then asks for the Jira account ID); 502 Jira unavailable.
func (h *adminDashboardHandlerImpl) CreateUser(c *gin.Context) {
	var in admin_dashboard_dto.AddUserInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data user tidak valid"})
		return
	}
	row, err := h.svc.AddUser(c.Request.Context(), in)
	switch {
	case err == nil:
		c.JSON(http.StatusCreated, row)
	case errors.Is(err, admin_dashboard_service.ErrInvalidUserInput):
		c.JSON(http.StatusBadRequest, gin.H{"error": errMessage(err)})
	case errors.Is(err, admin_dashboard_service.ErrUserExists):
		c.JSON(http.StatusConflict, gin.H{"error": "email sudah terdaftar"})
	case errors.Is(err, admin_dashboard_service.ErrJiraAccountNotFound):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "akun Jira dengan email ini tidak ditemukan", "code": "jira_account_not_found"})
	case errors.Is(err, admin_dashboard_service.ErrJiraUnavailable):
		c.JSON(http.StatusBadGateway, gin.H{"error": "Jira tidak bisa dihubungi, coba lagi"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal menambahkan user, coba lagi"})
	}
}

// errMessage is the part of a wrapped ErrInvalidUserInput after the
// sentinel, e.g. "email tidak valid".
func errMessage(err error) string {
	msg := err.Error()
	prefix := admin_dashboard_service.ErrInvalidUserInput.Error() + ": "
	if len(msg) > len(prefix) && msg[:len(prefix)] == prefix {
		return msg[len(prefix):]
	}
	return msg
}
