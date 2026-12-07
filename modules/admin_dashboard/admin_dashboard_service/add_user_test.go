package admin_dashboard_service

import (
	"context"
	"errors"
	"testing"

	"nudge/modules/admin_dashboard/admin_dashboard_dto"
	"nudge/modules/chat_dm_notifier/chat_dm_notifier_service"
	"nudge/modules/registration/registration_dto"
)

// addRepo is a stateful registration repo: UpsertUser makes the user
// findable, like the real table.
type addRepo struct {
	fakeRegistrationRepoForAdmin
	byEmail  map[string]*registration_dto.User
	spaceFor map[string]string
	upserted []string
}

func newAddRepo() *addRepo {
	return &addRepo{byEmail: map[string]*registration_dto.User{}, spaceFor: map[string]string{}}
}

func (r *addRepo) UpsertUser(ctx context.Context, name, email, jiraAccountID string) error {
	r.upserted = append(r.upserted, email+"|"+name+"|"+jiraAccountID)
	r.byEmail[email] = &registration_dto.User{UserID: int64(len(r.byEmail) + 1), UserName: name, Email: email, FlagActive: true, JiraAccountID: jiraAccountID}
	return nil
}
func (r *addRepo) FindUserByEmail(ctx context.Context, email string) (*registration_dto.User, bool, error) {
	u, ok := r.byEmail[email]
	return u, ok, nil
}
func (r *addRepo) UpdateGoogleChatDMSpaceID(ctx context.Context, email, spaceID string) error {
	r.spaceFor[email] = spaceID
	return nil
}
func (r *addRepo) FindAll(ctx context.Context) ([]registration_dto.User, error) {
	var out []registration_dto.User
	for _, u := range r.byEmail {
		out = append(out, *u)
	}
	return out, nil
}

type fakeLookup struct {
	id    string
	found bool
	err   error
	calls int
}

func (f *fakeLookup) LookupUserByEmail(ctx context.Context, email string) (string, bool, error) {
	f.calls++
	return f.id, f.found, f.err
}

type fakeSenders struct{ got map[string]string }

func (f *fakeSenders) SetSender(ctx context.Context, email string, sender *string) error {
	if f.got == nil {
		f.got = map[string]string{}
	}
	if sender != nil {
		f.got[email] = *sender
	}
	return nil
}

func newAddSvc(repo *addRepo, lookup *fakeLookup, senders *fakeSenders, dm *fakeChatDMNotifierForAdmin) *adminDashboardServiceImpl {
	// A nil *fake inside the interface is not a nil interface, so only pass dm
	// when there is one (nil = DM not configured on this server).
	var notifier chat_dm_notifier_service.ChatDMNotifierService
	if dm != nil {
		notifier = dm
	}
	svc := NewAdminDashboardService(repo, &fakeJiraCredentialForAdmin{}, notifier, "yusuf@esb.co.id", WithUserCreation(lookup, senders)).(*adminDashboardServiceImpl)
	svc.sendSync = true
	return svc
}

func TestAddUser_FriendWithOperatorSender(t *testing.T) {
	repo, lookup, senders, dm := newAddRepo(), &fakeLookup{id: "712020:abc", found: true}, &fakeSenders{}, &fakeChatDMNotifierForAdmin{}
	svc := newAddSvc(repo, lookup, senders, dm)

	row, err := svc.AddUser(context.Background(), admin_dashboard_dto.AddUserInput{
		Email: " Benni.Simarmata@esb.co.id ", DMSpaceID: "5PPpiCAAAAE", Sender: "operator",
	})
	if err != nil {
		t.Fatalf("AddUser error: %v", err)
	}
	if row.Email != "benni.simarmata@esb.co.id" || row.UserName != "Benni Simarmata" || row.JiraAccountID != "712020:abc" {
		t.Errorf("row = %+v", row)
	}
	if repo.spaceFor["benni.simarmata@esb.co.id"] != "spaces/5PPpiCAAAAE" {
		t.Errorf("space = %q, want spaces/5PPpiCAAAAE", repo.spaceFor["benni.simarmata@esb.co.id"])
	}
	if senders.got["benni.simarmata@esb.co.id"] != "operator" {
		t.Errorf("sender not stored: %v", senders.got)
	}
	if len(dm.sentTo) != 1 || dm.sentTo[0] != "benni.simarmata@esb.co.id" {
		t.Errorf("welcome DM sentTo = %v", dm.sentTo)
	}
}

func TestAddUser_SpaceAcceptsFullResourceName(t *testing.T) {
	repo := newAddRepo()
	svc := newAddSvc(repo, &fakeLookup{id: "x", found: true}, &fakeSenders{}, nil)
	if _, err := svc.AddUser(context.Background(), admin_dashboard_dto.AddUserInput{Email: "a@esb.co.id", DMSpaceID: "spaces/AbC-123"}); err != nil {
		t.Fatal(err)
	}
	if repo.spaceFor["a@esb.co.id"] != "spaces/AbC-123" {
		t.Errorf("space = %q", repo.spaceFor["a@esb.co.id"])
	}
}

func TestAddUser_Validation(t *testing.T) {
	cases := map[string]admin_dashboard_dto.AddUserInput{
		"bad email":               {Email: "nope"},
		"bad space":               {Email: "a@esb.co.id", DMSpaceID: "spaces/a b"},
		"bad sender":              {Email: "a@esb.co.id", Sender: "robot"},
		"operator without space":  {Email: "a@esb.co.id", Sender: "operator"},
		"operator account itself": {Email: "yusuf@esb.co.id", DMSpaceID: "abc", Sender: "operator"},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			repo, lookup := newAddRepo(), &fakeLookup{id: "x", found: true}
			_, err := newAddSvc(repo, lookup, &fakeSenders{}, nil).AddUser(context.Background(), in)
			if !errors.Is(err, ErrInvalidUserInput) {
				t.Errorf("err = %v, want ErrInvalidUserInput", err)
			}
			if len(repo.upserted) != 0 || lookup.calls != 0 {
				t.Errorf("must fail before touching Jira or the DB (upserted=%v lookups=%d)", repo.upserted, lookup.calls)
			}
		})
	}
}

func TestAddUser_DuplicateEmail(t *testing.T) {
	repo := newAddRepo()
	repo.byEmail["a@esb.co.id"] = &registration_dto.User{UserID: 9, Email: "a@esb.co.id"}
	_, err := newAddSvc(repo, &fakeLookup{id: "x", found: true}, &fakeSenders{}, nil).AddUser(context.Background(), admin_dashboard_dto.AddUserInput{Email: "a@esb.co.id"})
	if !errors.Is(err, ErrUserExists) {
		t.Errorf("err = %v, want ErrUserExists", err)
	}
}

func TestAddUser_JiraNotFoundThenManualAccountID(t *testing.T) {
	repo, lookup := newAddRepo(), &fakeLookup{found: false}
	svc := newAddSvc(repo, lookup, &fakeSenders{}, nil)

	_, err := svc.AddUser(context.Background(), admin_dashboard_dto.AddUserInput{Email: "a@esb.co.id"})
	if !errors.Is(err, ErrJiraAccountNotFound) {
		t.Fatalf("err = %v, want ErrJiraAccountNotFound", err)
	}
	if len(repo.upserted) != 0 {
		t.Errorf("nothing may be saved when Jira has no match: %v", repo.upserted)
	}

	row, err := svc.AddUser(context.Background(), admin_dashboard_dto.AddUserInput{Email: "a@esb.co.id", JiraAccountID: "712020:manual"})
	if err != nil {
		t.Fatalf("manual accountId: %v", err)
	}
	if row.JiraAccountID != "712020:manual" || lookup.calls != 1 {
		t.Errorf("row = %+v lookups = %d (manual id must skip the lookup)", row, lookup.calls)
	}
}

func TestAddUser_JiraErrorIsUnavailable(t *testing.T) {
	repo := newAddRepo()
	_, err := newAddSvc(repo, &fakeLookup{err: errors.New("timeout")}, &fakeSenders{}, nil).AddUser(context.Background(), admin_dashboard_dto.AddUserInput{Email: "a@esb.co.id"})
	if !errors.Is(err, ErrJiraUnavailable) {
		t.Errorf("err = %v, want ErrJiraUnavailable", err)
	}
}
