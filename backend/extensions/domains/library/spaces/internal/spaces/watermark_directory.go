package spaces

import (
	"context"
	"strconv"
	"strings"
	"time"
)

type AccountSummary = struct {
	AccountID string
	UID       int64
	Email     string
	Roles     []string
	CreatedAt int64
}

type AccountDirectory interface {
	ByAccountID(ctx context.Context, accountID string) (AccountSummary, bool, error)
}

// ProfileCard is the profiles.cards projection.
type ProfileCard = struct {
	AccountID  string
	UID        int64
	Username   string
	Nickname   string
	Avatar     string
	JobTitle   string
	Department string
	Signature  string
}

type ProfileCards interface {
	BatchByAccountIDs(ctx context.Context, accountIDs []string) (map[string]ProfileCard, error)
}

type WatermarkDirectory struct {
	Accounts AccountDirectory
	Profiles ProfileCards
}

func (d WatermarkDirectory) Viewer(ctx context.Context, accountID string, uid int64) WatermarkVars {
	viewer := WatermarkVars{UID: uid, UserName: "uid:" + strconv.FormatInt(uid, 10)}
	if d.Accounts != nil && accountID != "" {
		if a, ok, err := d.Accounts.ByAccountID(ctx, accountID); err == nil && ok {
			viewer.Email = a.Email
		}
	}
	if d.Profiles != nil && accountID != "" {
		if cards, err := d.Profiles.BatchByAccountIDs(ctx, []string{accountID}); err == nil {
			card := cards[accountID]
			if name := strings.TrimSpace(card.Nickname); name != "" {
				viewer.UserName = name
			} else if name := strings.TrimSpace(card.Username); name != "" {
				viewer.UserName = name
			}
		}
	}
	return viewer
}

func (d WatermarkDirectory) RenderViewerWatermark(ctx context.Context, template, spaceName, fileName, accountID string, uid int64, clientIP string, now time.Time) string {
	viewer := d.Viewer(ctx, accountID, uid)
	viewer.SpaceName, viewer.FileName, viewer.ClientIP, viewer.Now = spaceName, fileName, clientIP, now
	return RenderWatermarkTemplate(template, viewer)
}
