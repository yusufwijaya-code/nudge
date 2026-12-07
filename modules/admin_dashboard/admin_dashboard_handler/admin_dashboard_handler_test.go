package admin_dashboard_handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"nudge/modules/admin_dashboard/admin_dashboard_dto"
	"nudge/modules/admin_dashboard/admin_dashboard_service"
	"nudge/modules/auth/auth_dto"
	"nudge/modules/auth/auth_middleware"
)

type fakeAdminDashboardService struct {
	users                []admin_dashboard_dto.UserRow
	err                  error
	setActiveErr         error
	lastSetActiveArgs    [3]int64 // acting, target, active(as 0/1)
	deleteUserErr        error
	lastDeletedUserID    int64
	updatedAccountID     string
	deletedCredID        int64
	broadcastResult      admin_dashboard_dto.BroadcastResult
	broadcastErr         error
	lastBroadcastMessage string

	addInput      admin_dashboard_dto.AddUserInput
	addErr        error
	user          admin_dashboard_dto.UserRow
	getUserErr    error
	lastGetUserID int64
	notified      []notifyCall
}

type notifyCall struct {
	actingUserID, targetUserID int64
	actingEmail, targetEmail   string
	change                     admin_dashboard_dto.UserChange
}

func (f *fakeAdminDashboardService) NotifyUserChanged(actingUserID int64, actingEmail string, targetUserID int64, targetEmail string, change admin_dashboard_dto.UserChange) {
	f.notified = append(f.notified, notifyCall{actingUserID, targetUserID, actingEmail, targetEmail, change})
}

func (f *fakeAdminDashboardService) AddUser(ctx context.Context, in admin_dashboard_dto.AddUserInput) (admin_dashboard_dto.UserRow, error) {
	f.addInput = in
	return f.user, f.addErr
}

func (f *fakeAdminDashboardService) GetUser(ctx context.Context, userID int64) (admin_dashboard_dto.UserRow, error) {
	f.lastGetUserID = userID
	return f.user, f.getUserErr
}

func (f *fakeAdminDashboardService) ListUsers(ctx context.Context) ([]admin_dashboard_dto.UserRow, error) {
	return f.users, f.err
}
func (f *fakeAdminDashboardService) SetActive(ctx context.Context, actingUserID, targetUserID int64, active bool) error {
	activeInt := int64(0)
	if active {
		activeInt = 1
	}
	f.lastSetActiveArgs = [3]int64{actingUserID, targetUserID, activeInt}
	return f.setActiveErr
}
func (f *fakeAdminDashboardService) UpdateJiraAccountID(ctx context.Context, targetUserID int64, newAccountID string) error {
	f.updatedAccountID = newAccountID
	return nil
}
func (f *fakeAdminDashboardService) DeleteUser(ctx context.Context, actingUserID, targetUserID int64) error {
	f.lastDeletedUserID = targetUserID
	return f.deleteUserErr
}
func (f *fakeAdminDashboardService) DeleteUserCredential(ctx context.Context, targetUserID int64) error {
	f.deletedCredID = targetUserID
	return nil
}
func (f *fakeAdminDashboardService) BroadcastMessage(ctx context.Context, message string) (admin_dashboard_dto.BroadcastResult, error) {
	f.lastBroadcastMessage = message
	return f.broadcastResult, f.broadcastErr
}

func newAdminTestContext(method, path, body string, params gin.Params) (*httptest.ResponseRecorder, *gin.Context) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	if body != "" {
		c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
	} else {
		c.Request = httptest.NewRequest(method, path, nil)
	}
	c.Params = params
	c.Set(auth_middleware.CurrentUserKey, auth_dto.Session{UserID: 1, Email: "yusuf.wijaya@esb.co.id"})
	return w, c
}

func TestToggleActive_CallsServiceWithActingAndTargetID(t *testing.T) {
	svc := &fakeAdminDashboardService{}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("POST", "/dashboard/admin/users/2/active", `{"active":false}`, gin.Params{{Key: "userID", Value: "2"}})
	handler.ToggleActive(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if svc.lastSetActiveArgs != [3]int64{1, 2, 0} {
		t.Errorf("SetActive args = %v, want [actingUserID=1 targetUserID=2 active=0]", svc.lastSetActiveArgs)
	}
}

func TestToggleActive_ReturnsBadRequestOnSelfLockout(t *testing.T) {
	svc := &fakeAdminDashboardService{setActiveErr: admin_dashboard_service.ErrCannotModifySelf}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("POST", "/dashboard/admin/users/1/active", `{"active":false}`, gin.Params{{Key: "userID", Value: "1"}})
	handler.ToggleActive(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d (spec self-lockout guard)", w.Code, http.StatusBadRequest)
	}
}

func TestEditJiraAccountID_UpdatesService(t *testing.T) {
	svc := &fakeAdminDashboardService{}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("POST", "/dashboard/admin/users/2/jira-account-id", `{"jiraAccountId":"acc-new"}`, gin.Params{{Key: "userID", Value: "2"}})
	handler.EditJiraAccountID(c)

	if w.Code != http.StatusOK || svc.updatedAccountID != "acc-new" {
		t.Errorf("status=%d updatedAccountID=%q, want 200 and acc-new", w.Code, svc.updatedAccountID)
	}
}

func TestDeleteUser_DelegatesToService(t *testing.T) {
	svc := &fakeAdminDashboardService{}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("DELETE", "/dashboard/admin/users/2", "", gin.Params{{Key: "userID", Value: "2"}})
	handler.DeleteUser(c)

	if w.Code != http.StatusOK || svc.lastDeletedUserID != 2 {
		t.Errorf("status=%d deletedUserID=%d, want 200 and 2", w.Code, svc.lastDeletedUserID)
	}
}

func TestDeleteUserCredential_DelegatesToService(t *testing.T) {
	svc := &fakeAdminDashboardService{}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("DELETE", "/dashboard/admin/users/2/credential", "", gin.Params{{Key: "userID", Value: "2"}})
	handler.DeleteUserCredential(c)

	if w.Code != http.StatusOK || svc.deletedCredID != 2 {
		t.Errorf("status=%d deletedCredID=%d, want 200 and 2", w.Code, svc.deletedCredID)
	}
}

func TestBroadcastMessage_SendsTrimmedMessageAndReturnsResult(t *testing.T) {
	svc := &fakeAdminDashboardService{broadcastResult: admin_dashboard_dto.BroadcastResult{SentCount: 3}}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("POST", "/dashboard/admin/broadcast", `{"message":"  Ada fitur baru!  "}`, nil)
	handler.BroadcastMessage(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if svc.lastBroadcastMessage != "Ada fitur baru!" {
		t.Errorf("lastBroadcastMessage = %q, want trimmed %q", svc.lastBroadcastMessage, "Ada fitur baru!")
	}
	if !strings.Contains(w.Body.String(), `"sentCount":3`) {
		t.Errorf("body = %q, want it to include sentCount", w.Body.String())
	}
}

func TestBroadcastMessage_RejectsEmptyMessage(t *testing.T) {
	svc := &fakeAdminDashboardService{}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("POST", "/dashboard/admin/broadcast", `{"message":"   "}`, nil)
	handler.BroadcastMessage(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 for a blank message", w.Code)
	}
	if svc.lastBroadcastMessage != "" {
		t.Error("service must not be called for a blank message")
	}
}

func TestBroadcastMessage_ReturnsServiceUnavailableWhenDMNotConfigured(t *testing.T) {
	svc := &fakeAdminDashboardService{broadcastErr: admin_dashboard_service.ErrDMNotConfigured}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("POST", "/dashboard/admin/broadcast", `{"message":"Ada fitur baru!"}`, nil)
	handler.BroadcastMessage(c)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
}

func TestListUsers_ReturnsUsersAsJSON(t *testing.T) {
	svc := &fakeAdminDashboardService{users: []admin_dashboard_dto.UserRow{
		{UserID: 2, Email: "dev@esb.co.id", FlagActive: true, HasCredential: true, CredentialMasked: "••••ab3f"},
	}}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("GET", "/api/dashboard/admin/users", "", nil)
	handler.ListUsers(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"email":"dev@esb.co.id"`) || !strings.Contains(w.Body.String(), `"credentialMasked":"••••ab3f"`) {
		t.Errorf("body missing user row: %s", w.Body.String())
	}
}

func TestListUsers_ReturnsServerErrorWhenServiceFails(t *testing.T) {
	svc := &fakeAdminDashboardService{err: errors.New("db down")}
	handler := NewAdminDashboardHandler(svc)

	w, c := newAdminTestContext("GET", "/api/dashboard/admin/users", "", nil)
	handler.ListUsers(c)

	if w.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", w.Code)
	}
}
