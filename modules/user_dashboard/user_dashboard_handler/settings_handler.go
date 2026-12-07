package user_dashboard_handler

import (
	"errors"
	"log"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"

	"nudge/modules/jira_credential/jira_credential_dto"
	"nudge/modules/jira_credential/jira_credential_service"
	"nudge/modules/user_dashboard/user_dashboard_service"
	"nudge/modules/user_setting/user_setting_dto"
	"nudge/modules/user_setting/user_setting_service"
)

// SettingsTarget is the user whose settings a request reads or changes.
type SettingsTarget struct {
	UserID int64
	Email  string
}

// SettingsChangeKind names a write the SettingsHandler performed.
type SettingsChangeKind string

const (
	ChangeNotification      SettingsChangeKind = "notification"
	ChangeReset             SettingsChangeKind = "reset"
	ChangeMute              SettingsChangeKind = "mute"
	ChangeUnmute            SettingsChangeKind = "unmute"
	ChangeCredentialUpdated SettingsChangeKind = "credential_updated"
	ChangeCredentialDeleted SettingsChangeKind = "credential_deleted"
	// ChangeNotificationsSwitch: the master on/off switch (Tech Spec
	// "Notification On-Off Consent").
	ChangeNotificationsSwitch SettingsChangeKind = "notifications_switch"
	// ChangeChatSender: Pengaturan › Pengirim pesan (Tech Spec "Nudge
	// sebagai Google Chat App", US-7).
	ChangeChatSender SettingsChangeKind = "chat_sender"
)

// SettingsChange describes one successful write. BoardID 0 = the default
// scope / global mute (credential changes are always 0); Until is set for
// ChangeMute only.
type SettingsChange struct {
	Kind    SettingsChangeKind
	BoardID int64
	Until   *time.Time

	// Details for the user's own confirmation DM (SelfChangeListener); the
	// admin listener ignores them. Only filled when a listener is set.
	//
	// Before / After: the effective settings around a ChangeNotification
	// (Before nil when it couldn't be read).
	Before, After *user_setting_dto.UserSetting
	// Enabled: the master switch's new value (ChangeNotificationsSwitch).
	Enabled *bool
	// NoOp: the write left everything as it was (same switch value, a
	// board already on default, nothing to unmute / delete, same
	// notification settings).
	NoOp bool
}

// TargetResolver returns the request's target user. When it returns false
// it has already written the error response.
type TargetResolver func(c *gin.Context) (SettingsTarget, bool)

// ChangeListener is told about every successful write.
type ChangeListener func(c *gin.Context, target SettingsTarget, change SettingsChange)

// SettingsHandler serves the notification / mute / credential / board-list
// endpoints for ONE target user: the session's user on /api/dashboard, a
// path-selected user on /api/dashboard/admin/users/:userID (Tech Spec
// "Admin Panel Revamp"). Both mounts share this code so their request and
// response shapes can't drift apart.
type SettingsHandler struct {
	dashboardSvc   user_dashboard_service.UserDashboardService
	jiraCredential jira_credential_service.JiraCredentialService
	userSettings   user_setting_service.UserSettingService
	resolve        TargetResolver
	onChange       ChangeListener
}

// NewSettingsHandler builds a SettingsHandler; onChange may be nil.
func NewSettingsHandler(
	dashboardSvc user_dashboard_service.UserDashboardService,
	jiraCredential jira_credential_service.JiraCredentialService,
	userSettings user_setting_service.UserSettingService,
	resolve TargetResolver,
	onChange ChangeListener,
) *SettingsHandler {
	return &SettingsHandler{
		dashboardSvc:   dashboardSvc,
		jiraCredential: jiraCredential,
		userSettings:   userSettings,
		resolve:        resolve,
		onChange:       onChange,
	}
}

// SessionTarget resolves the logged-in user — identity only ever comes from
// the session on the user's own endpoints.
func SessionTarget(c *gin.Context) (SettingsTarget, bool) {
	u := currentUser(c)
	return SettingsTarget{UserID: u.UserID, Email: u.Email}, true
}

func (h *SettingsHandler) emit(c *gin.Context, target SettingsTarget, change SettingsChange) {
	if h.onChange != nil {
		h.onChange(c, target, change)
	}
}

// effectiveBefore reads the target's effective settings ahead of a write,
// for the change listener's NoOp / Before — nil without a listener or when
// the read fails (the change is then reported as a real one).
func (h *SettingsHandler) effectiveBefore(c *gin.Context, userID, boardID int64) *user_setting_dto.UserSetting {
	if h.onChange == nil {
		return nil
	}
	s, err := h.userSettings.GetEffective(c.Request.Context(), userID, boardID)
	if err != nil {
		return nil
	}
	return &s
}

// GetSettings returns the target's EFFECTIVE settings for the scope, both
// mute levels and the Jira credential status.
func (h *SettingsHandler) GetSettings(c *gin.Context) {
	boardID, ok := boardParam(c)
	if !ok {
		return
	}
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()

	setting, err := h.userSettings.GetEffective(ctx, target.UserID, boardID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load settings"})
		return
	}

	credentialMasked, hasCredential, _ := h.jiraCredential.MaskedPreview(ctx, target.UserID)
	var credentialExpiry string
	if hasCredential {
		if expiry, err := h.jiraCredential.Expiry(ctx, target.UserID); err == nil {
			credentialExpiry = jira_credential_dto.FormatExpiryDate(expiry)
		}
	}

	// A failed switch read must not trap the user in the consent pop up:
	// report "already chosen, on" (the legacy behavior) instead.
	notifSwitch, err := h.userSettings.NotificationSwitch(ctx, target.UserID)
	if err != nil {
		log.Printf("user_dashboard: notification switch of user %d: %v", target.UserID, err)
		notifSwitch = user_setting_dto.NotificationSwitch{Enabled: true, Chosen: true}
	}

	now := time.Now()
	scope := "board"
	var boardMute any
	if boardID == user_setting_dto.DefaultBoardID {
		scope = "default"
	} else {
		boardMute = muteStateJSON(setting.BoardMutedUntil, now)
	}

	c.JSON(http.StatusOK, gin.H{
		"scope":         scope,
		"boardId":       boardID,
		"useDefault":    setting.UseDefault,
		"notification":  notificationJSON(setting),
		"notifications": notificationSwitchJSON(notifSwitch),
		"mute": gin.H{
			"global": muteStateJSON(setting.MutedUntil, now),
			"board":  boardMute,
		},
		// Kept for older clients: the pre-budget tiers as before.
		"tierPreference": gin.H{"tiers": nonNil(setting.ReminderTiers)},
		"credential": gin.H{
			"hasCredential": hasCredential,
			"maskedPreview": credentialMasked,
			// "YYYY-MM-DD", "" when unknown: drives the expiry banner.
			"expiresAt": credentialExpiry,
		},
	})
}

func (h *SettingsHandler) UpdateNotification(c *gin.Context) {
	boardID, ok := boardParam(c)
	if !ok {
		return
	}
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	var in user_setting_dto.NotificationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	before := h.effectiveBefore(c, target.UserID, boardID)
	saved, err := h.userSettings.SaveNotification(c.Request.Context(), target.UserID, boardID, in)
	if err != nil {
		var verr *user_setting_dto.ValidationError
		if errors.As(err, &verr) {
			c.JSON(http.StatusBadRequest, gin.H{"error": verr.Message, "fields": gin.H{verr.Field: verr.Message}})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save settings"})
		return
	}
	after := saved
	h.emit(c, target, SettingsChange{
		Kind: ChangeNotification, BoardID: boardID, Before: before, After: &after,
		NoOp: before != nil && !(boardID != user_setting_dto.DefaultBoardID && before.UseDefault) && SameNotification(*before, saved),
	})
	c.JSON(http.StatusOK, notificationJSON(saved))
}

type notificationsSwitchRequest struct {
	Enabled *bool `json:"enabled"`
}

func notificationSwitchJSON(sw user_setting_dto.NotificationSwitch) gin.H {
	return gin.H{"enabled": sw.Enabled, "chosen": sw.Chosen}
}

// UpdateNotificationsSwitch stores the master on/off choice — from the
// consent pop up after login or from Pengaturan (Tech Spec "Notification
// On-Off Consent").
func (h *SettingsHandler) UpdateNotificationsSwitch(c *gin.Context) {
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	var in notificationsSwitchRequest
	if err := c.ShouldBindJSON(&in); err != nil || in.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "enabled wajib diisi (true/false)"})
		return
	}
	var prev *user_setting_dto.NotificationSwitch
	if h.onChange != nil {
		if p, err := h.userSettings.NotificationSwitch(c.Request.Context(), target.UserID); err == nil {
			prev = &p
		}
	}
	sw, err := h.userSettings.SetNotificationsEnabled(c.Request.Context(), target.UserID, *in.Enabled)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "gagal menyimpan pilihan notifikasi"})
		return
	}
	enabled := *in.Enabled
	h.emit(c, target, SettingsChange{
		Kind: ChangeNotificationsSwitch, Enabled: &enabled,
		NoOp: prev != nil && prev.Chosen && prev.Enabled == enabled,
	})
	c.JSON(http.StatusOK, notificationSwitchJSON(sw))
}

// ResetNotification makes a board follow the default again (AC3.4).
func (h *SettingsHandler) ResetNotification(c *gin.Context) {
	boardID, ok := boardParam(c)
	if !ok {
		return
	}
	if boardID == user_setting_dto.DefaultBoardID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "pilih board yang mau dikembalikan ke default"})
		return
	}
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	before := h.effectiveBefore(c, target.UserID, boardID)
	if err := h.userSettings.ResetToDefault(c.Request.Context(), target.UserID, boardID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reset settings"})
		return
	}
	h.emit(c, target, SettingsChange{Kind: ChangeReset, BoardID: boardID, NoOp: before != nil && before.UseDefault})
	setting, err := h.userSettings.GetEffective(c.Request.Context(), target.UserID, boardID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load settings"})
		return
	}
	c.JSON(http.StatusOK, notificationJSON(setting))
}

// Mute mutes globally (no board) or one board (AC4.1, AC4.2).
func (h *SettingsHandler) Mute(c *gin.Context) {
	boardID, ok := boardParam(c)
	if !ok {
		return
	}
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	var req muteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	now := time.Now()
	var until time.Time
	switch {
	case req.Minutes != nil && req.Until == "":
		if *req.Minutes < 1 || *req.Minutes > user_setting_dto.MaxMuteMinutes {
			c.JSON(http.StatusBadRequest, gin.H{"error": "durasi mute harus 1 sampai 1440 menit"})
			return
		}
		until = now.Add(time.Duration(*req.Minutes) * time.Minute)
	case req.Minutes == nil && req.Until == "tomorrow":
		until = user_setting_dto.TomorrowMorning(now)
	case req.Minutes == nil && req.Until == "forever":
		// Off until the user unmutes (the "matikan notif" switch).
		until = user_setting_dto.MuteForeverUntil
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "isi salah satu: minutes, until=\"tomorrow\", atau until=\"forever\""})
		return
	}

	if err := h.userSettings.MuteUntil(c.Request.Context(), target.UserID, boardID, until); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to mute"})
		return
	}
	h.emit(c, target, SettingsChange{Kind: ChangeMute, BoardID: boardID, Until: &until})
	c.JSON(http.StatusOK, muteActiveJSON(until))
}

func (h *SettingsHandler) Unmute(c *gin.Context) {
	boardID, ok := boardParam(c)
	if !ok {
		return
	}
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	before := h.effectiveBefore(c, target.UserID, boardID)
	if err := h.userSettings.Unmute(c.Request.Context(), target.UserID, boardID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to unmute"})
		return
	}
	noOp := false
	if before != nil {
		muted := before.MutedUntil
		if boardID != user_setting_dto.DefaultBoardID {
			muted = before.BoardMutedUntil
		}
		noOp = !user_setting_dto.MuteActive(muted, time.Now())
	}
	h.emit(c, target, SettingsChange{Kind: ChangeUnmute, BoardID: boardID, NoOp: noOp})
	c.JSON(http.StatusOK, gin.H{"active": false, "until": nil, "forever": false})
}

// GetBoard returns the target user's board (same JSON as the user's own
// /board) — the admin's read-only monitor of that user's tickets.
func (h *SettingsHandler) GetBoard(c *gin.Context) {
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	boardID, ok := boardParam(c)
	if !ok {
		return
	}
	board, err := h.dashboardSvc.GetMyBoard(c.Request.Context(), target.Email, boardID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load board"})
		return
	}
	c.JSON(http.StatusOK, boardResponse(board))
}

// ListBoards returns the board picker entries (AC1.1, AC1.2).
func (h *SettingsHandler) ListBoards(c *gin.Context) {
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()

	boards, err := h.dashboardSvc.ListBoards(ctx, target.Email)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load boards"})
		return
	}
	states, err := h.userSettings.BoardStates(ctx, target.UserID)
	if err != nil {
		states = map[int64]user_setting_service.BoardState{}
	}

	now := time.Now()
	out := make([]gin.H, 0, len(boards))
	listed := make(map[int64]bool, len(boards))
	for _, b := range boards {
		listed[b.BoardID] = true
		state := states[b.BoardID]
		out = append(out, gin.H{
			"boardId":           b.BoardID,
			"name":              b.Name,
			"projectKey":        b.ProjectKey,
			"activeSprint":      b.ActiveSprint,
			"ticketCount":       b.TicketCount,
			"reviewTracked":     b.ReviewTracked,
			"hasCustomSettings": state.Custom,
			"muted":             muteStateJSON(state.MutedUntil, now),
		})
	}

	// Boards outside the target's active sprints that still carry custom
	// settings or a running mute: they apply again as soon as the board
	// comes back, so Pengaturan must be able to show and undo them. Kept
	// out of "boards" so the navbar picker is unchanged.
	otherIDs := make([]int64, 0)
	for id, state := range states {
		if listed[id] || (!state.Custom && !user_setting_dto.MuteActive(state.MutedUntil, now)) {
			continue
		}
		otherIDs = append(otherIDs, id)
	}
	sort.Slice(otherIDs, func(i, j int) bool { return otherIDs[i] < otherIDs[j] })
	others := make([]gin.H, 0, len(otherIDs))
	for _, id := range otherIDs {
		state := states[id]
		name, projectKey := h.dashboardSvc.DescribeBoard(ctx, id)
		others = append(others, gin.H{
			"boardId":           id,
			"name":              name,
			"projectKey":        projectKey,
			"hasCustomSettings": state.Custom,
			"muted":             muteStateJSON(state.MutedUntil, now),
		})
	}
	c.JSON(http.StatusOK, gin.H{"boards": out, "otherBoards": others})
}

func (h *SettingsHandler) SaveCredential(c *gin.Context) {
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	var req saveCredentialRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.JiraEmail == "" || req.APIToken == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "jiraEmail and apiToken are required"})
		return
	}
	// Checked before anything is stored, so a bad date cannot half-save.
	expiresAt, err := jira_credential_dto.ParseExpiryDate(req.ExpiresAt, time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "tanggal kedaluwarsa tidak valid"})
		return
	}

	if err := h.jiraCredential.UpsertCredential(c.Request.Context(), target.UserID, req.JiraEmail, req.APIToken); err != nil {
		if err == jira_credential_service.ErrEncryptionKeyNotConfigured {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "fitur ini belum dikonfigurasi server, hubungi admin"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save credential"})
		return
	}
	// A new token never inherits the old token's date: set it, or clear it.
	if err := h.jiraCredential.SetExpiry(c.Request.Context(), target.UserID, expiresAt); err != nil {
		log.Printf("user_dashboard: saving the token expiry of user %d: %v", target.UserID, err)
	}
	h.emit(c, target, SettingsChange{Kind: ChangeCredentialUpdated})
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// SaveCredentialExpiry changes only the expiry day of the saved token, so a
// user can fill it in later without pasting the token again.
func (h *SettingsHandler) SaveCredentialExpiry(c *gin.Context) {
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	var req saveCredentialExpiryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expiresAt is required"})
		return
	}
	expiresAt, err := jira_credential_dto.ParseExpiryDate(req.ExpiresAt, time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "tanggal kedaluwarsa tidak valid"})
		return
	}
	if _, found, _ := h.jiraCredential.MaskedPreview(c.Request.Context(), target.UserID); !found {
		c.JSON(http.StatusNotFound, gin.H{"error": "belum ada Jira credential"})
		return
	}
	if err := h.jiraCredential.SetExpiry(c.Request.Context(), target.UserID, expiresAt); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save expiry"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "expiresAt": jira_credential_dto.FormatExpiryDate(expiresAt)})
}

func (h *SettingsHandler) DeleteCredential(c *gin.Context) {
	target, ok := h.resolve(c)
	if !ok {
		return
	}
	hadCredential := true
	if h.onChange != nil {
		if _, found, err := h.jiraCredential.MaskedPreview(c.Request.Context(), target.UserID); err == nil {
			hadCredential = found
		}
	}
	if err := h.jiraCredential.DeleteCredential(c.Request.Context(), target.UserID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete credential"})
		return
	}
	h.emit(c, target, SettingsChange{Kind: ChangeCredentialDeleted, NoOp: !hadCredential})
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
