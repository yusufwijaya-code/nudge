package time_report

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"nudge/modules/auth/auth_dto"
	"nudge/modules/auth/auth_middleware"
	"nudge/modules/business_hours/business_hours_dto"
	"nudge/modules/jira_client/jira_client_dto"
	"nudge/modules/registration/registration_dto"
)

// recorder remembers whose data the report asked for.
type recorder struct {
	mu    sync.Mutex
	users []string
	creds []string
}

func (r *recorder) FindUserByEmail(_ context.Context, email string) (*registration_dto.User, bool, error) {
	r.mu.Lock()
	r.users = append(r.users, email)
	r.mu.Unlock()
	return &registration_dto.User{UserName: "Dev One", Email: email, JiraAccountID: "acc-1"}, true, nil
}

func (r *recorder) ResolveCredential(_ context.Context, email string) (*jira_client_dto.Credential, error) {
	r.mu.Lock()
	r.creds = append(r.creds, email)
	r.mu.Unlock()
	return nil, nil
}

func TestStartAs_ReadsTheTargetsDataButTheJobBelongsToTheAdmin(t *testing.T) {
	withSPRule(t)
	t.Cleanup(func() { jira_client_dto.SetRules(nil) })
	rec := &recorder{}
	s := NewService(Deps{
		Users: rec, Creds: rec, Jira: twoTickets(), Boards: fakeBoards{}, Leaves: fakeLeaves{},
		National: business_hours_dto.HolidayCalendar{Holidays: map[string]bool{}},
		Cap:      func() float64 { return 12 }, JiraBaseURL: "https://jira.example/",
		ActiveProjects: func() []string { return []string{"CORE", "OMS"} },
		Now:            func() time.Time { return at(2026, 11, 27, 9, 0) },
	})

	start, err := s.StartAs(context.Background(), "admin@esb.co.id", "dev@esb.co.id", Params{From: "2026-11-01", To: "2026-11-30", UserID: 5})
	if err != nil {
		t.Fatal(err)
	}
	var p Progress
	for i := 0; i < 1000; i++ {
		if p, err = s.Progress("admin@esb.co.id", start.ID); err != nil {
			t.Fatalf("the admin must reach their own job: %v", err)
		}
		if p.State != "running" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if p.State != "done" || p.Report == nil || p.Report.UserEmail != "dev@esb.co.id" {
		t.Fatalf("progress = %+v, want a finished report of dev@esb.co.id", p)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.users) == 0 || rec.users[0] != "dev@esb.co.id" || len(rec.creds) == 0 || rec.creds[0] != "dev@esb.co.id" {
		t.Errorf("user lookups %v, credential lookups %v: want the target's, not the admin's", rec.users, rec.creds)
	}
	if _, err := s.Progress("dev@esb.co.id", start.ID); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("the target must not reach the admin's job: err = %v", err)
	}
	if _, err := s.Result("dev@esb.co.id", start.ID); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("the target must not download the admin's PDF: err = %v", err)
	}
}

type fakeAPI struct {
	owner, target string
	asked         Params
	calls         int
}

func (f *fakeAPI) Start(_ context.Context, email string, p Params) (Progress, error) {
	return f.StartAs(context.Background(), email, email, p)
}
func (f *fakeAPI) StartAs(_ context.Context, owner, target string, p Params) (Progress, error) {
	f.owner, f.target, f.asked = owner, target, p
	f.calls++
	return Progress{ID: "job-1", State: "running"}, nil
}
func (f *fakeAPI) Progress(string, string) (Progress, error) { return Progress{}, nil }
func (f *fakeAPI) Cancel(string, string) error               { return nil }
func (f *fakeAPI) Result(string, string) (*Report, error)    { return nil, nil }

func postStart(h *Handler, me, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/reports/jobs", strings.NewReader(body))
	c.Set(auth_middleware.CurrentUserKey, auth_dto.Session{Email: me})
	h.start(c)
	return w
}

func adminsOf(admin string, users map[int64]string) Admins {
	return Admins{
		IsAdmin: func(email string) bool { return email == admin },
		EmailOf: func(_ context.Context, id int64) (string, bool, error) {
			e, ok := users[id]
			return e, ok, nil
		},
	}
}

const body = `{"from":"2026-11-01","to":"2026-11-30","userId":5}`

func TestStartHandler_AdminAsksForAnotherUser(t *testing.T) {
	api := &fakeAPI{}
	h := NewHandler(api).WithAdmins(adminsOf("admin@esb.co.id", map[int64]string{5: "dev@esb.co.id"}))
	w := postStart(h, "admin@esb.co.id", body)
	if w.Code != http.StatusAccepted || api.owner != "admin@esb.co.id" || api.target != "dev@esb.co.id" {
		t.Errorf("status %d owner %q target %q, want 202, the admin owning dev's report", w.Code, api.owner, api.target)
	}
}

func TestStartHandler_NonAdminCannotAskForAnotherUser(t *testing.T) {
	api := &fakeAPI{}
	h := NewHandler(api).WithAdmins(adminsOf("admin@esb.co.id", map[int64]string{5: "dev@esb.co.id"}))
	w := postStart(h, "dev2@esb.co.id", body)
	if w.Code != http.StatusForbidden || api.calls != 0 {
		t.Errorf("status %d calls %d, want 403 and no report", w.Code, api.calls)
	}
}

func TestStartHandler_WithoutAdminsConfiguredOtherUsersAreRefused(t *testing.T) {
	api := &fakeAPI{}
	w := postStart(NewHandler(api), "admin@esb.co.id", body)
	if w.Code != http.StatusForbidden || api.calls != 0 {
		t.Errorf("status %d calls %d, want 403 and no report", w.Code, api.calls)
	}
}

func TestStartHandler_UnknownUserIs404(t *testing.T) {
	api := &fakeAPI{}
	h := NewHandler(api).WithAdmins(adminsOf("admin@esb.co.id", map[int64]string{}))
	w := postStart(h, "admin@esb.co.id", body)
	if w.Code != http.StatusNotFound || api.calls != 0 {
		t.Errorf("status %d calls %d, want 404 and no report", w.Code, api.calls)
	}
}

func TestStartHandler_OwnReportNeedsNoAdminRights(t *testing.T) {
	api := &fakeAPI{}
	h := NewHandler(api)
	w := postStart(h, "dev@esb.co.id", `{"from":"2026-11-01","to":"2026-11-30"}`)
	if w.Code != http.StatusAccepted || api.owner != "dev@esb.co.id" || api.target != "dev@esb.co.id" {
		t.Errorf("status %d owner %q target %q, want 202 for their own data", w.Code, api.owner, api.target)
	}
}
