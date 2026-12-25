package api

import (
	"context"
	"errors"
)

var (
	ErrNotFound          = errors.New("forms.not_found")
	ErrForbidden         = errors.New("forms.forbidden")
	ErrInvalidInput      = errors.New("forms.invalid_input")
	ErrFormClosed        = errors.New("forms.closed")
	ErrSubmissionLimit   = errors.New("forms.submission_limit_reached")
	ErrInvalidPassword   = errors.New("forms.invalid_password")
	ErrUploadGrantDenied = errors.New("forms.upload_grant_denied")
	ErrConflict          = errors.New("forms.conflict")
)

type FormMode string

const (
	FormModeSurvey             FormMode = "survey"
	FormModeIntake             FormMode = "intake"
	FormModeQuizExam           FormMode = "quiz_exam"
	FormModeWeightedAssessment FormMode = "weighted_assessment"
)

type QuestionType string

const (
	QShortText       QuestionType = "short_text"
	QLongText        QuestionType = "long_text"
	QNumber          QuestionType = "number"
	QEmail           QuestionType = "email"
	QPhone           QuestionType = "phone"
	QURL             QuestionType = "url"
	QSingleChoice    QuestionType = "single_choice"
	QMultiChoice     QuestionType = "multi_choice"
	QDropdown        QuestionType = "dropdown"
	QCascade         QuestionType = "cascade"
	QRating          QuestionType = "rating"
	QNPS             QuestionType = "nps"
	QMatrixSingle    QuestionType = "matrix_single"
	QMatrixScale     QuestionType = "matrix_scale"
	QDateTime        QuestionType = "datetime"
	QPersonDept      QuestionType = "person_dept"
	QAttachment      QuestionType = "attachment"
	QSignature       QuestionType = "signature"
	QSectionDivider  QuestionType = "section_divider"
)

type Actor struct {
	AccountID   string
	DisplayName string
	SuperAdmin  bool
}

type FormHeaderConfig struct {
	CoverSource string `json:"coverSource,omitempty" ds:"coverSource,omitempty"`
	CoverValue  string `json:"coverValue,omitempty" ds:"coverValue,omitempty"`
	LogoHash    string `json:"logoHash,omitempty" ds:"logoHash,omitempty"`
	Intro       string `json:"intro,omitempty" ds:"intro,omitempty"`
	AccentHex   string `json:"accentHex,omitempty" ds:"accentHex,omitempty"`
}

type FormPage struct {
	PageID      string `json:"pageId" ds:"pageId"`
	Title       string `json:"title" ds:"title"`
	Description string `json:"description,omitempty" ds:"description,omitempty"`
	OrderIndex  int    `json:"orderIndex" ds:"orderIndex"`
}

type ScoreBand struct {
	MinScore int    `json:"minScore" ds:"minScore"`
	MaxScore int    `json:"maxScore" ds:"maxScore"`
	Label    string `json:"label" ds:"label"`
	Feedback string `json:"feedback,omitempty" ds:"feedback,omitempty"`
}

type ScoringConfig struct {
	Enabled             bool        `json:"enabled" ds:"enabled"`
	TotalPoints         int         `json:"totalPoints" ds:"totalPoints"`
	PassingScore        int         `json:"passingScore" ds:"passingScore"`
	RevealScoreOnSubmit bool        `json:"revealScoreOnSubmit" ds:"revealScoreOnSubmit"`
	RevealAnswers       bool        `json:"revealAnswers" ds:"revealAnswers"`
	Bands               []ScoreBand `json:"bands,omitempty" ds:"bands,omitempty"`
}

type LinkedBitableConfig struct {
	NodeID       string            `json:"nodeId,omitempty" ds:"nodeId,omitempty"`
	TableID      string            `json:"tableId,omitempty" ds:"tableId,omitempty"`
	FieldMapping map[string]string `json:"fieldMapping,omitempty" ds:"fieldMapping,omitempty"`
	AutoSync     bool              `json:"autoSync" ds:"autoSync"`
}

type QuestionOption struct {
	OptionID  string `json:"optionId" ds:"optionId"`
	Label     string `json:"label" ds:"label"`
	ImageHash string `json:"imageHash,omitempty" ds:"imageHash,omitempty"`
	IsOther   bool   `json:"isOther,omitempty" ds:"isOther,omitempty"`
	IsCorrect bool   `json:"isCorrect,omitempty" ds:"isCorrect,omitempty"`
	Points    int    `json:"points,omitempty" ds:"points,omitempty"`
	Dimension string `json:"dimension,omitempty" ds:"dimension,omitempty"`
	Weight    int    `json:"weight,omitempty" ds:"weight,omitempty"`
}

type QuestionValidation struct {
	MinLength     *int     `json:"minLength,omitempty" ds:"minLength,omitempty"`
	MaxLength     *int     `json:"maxLength,omitempty" ds:"maxLength,omitempty"`
	MinValue      *float64 `json:"minValue,omitempty" ds:"minValue,omitempty"`
	MaxValue      *float64 `json:"maxValue,omitempty" ds:"maxValue,omitempty"`
	Pattern       string   `json:"pattern,omitempty" ds:"pattern,omitempty"`
	MinSelect     *int     `json:"minSelect,omitempty" ds:"minSelect,omitempty"`
	MaxSelect     *int     `json:"maxSelect,omitempty" ds:"maxSelect,omitempty"`
	AllowedMIMEs  []string `json:"allowedMimes,omitempty" ds:"allowedMimes,omitempty"`
	MaxFileBytes  int64    `json:"maxFileBytes,omitempty" ds:"maxFileBytes,omitempty"`
	MaxFilesCount int      `json:"maxFilesCount,omitempty" ds:"maxFilesCount,omitempty"`
}

type FormQuestion struct {
	QuestionID        string             `json:"questionId" ds:"questionId"`
	FormID            string             `json:"formId,omitempty" ds:"formId"`
	PageID            string             `json:"pageId" ds:"pageId"`
	OrderIndex        int                `json:"orderIndex" ds:"orderIndex"`
	Type              QuestionType       `json:"type" ds:"type"`
	Title             string             `json:"title" ds:"title"`
	Description       string             `json:"description,omitempty" ds:"description,omitempty"`
	Placeholder       string             `json:"placeholder,omitempty" ds:"placeholder,omitempty"`
	Required          bool               `json:"required" ds:"required"`
	Validation        QuestionValidation `json:"validation,omitempty" ds:"validation,omitempty"`
	Options           []QuestionOption   `json:"options,omitempty" ds:"options,omitempty"`
	Points            int                `json:"points,omitempty" ds:"points,omitempty"`
	AnswerExplanation string             `json:"answerExplanation,omitempty" ds:"answerExplanation,omitempty"`
	DefaultPrefillKey string             `json:"defaultPrefillKey,omitempty" ds:"defaultPrefillKey,omitempty"`
}

type LogicCondition struct {
	QuestionID string `json:"questionId" ds:"questionId"`
	Operator   string `json:"operator" ds:"operator"` // eq, neq, contains, empty, not_empty, gt, lt
	Value      any    `json:"value,omitempty" ds:"value,omitempty"`
}

type LogicAction struct {
	Type     string `json:"type" ds:"type"` // show_question, hide_question, show_page, jump_page, jump_end
	TargetID string `json:"targetId" ds:"targetId"`
}

type FormLogicRule struct {
	RuleID     string           `json:"ruleId" ds:"ruleId"`
	FormID     string           `json:"formId,omitempty" ds:"formId"`
	MatchMode  string           `json:"matchMode" ds:"matchMode"` // all | any
	Conditions []LogicCondition `json:"conditions" ds:"conditions"`
	Actions    []LogicAction    `json:"actions" ds:"actions"`
}

type FormDefinition struct {
	FormID        string               `json:"formId"`
	SpaceID       string               `json:"spaceId"`
	NodeID        string               `json:"nodeId"`
	Title         string               `json:"title"`
	Mode          FormMode             `json:"mode"`
	SchemaVersion int                  `json:"schemaVersion"`
	HeaderConfig  FormHeaderConfig     `json:"headerConfig"`
	Pages         []FormPage           `json:"pages"`
	ScoringConfig ScoringConfig        `json:"scoringConfig"`
	LinkedBitable *LinkedBitableConfig `json:"linkedBitable,omitempty"`
	Questions     []FormQuestion       `json:"questions"`
	LogicRules    []FormLogicRule      `json:"logicRules"`
	UpdatedAt     int64                `json:"updatedAt"`
}

type ThankYouConfig struct {
	Title       string `json:"title,omitempty" ds:"title,omitempty"`
	Message     string `json:"message,omitempty" ds:"message,omitempty"`
	RedirectURL string `json:"redirectUrl,omitempty" ds:"redirectUrl,omitempty"`
}

type FormSharePolicy struct {
	FormID                  string         `json:"formId"`
	SpaceID                 string         `json:"spaceId"`
	NodeID                  string         `json:"nodeId"`
	ShareToken              string         `json:"shareToken"`
	Status                  string         `json:"status"`      // draft | collecting | paused | closed
	AccessScope             string         `json:"accessScope"` // org_authenticated | org_scoped_teams_roles | public_anonymous
	HasPassword             bool           `json:"hasPassword"`
	MaxSubmissionsTotal     int            `json:"maxSubmissionsTotal"`
	MaxSubmissionsPerUser   int            `json:"maxSubmissionsPerUser"`
	OpensAt                 int64          `json:"opensAt,omitempty"`
	ClosesAt                int64          `json:"closesAt,omitempty"`
	AllowSubmitterViewOwn   bool           `json:"allowSubmitterViewOwn"`
	AllowSubmitterEditOwn   bool           `json:"allowSubmitterEditOwn"`
	RecordSubmitterIdentity bool           `json:"recordSubmitterIdentity"`
	ThankYouConfig          ThankYouConfig `json:"thankYouConfig"`
	UpdatedAt               int64          `json:"updatedAt"`
}

type UpdatePolicyInput struct {
	Status                  *string         `json:"status,omitempty"`
	AccessScope             *string         `json:"accessScope,omitempty"`
	AccessPassword          *string         `json:"accessPassword,omitempty"`
	ClearPassword           bool            `json:"clearPassword,omitempty"`
	MaxSubmissionsTotal     *int            `json:"maxSubmissionsTotal,omitempty"`
	MaxSubmissionsPerUser   *int            `json:"maxSubmissionsPerUser,omitempty"`
	OpensAt                 *int64          `json:"opensAt,omitempty"`
	ClosesAt                *int64          `json:"closesAt,omitempty"`
	AllowSubmitterViewOwn   *bool           `json:"allowSubmitterViewOwn,omitempty"`
	AllowSubmitterEditOwn   *bool           `json:"allowSubmitterEditOwn,omitempty"`
	RecordSubmitterIdentity *bool           `json:"recordSubmitterIdentity,omitempty"`
	ThankYouConfig          *ThankYouConfig `json:"thankYouConfig,omitempty"`
}

type QuestionScoreDetail struct {
	QuestionID  string `json:"questionId" ds:"questionId"`
	Earned      int    `json:"earned" ds:"earned"`
	MaxPoints   int    `json:"maxPoints" ds:"maxPoints"`
	Correct     bool   `json:"correct" ds:"correct"`
	Explanation string `json:"explanation,omitempty" ds:"explanation,omitempty"`
}

type QuizResult struct {
	TotalEarned int                   `json:"totalEarned" ds:"totalEarned"`
	TotalMax    int                   `json:"totalMax" ds:"totalMax"`
	Passed      bool                  `json:"passed" ds:"passed"`
	BandLabel   string                `json:"bandLabel,omitempty" ds:"bandLabel,omitempty"`
	BandFeedback string               `json:"bandFeedback,omitempty" ds:"bandFeedback,omitempty"`
	Dimensions  map[string]int        `json:"dimensions,omitempty" ds:"dimensions,omitempty"`
	Details     []QuestionScoreDetail `json:"details,omitempty" ds:"details,omitempty"`
}

type FormSubmission struct {
	SubmissionID       string         `json:"submissionId"`
	FormID             string         `json:"formId"`
	SpaceID            string         `json:"spaceId"`
	NodeID             string         `json:"nodeId"`
	SubmitterAccountID string         `json:"submitterAccountId,omitempty"`
	Answers            map[string]any `json:"answers"`
	QuizResult         *QuizResult    `json:"quizResult,omitempty"`
	DurationSeconds    int            `json:"durationSeconds"`
	Version            int64          `json:"version"`
	SubmittedAt        int64          `json:"submittedAt"`
	UpdatedAt          int64          `json:"updatedAt"`
}

type QuestionAnalytics struct {
	QuestionID    string         `json:"questionId"`
	Title         string         `json:"title"`
	Type          QuestionType   `json:"type"`
	AnsweredCount int64          `json:"answeredCount"`
	OptionCounts  map[string]int `json:"optionCounts,omitempty"`
	AverageNumber *float64       `json:"averageNumber,omitempty"`
	NPSScore      *float64       `json:"npsScore,omitempty"`
}

type FormAnalytics struct {
	FormID             string              `json:"formId"`
	TotalSubmissions   int64               `json:"totalSubmissions"`
	AverageDurationSec float64             `json:"averageDurationSec"`
	AverageScore       *float64            `json:"averageScore,omitempty"`
	PassRate           *float64            `json:"passRate,omitempty"`
	Questions          []QuestionAnalytics `json:"questions"`
}

type GuestUploadGrant struct {
	GrantID      string   `json:"grantId"`
	FormID       string   `json:"formId"`
	QuestionID   string   `json:"questionId"`
	Token        string   `json:"token"`
	AllowedMIMEs []string `json:"allowedMimes,omitempty"`
	MaxBytes     int64    `json:"maxBytes"`
	ExpiresAt    int64    `json:"expiresAt"`
}

type PublicFormView struct {
	FormID        string           `json:"formId"`
	Title         string           `json:"title"`
	Mode          FormMode         `json:"mode"`
	Status        string           `json:"status"`
	AccessScope   string           `json:"accessScope"`
	RequiresPass  bool             `json:"requiresPassword"`
	HeaderConfig  FormHeaderConfig `json:"headerConfig"`
	Pages         []FormPage       `json:"pages"`
	Questions     []FormQuestion   `json:"questions"`
	LogicRules    []FormLogicRule  `json:"logicRules"`
	ThankYou      ThankYouConfig   `json:"thankYouConfig"`
}

type AdminFormSummary struct {
	FormID           string `json:"formId"`
	SpaceID          string `json:"spaceId"`
	NodeID           string `json:"nodeId"`
	Title            string `json:"title"`
	Mode             string `json:"mode"`
	Status           string `json:"status"`
	AccessScope      string `json:"accessScope"`
	SubmissionCount  int64  `json:"submissionCount"`
	UpdatedAt        int64  `json:"updatedAt"`
}

type Store interface {
	GetForm(ctx context.Context, spaceID, nodeID string, actor Actor) (FormDefinition, error)
	SaveForm(ctx context.Context, spaceID, nodeID string, def FormDefinition, actor Actor, now int64) (FormDefinition, error)
	GetPolicy(ctx context.Context, spaceID, nodeID string, actor Actor) (FormSharePolicy, error)
	UpdatePolicy(ctx context.Context, spaceID, nodeID string, patch UpdatePolicyInput, actor Actor, now int64) (FormSharePolicy, error)
	RegenerateShareToken(ctx context.Context, spaceID, nodeID string, actor Actor, now int64) (FormSharePolicy, error)
	GetAnalytics(ctx context.Context, spaceID, nodeID string, actor Actor) (FormAnalytics, error)
	ListSubmissions(ctx context.Context, spaceID, nodeID string, actor Actor, page, pageSize int) ([]FormSubmission, int64, error)
	UpdateSubmissionScore(ctx context.Context, spaceID, nodeID, submissionID string, result QuizResult, actor Actor, now int64) (FormSubmission, error)
	DeleteSubmission(ctx context.Context, spaceID, nodeID, submissionID string, actor Actor) error
	GetPublicForm(ctx context.Context, shareToken, password string, actor *Actor) (PublicFormView, error)
	SubmitPublicForm(ctx context.Context, shareToken, password, guestTicket string, answers map[string]any, durationSec int, actor *Actor, now int64) (FormSubmission, error)
	ListMyPublicSubmissions(ctx context.Context, shareToken string, actor Actor) ([]FormSubmission, error)
	IssueGuestUploadGrant(ctx context.Context, shareToken, questionID string, actor *Actor, now int64) (GuestUploadGrant, error)
	AdminListForms(ctx context.Context, statusFilter, scopeFilter string, page, pageSize int) ([]AdminFormSummary, int64, error)
	AdminSetFormStatus(ctx context.Context, formID, status string, now int64) (FormSharePolicy, error)
	ReferencedBlobHashes(ctx context.Context) (map[string]struct{}, error)
}
