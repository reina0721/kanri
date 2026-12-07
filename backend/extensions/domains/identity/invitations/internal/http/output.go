package http

import "time"

type InvitationData struct {
	InvitationID string `json:"invitationId"`
	Code         string `json:"code"`
	CreatedAt    string `json:"createdAt"`
}

type InvitationListItemData struct {
	InvitationID      string `json:"invitationId"`
	Code              string `json:"code"`
	CreatedAt         string `json:"createdAt"`
	Disabled          bool   `json:"disabled"`
	AssigneeUID       *int64 `json:"assigneeUid,omitempty"`
	AssigneeAccountID string `json:"assigneeAccountId,omitempty"`
	UsedAt            string `json:"usedAt,omitempty"`
}

type AvailabilityData struct {
	Code      string `json:"code"`
	Available bool   `json:"available"`
}

type AdminInvitationData struct {
	Code              string `json:"code"`
	AssigneeAccountID string `json:"assigneeAccountId"`
	AssigneeUID       int64  `json:"assigneeUid"`
	UsedAt            string `json:"usedAt,omitempty"`
}

func formatMillis(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}
