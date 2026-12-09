package spaces

import (
	"net/netip"
	"strconv"
	"strings"
	"time"
)

const DefaultWatermarkTemplate = "{userName} (UID:{uid}) {date}"

type WatermarkVars struct {
	UserName, Email, SpaceName, FileName, ClientIP string
	UID                                            int64
	Now                                            time.Time
}

// Each entry defines a canonical placeholder, its historical spelling, and its value.
var watermarkVariables = []struct {
	name, legacy string
	value        func(WatermarkVars) string
}{
	{"userName", "user", func(v WatermarkVars) string { return v.UserName }},
	{"uid", "uid", func(v WatermarkVars) string { return strconv.FormatInt(v.UID, 10) }},
	{"email", "email", func(v WatermarkVars) string { return strings.TrimSpace(v.Email) }},
	{"date", "date", func(v WatermarkVars) string { return v.Now.UTC().Format(time.DateOnly) }},
	{"timestamp", "timestamp", func(v WatermarkVars) string { return v.Now.UTC().Format(time.RFC3339) }},
	{"spaceName", "spaceName", func(v WatermarkVars) string { return strings.TrimSpace(v.SpaceName) }},
	{"fileName", "fileName", func(v WatermarkVars) string { return strings.TrimSpace(v.FileName) }},
	{"ip", "ip", func(v WatermarkVars) string {
		addr, err := netip.ParseAddr(v.ClientIP)
		if err != nil || addr.Zone() != "" {
			return ""
		}
		return addr.Unmap().String()
	}},
}

func WatermarkPlaceholders() []string {
	out := make([]string, 0, len(watermarkVariables))
	for _, variable := range watermarkVariables {
		out = append(out, "{"+variable.name+"}")
	}
	return out
}

var legacyWatermarks = func() *strings.Replacer {
	var pairs []string
	for _, variable := range watermarkVariables {
		token := "{" + variable.name + "}"
		pairs = append(pairs, "{{"+variable.legacy+"}}", token)
		if variable.name != variable.legacy {
			pairs = append(pairs, "{"+token+"}", token)
		}
	}
	return strings.NewReplacer(pairs...)
}()

func NormalizeWatermarkTemplate(template string) string {
	return legacyWatermarks.Replace(strings.TrimSpace(template))
}

func RenderWatermarkTemplate(template string, vars WatermarkVars) string {
	template = NormalizeWatermarkTemplate(template)
	vars.UserName = strings.TrimSpace(vars.UserName)
	if vars.UserName == "" {
		vars.UserName = "uid:" + strconv.FormatInt(vars.UID, 10)
	}
	// A persisted empty template uses the viewer label for legacy spaces.
	if template == "" {
		return vars.UserName
	}
	pairs := make([]string, 0, 2*len(watermarkVariables))
	for _, variable := range watermarkVariables {
		pairs = append(pairs, "{"+variable.name+"}", variable.value(vars))
	}
	if text := strings.TrimSpace(strings.NewReplacer(pairs...).Replace(template)); text != "" {
		return text
	}
	return vars.UserName
}
