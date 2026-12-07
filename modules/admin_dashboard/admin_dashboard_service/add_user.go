package admin_dashboard_service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"

	"nudge/modules/admin_dashboard/admin_dashboard_dto"
	"nudge/modules/chat_app/chat_app_dto"
	"nudge/modules/chat_delivery"
)

var (
	// ErrInvalidUserInput carries a message safe to show to the admin.
	ErrInvalidUserInput = errors.New("invalid user input")
	// ErrUserExists means the email is already registered.
	ErrUserExists = errors.New("user already registered")
	// ErrJiraAccountNotFound means no Jira account matches the email.
	ErrJiraAccountNotFound = errors.New("jira account not found")
	// ErrJiraUnavailable means Jira could not be reached or is not configured.
	ErrJiraUnavailable = errors.New("jira lookup unavailable")
)

// JiraUserLookup resolves an email to a Jira accountId
// (jira_client_service.JiraClientService satisfies it).
type JiraUserLookup interface {
	LookupUserByEmail(ctx context.Context, email string) (accountID string, found bool, err error)
}

// SenderWriter stores a user's chosen chat sender
// (chat_app_repository.Repository satisfies it).
type SenderWriter interface {
	SetSender(ctx context.Context, email string, sender *string) error
}

// WithUserCreation enables AddUser: lookup resolves the Jira account and
// senders stores the chat sender chosen for the new user.
func WithUserCreation(lookup JiraUserLookup, senders SenderWriter) Option {
	return func(s *adminDashboardServiceImpl) {
		s.jiraLookup = lookup
		s.senders = senders
	}
}

var (
	emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	spacePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{3,64}$`)
)

// normalizeSpace accepts "5PPpiCAAAAE" or "spaces/5PPpiCAAAAE".
func normalizeSpace(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	id := strings.TrimPrefix(raw, "spaces/")
	if !spacePattern.MatchString(id) {
		return "", fmt.Errorf("%w: DM space ID tidak valid", ErrInvalidUserInput)
	}
	return "spaces/" + id, nil
}

// nameFromEmail turns "benni.simarmata@x" into "Benni Simarmata".
func nameFromEmail(email string) string {
	local := strings.SplitN(email, "@", 2)[0]
	parts := strings.FieldsFunc(local, func(r rune) bool { return r == '.' || r == '_' || r == '-' })
	for i, p := range parts {
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

// AddUser registers a user on an admin's behalf: Jira lookup (or the
// admin-supplied accountId), the user row, the optional DM space and the
// optional operator sender. Notifications start OFF like a normal sign-up.
func (s *adminDashboardServiceImpl) AddUser(ctx context.Context, in admin_dashboard_dto.AddUserInput) (admin_dashboard_dto.UserRow, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if !emailPattern.MatchString(email) {
		return admin_dashboard_dto.UserRow{}, fmt.Errorf("%w: email tidak valid", ErrInvalidUserInput)
	}
	space, err := normalizeSpace(in.DMSpaceID)
	if err != nil {
		return admin_dashboard_dto.UserRow{}, err
	}
	var sender *string
	switch in.Sender {
	case "", chat_app_dto.SenderNudge:
		// Automatic: Nudge once activated, operator otherwise.
	case chat_app_dto.SenderOperator:
		if chat_delivery.IsOperator(email, s.selfEmail) {
			return admin_dashboard_dto.UserRow{}, fmt.Errorf("%w: akun operator hanya bisa memakai Nudge", ErrInvalidUserInput)
		}
		v := chat_app_dto.SenderOperator
		sender = &v
	default:
		return admin_dashboard_dto.UserRow{}, fmt.Errorf("%w: pengirim harus nudge atau operator", ErrInvalidUserInput)
	}
	if sender != nil && space == "" {
		return admin_dashboard_dto.UserRow{}, fmt.Errorf("%w: pengirim operator butuh DM space ID", ErrInvalidUserInput)
	}

	if _, exists, err := s.registrationRepo.FindUserByEmail(ctx, email); err != nil {
		return admin_dashboard_dto.UserRow{}, err
	} else if exists {
		return admin_dashboard_dto.UserRow{}, ErrUserExists
	}

	accountID := strings.TrimSpace(in.JiraAccountID)
	if accountID == "" {
		if s.jiraLookup == nil {
			return admin_dashboard_dto.UserRow{}, ErrJiraUnavailable
		}
		id, found, err := s.jiraLookup.LookupUserByEmail(ctx, email)
		if err != nil {
			log.Printf("admin_dashboard_service: jira lookup for %s failed: %v", email, err)
			return admin_dashboard_dto.UserRow{}, ErrJiraUnavailable
		}
		if !found {
			return admin_dashboard_dto.UserRow{}, ErrJiraAccountNotFound
		}
		accountID = id
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = nameFromEmail(email)
	}
	if err := s.registrationRepo.UpsertUser(ctx, name, email, accountID); err != nil {
		return admin_dashboard_dto.UserRow{}, err
	}
	if space != "" {
		if err := s.registrationRepo.UpdateGoogleChatDMSpaceID(ctx, email, space); err != nil {
			return admin_dashboard_dto.UserRow{}, err
		}
	}
	if sender != nil && s.senders != nil {
		if err := s.senders.SetSender(ctx, email, sender); err != nil {
			return admin_dashboard_dto.UserRow{}, err
		}
	}

	user, found, err := s.registrationRepo.FindUserByEmail(ctx, email)
	if err != nil {
		return admin_dashboard_dto.UserRow{}, err
	}
	if !found {
		return admin_dashboard_dto.UserRow{}, ErrUserNotFound
	}
	s.welcome(email)
	return s.GetUser(ctx, user.UserID)
}

const welcomeText = `👋 Halo! Kamu sudah didaftarkan di Nudge oleh admin.

Notifikasi masih *mati* sampai kamu mengaktifkannya di dashboard Nudge (menu *Pengaturan*).

💡 Ketik */n-help* di sini untuk melihat command yang tersedia.`

// welcome DMs the new user, async and best-effort (like the sign-up note).
func (s *adminDashboardServiceImpl) welcome(email string) {
	if s.dmNotifier == nil || chat_delivery.IsOperator(email, s.selfEmail) {
		return
	}
	send := func() {
		if err := s.dmNotifier.SendPlainTextDM(context.Background(), email, welcomeText); err != nil {
			log.Printf("admin_dashboard_service: welcome DM to %s skipped: %v", email, err)
		}
	}
	if s.sendSync {
		send()
		return
	}
	go send()
}
