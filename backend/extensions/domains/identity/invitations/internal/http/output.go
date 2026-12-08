package http

import "time"

type InvitationData struct {
	InvitationID string `json:"invitationId"`
	Code         string `json:"code"`
	Note         string `json:"note,omitempty"`
	CreatedAt    string `json:"createdAt"`
}

type InvitationListItemData struct {
	InvitationID      string `json:"invitationId"`
	Code              string `json:"code"`
	Status            string `json:"status,omitempty"`
	CreatorUID        int64  `json:"creatorUid,omitempty"`
	CreatorAccountID  string `json:"creatorAccountId,omitempty"`
	Note              string `json:"note,omitempty"`
	CreatedAt         string `json:"createdAt"`
	Disabled          bool   `json:"disabled"`
	AssigneeUID       *int64 `json:"assigneeUid,omitempty"`
	AssigneeAccountID string `json:"assigneeAccountId,omitempty"`
	UsedAt            string `json:"usedAt,omitempty"`
}

type AdminCreateInvitationsRequest struct {
	Count int    `json:"count"`
	Note  string `json:"note,omitempty"`
}

type AvailabilityData struct {
	Code      string `json:"code"`
	Available bool   `json:"available"`
}

type AdminInvitationData struct {
	InvitationID      string `json:"invitationId,omitempty"`
	Code              string `json:"code"`
	Status            string `json:"status"`
	CreatorUID        int64  `json:"creatorUid,omitempty"`
	CreatorAccountID  string `json:"creatorAccountId,omitempty"`
	Note              string `json:"note,omitempty"`
	Disabled          bool   `json:"disabled"`
	CreatedAt         string `json:"createdAt,omitempty"`
	AssigneeAccountID string `json:"assigneeAccountId,omitempty"`
	AssigneeUID       int64  `json:"assigneeUid,omitempty"`
	UsedAt            string `json:"usedAt,omitempty"`
}

func invitationStatus(disabled bool, used *int64) string {
	if used != nil && *used > 0 {
		return "used"
	}
	if disabled {
		return "disabled"
	}
	return "available"
}

func formatMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}
