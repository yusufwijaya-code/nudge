package admin_dashboard_handler

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"nudge/modules/admin_dashboard/admin_dashboard_service"
)

func TestCreateUser_StatusByError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"created", nil, http.StatusCreated},
		{"invalid", fmt.Errorf("%w: email tidak valid", admin_dashboard_service.ErrInvalidUserInput), http.StatusBadRequest},
		{"duplicate", admin_dashboard_service.ErrUserExists, http.StatusConflict},
		{"jira not found", admin_dashboard_service.ErrJiraAccountNotFound, http.StatusUnprocessableEntity},
		{"jira down", admin_dashboard_service.ErrJiraUnavailable, http.StatusBadGateway},
		{"other", errors.New("db"), http.StatusInternalServerError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeAdminDashboardService{addErr: tc.err}
			w, c := newAdminTestContext(http.MethodPost, "/users", `{"email":"a@esb.co.id","sender":"operator","dmSpaceId":"abc"}`, nil)
			NewAdminDashboardHandler(svc).CreateUser(c)
			if w.Code != tc.want {
				t.Errorf("status = %d, want %d (body %s)", w.Code, tc.want, w.Body.String())
			}
			if svc.addInput.Email != "a@esb.co.id" || svc.addInput.Sender != "operator" || svc.addInput.DMSpaceID != "abc" {
				t.Errorf("input not passed through: %+v", svc.addInput)
			}
		})
	}
}

func TestCreateUser_JiraNotFoundHasCode(t *testing.T) {
	svc := &fakeAdminDashboardService{addErr: admin_dashboard_service.ErrJiraAccountNotFound}
	w, c := newAdminTestContext(http.MethodPost, "/users", `{"email":"a@esb.co.id"}`, nil)
	NewAdminDashboardHandler(svc).CreateUser(c)
	if !strings.Contains(w.Body.String(), `"code":"jira_account_not_found"`) {
		t.Errorf("body = %s, want code jira_account_not_found (the form keys off it)", w.Body.String())
	}
}

func TestCreateUser_InvalidMessageIsShownAndBadJSONIs400(t *testing.T) {
	svc := &fakeAdminDashboardService{addErr: fmt.Errorf("%w: email tidak valid", admin_dashboard_service.ErrInvalidUserInput)}
	w, c := newAdminTestContext(http.MethodPost, "/users", `{"email":"x"}`, nil)
	NewAdminDashboardHandler(svc).CreateUser(c)
	if !strings.Contains(w.Body.String(), `"email tidak valid"`) {
		t.Errorf("body = %s, want the validation message", w.Body.String())
	}
	w, c = newAdminTestContext(http.MethodPost, "/users", `{`, nil)
	NewAdminDashboardHandler(svc).CreateUser(c)
	if w.Code != http.StatusBadRequest {
		t.Errorf("bad json status = %d, want 400", w.Code)
	}
}
