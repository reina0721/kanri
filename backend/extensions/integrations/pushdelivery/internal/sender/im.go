package sender

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/reina0721/kanri/backend/contracts/infra/push"
)

// SendIM delivers a structured notification or approval card to an enterprise IM bot webhook
// (Feishu, DingTalk, WeCom, Slack, or Microsoft Teams) over outboundhttp.safe-client.
func (s *Sender) SendIM(ctx context.Context, target push.IMTarget, msg push.IMMessage) (push.DeliveryResult, error) {
	start := time.Now()
	provider := strings.ToLower(strings.TrimSpace(target.Provider))
	webhookURL := strings.TrimSpace(target.WebhookURL)
	if webhookURL == "" {
		return push.DeliveryResult{ChannelUsed: "im:" + provider}, fmt.Errorf("%w: im webhook url is required", push.ErrPermanent)
	}
	if s.httpClient == nil {
		return push.DeliveryResult{ChannelUsed: "im:" + provider}, fmt.Errorf("%w: outbound safe http client unavailable", push.ErrPermanent)
	}

	cfg := s.effectiveConfig(ctx)
	allowedCIDRs := target.AllowedInternalCIDRs
	if len(allowedCIDRs) == 0 {
		allowedCIDRs = cfg.AllowedInternalCIDRs
	}

	var payload []byte
	var reqURL = webhookURL
	var err error
	now := time.Now()

	switch provider {
	case push.IMProviderFeishu:
		payload, err = buildFeishuPayload(msg, target.Secret, now)
	case push.IMProviderDingTalk:
		reqURL, err = signDingTalkURL(webhookURL, target.Secret, now)
		if err == nil {
			payload, err = buildDingTalkPayload(msg)
		}
	case push.IMProviderWeCom:
		payload, err = buildWeComPayload(msg)
	case push.IMProviderSlack:
		payload, err = buildSlackPayload(msg)
	case push.IMProviderTeams:
		payload, err = buildTeamsPayload(msg)
	default:
		return push.DeliveryResult{ChannelUsed: "im:" + provider}, fmt.Errorf("%w: unsupported im provider %s", push.ErrPermanent, provider)
	}
	if err != nil {
		return push.DeliveryResult{ChannelUsed: "im:" + provider, Message: err.Error()}, fmt.Errorf("%w: %v", push.ErrPermanent, err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, reqURL, bytes.NewReader(payload))
	if err != nil {
		return push.DeliveryResult{ChannelUsed: "im:" + provider}, fmt.Errorf("%w: %v", push.ErrPermanent, err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient.DoWithPolicy(req, allowedCIDRs, true)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return push.DeliveryResult{
			ChannelUsed: "im:" + provider,
			LatencyMs:   latency,
			Message:     err.Error(),
		}, fmt.Errorf("%w: %v", push.ErrRetryable, err)
	}
	defer func() {
		// Release IM webhook HTTP response body after status and API code checks.
		_ = resp.Body.Close()
	}()
	rawBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err = classifyHTTPFailure("im:"+provider, resp.StatusCode, string(rawBody))
		return push.DeliveryResult{
			Delivered:   false,
			StatusCode:  resp.StatusCode,
			ChannelUsed: "im:" + provider,
			LatencyMs:   latency,
			Message:     err.Error(),
		}, err
	}
	if apiErr := checkIMBusinessError(provider, rawBody); apiErr != nil {
		return push.DeliveryResult{
			Delivered:   false,
			StatusCode:  resp.StatusCode,
			ChannelUsed: "im:" + provider,
			LatencyMs:   latency,
			Message:     apiErr.Error(),
		}, apiErr
	}
	return push.DeliveryResult{
		Delivered:   true,
		StatusCode:  resp.StatusCode,
		ChannelUsed: "im:" + provider,
		LatencyMs:   latency,
		Message:     "ok",
	}, nil
}

func formatIMMarkdownBody(msg push.IMMessage) string {
	var parts []string
	if strings.TrimSpace(msg.Body) != "" {
		parts = append(parts, strings.TrimSpace(msg.Body))
	}
	var meta []string
	if strings.TrimSpace(msg.SpaceName) != "" {
		meta = append(meta, "**Space:** "+strings.TrimSpace(msg.SpaceName))
	}
	if strings.TrimSpace(msg.NodeName) != "" {
		meta = append(meta, "**Document:** "+strings.TrimSpace(msg.NodeName))
	}
	if strings.TrimSpace(msg.ActorName) != "" {
		meta = append(meta, "**Actor:** "+strings.TrimSpace(msg.ActorName))
	}
	if len(meta) > 0 {
		parts = append(parts, strings.Join(meta, " | "))
	}
	return strings.Join(parts, "\n\n")
}

func actionLabel(msg push.IMMessage) string {
	if s := strings.TrimSpace(msg.ActionLabel); s != "" {
		return s
	}
	return "Open in Kanri"
}

func buildFeishuPayload(msg push.IMMessage, secret string, now time.Time) ([]byte, error) {
	templateColor := msg.AccentColor
	if templateColor == "" {
		templateColor = "blue"
	}
	elements := []any{
		map[string]any{
			"tag":     "markdown",
			"content": formatIMMarkdownBody(msg),
		},
	}
	if u := strings.TrimSpace(msg.ActionURL); u != "" {
		elements = append(elements, map[string]any{
			"tag": "action",
			"actions": []any{
				map[string]any{
					"tag":  "button",
					"type": "primary",
					"text": map[string]any{"tag": "plain_text", "content": actionLabel(msg)},
					"url":  u,
				},
			},
		})
	}
	out := map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"header": map[string]any{
				"template": templateColor,
				"title":    map[string]any{"tag": "plain_text", "content": msg.Title},
			},
			"elements": elements,
		},
	}
	if strings.TrimSpace(secret) != "" {
		ts := strconv.FormatInt(now.Unix(), 10)
		// Feishu custom bot signing uses timestamp+"\n"+secret as HMAC-SHA256 key with empty payload.
		mac := hmac.New(sha256.New, []byte(ts+"\n"+secret))
		out["timestamp"] = ts
		out["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	return json.Marshal(out)
}

func signDingTalkURL(rawURL, secret string, now time.Time) (string, error) {
	if strings.TrimSpace(secret) == "" {
		return rawURL, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	stringToSign := ts + "\n" + secret
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stringToSign))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	q := u.Query()
	q.Set("timestamp", ts)
	q.Set("sign", sign)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func buildDingTalkPayload(msg push.IMMessage) ([]byte, error) {
	mdText := fmt.Sprintf("### %s\n\n%s", msg.Title, formatIMMarkdownBody(msg))
	if u := strings.TrimSpace(msg.ActionURL); u != "" {
		return json.Marshal(map[string]any{
			"msgtype": "actionCard",
			"actionCard": map[string]any{
				"title":       msg.Title,
				"text":        mdText,
				"singleTitle": actionLabel(msg),
				"singleURL":   u,
			},
		})
	}
	return json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]any{
			"title": msg.Title,
			"text":  mdText,
		},
	})
}

func buildWeComPayload(msg push.IMMessage) ([]byte, error) {
	var sb strings.Builder
	sb.WriteString("### ")
	sb.WriteString(msg.Title)
	sb.WriteString("\n")
	sb.WriteString(formatIMMarkdownBody(msg))
	if u := strings.TrimSpace(msg.ActionURL); u != "" {
		sb.WriteString("\n\n[")
		sb.WriteString(actionLabel(msg))
		sb.WriteString("](")
		sb.WriteString(u)
		sb.WriteString(")")
	}
	return json.Marshal(map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]any{
			"content": sb.String(),
		},
	})
}

func buildSlackPayload(msg push.IMMessage) ([]byte, error) {
	blocks := []any{
		map[string]any{
			"type": "header",
			"text": map[string]any{"type": "plain_text", "text": msg.Title},
		},
		map[string]any{
			"type": "section",
			"text": map[string]any{"type": "mrkdwn", "text": formatIMMarkdownBody(msg)},
		},
	}
	if u := strings.TrimSpace(msg.ActionURL); u != "" {
		blocks = append(blocks, map[string]any{
			"type": "actions",
			"elements": []any{
				map[string]any{
					"type":  "button",
					"style": "primary",
					"text":  map[string]any{"type": "plain_text", "text": actionLabel(msg)},
					"url":   u,
				},
			},
		})
	}
	return json.Marshal(map[string]any{
		"text":   msg.Title,
		"blocks": blocks,
	})
}

func buildTeamsPayload(msg push.IMMessage) ([]byte, error) {
	cardBody := []any{
		map[string]any{
			"type":   "TextBlock",
			"size":   "Medium",
			"weight": "Bolder",
			"text":   msg.Title,
			"wrap":   true,
		},
		map[string]any{
			"type": "TextBlock",
			"text": formatIMMarkdownBody(msg),
			"wrap": true,
		},
	}
	card := map[string]any{
		"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
		"type":    "AdaptiveCard",
		"version": "1.4",
		"body":    cardBody,
	}
	if u := strings.TrimSpace(msg.ActionURL); u != "" {
		card["actions"] = []any{
			map[string]any{
				"type":  "Action.OpenUrl",
				"title": actionLabel(msg),
				"url":   u,
			},
		}
	}
	return json.Marshal(map[string]any{
		"type": "message",
		"attachments": []any{
			map[string]any{
				"contentType": "application/vnd.microsoft.card.adaptive",
				"content":     card,
			},
		},
	})
}

func checkIMBusinessError(provider string, raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var obj struct {
		Code       int    `json:"code"`
		StatusCode int    `json:"StatusCode"`
		ErrCode    int    `json:"errcode"`
		Msg        string `json:"msg"`
		ErrMsg     string `json:"errmsg"`
	}
	if json.Unmarshal(trimmed, &obj) != nil {
		return nil
	}
	switch provider {
	case push.IMProviderFeishu:
		if obj.Code != 0 || obj.StatusCode != 0 {
			return fmt.Errorf("%w: feishu error code %d/%d %s", push.ErrPermanent, obj.Code, obj.StatusCode, obj.Msg)
		}
	case push.IMProviderDingTalk, push.IMProviderWeCom:
		if obj.ErrCode != 0 {
			if obj.ErrCode == -1 || obj.ErrCode == 45009 {
				return fmt.Errorf("%w: %s rate/transient error %d %s", push.ErrRetryable, provider, obj.ErrCode, obj.ErrMsg)
			}
			return fmt.Errorf("%w: %s error %d %s", push.ErrPermanent, provider, obj.ErrCode, obj.ErrMsg)
		}
	}
	return nil
}
