package spaces

import (
	"strconv"
	"strings"
	"time"
)

const DefaultWatermarkTemplate = "{userName} (UID:{uid}) {date}"

type WatermarkVars struct {
	UserName  string
	UID       int64
	Email     string
	SpaceName string
	FileName  string
	Now       time.Time
}

// RenderWatermarkTemplate interpolates dynamic preview watermark placeholders
// ({userName}, {uid}, {email}, {date}, {timestamp}, {spaceName}, {fileName}).
func RenderWatermarkTemplate(tpl string, vars WatermarkVars) string {
	tmpl := strings.TrimSpace(tpl)
	if tmpl == "" {
		tmpl = DefaultWatermarkTemplate
	}
	ts := vars.Now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	userName := strings.TrimSpace(vars.UserName)
	if userName == "" {
		userName = "uid:" + strconv.FormatInt(vars.UID, 10)
	}
	r := strings.NewReplacer(
		"{userName}", userName,
		"{uid}", strconv.FormatInt(vars.UID, 10),
		"{email}", strings.TrimSpace(vars.Email),
		"{date}", ts.Format("2006-01-02"),
		"{timestamp}", ts.Format(time.RFC3339),
		"{spaceName}", strings.TrimSpace(vars.SpaceName),
		"{fileName}", strings.TrimSpace(vars.FileName),
	)
	return strings.TrimSpace(r.Replace(tmpl))
}
