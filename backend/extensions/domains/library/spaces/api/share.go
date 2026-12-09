package api

import "context"

// ShareAdmission identifies this browser and its current opening of a share.
type ShareAdmission struct {
	VisitorToken string
	ViewToken    string
	OpeningID    string
}

type AttachmentCandidate struct {
	NodeID, Name, MIMEType string
	CanDownload            bool
}

type ShareManagement interface {
	ShareAttachmentCandidates(ctx context.Context, spaceID, nodeID string, actor Actor) (int64, []AttachmentCandidate, error)
	SetShareAttachments(ctx context.Context, spaceID, shareID string, ids []string, versionNo, expectedRevision int64, actor Actor) (ShareLink, error)
	ListNodeShares(ctx context.Context, spaceID, nodeID string, actor Actor, page, pageSize int) ([]ShareLink, int64, error)
}

type ShareStreamCheck = struct {
	ShareID, ViewID, NodeID, Action, SHA256, AccountID, SessionID, ClientIP, VisitorToken string
	VersionNo                                                                             int64
	ShareRevision                                                                         int64
	RequireConversion                                                                     bool
	Filename, MIMEType                                                                    string
}

type ShareStreamAuthorizer interface {
	AuthorizeShareStream(context.Context, ShareStreamCheck) error
}
