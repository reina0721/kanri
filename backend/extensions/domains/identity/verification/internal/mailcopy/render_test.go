package mailcopy

import (
	"strings"
	"testing"
	"time"
)

func TestResolveLocaleAndHardFallbackToEnglish(t *testing.T) {
	cases := []struct {
		accepted []string
		want     string
	}{
		{nil, "en"},
		{[]string{""}, "en"},
		{[]string{"es", "de"}, "en"},
		{[]string{"ii"}, "en"},
		{[]string{"en-US", "zh-Hans"}, "en"},
		{[]string{"zh-CN"}, "zh-Hans"},
		{[]string{"zh_Hans_SG"}, "zh-Hans"},
		{[]string{"zh-TW"}, "zh-Hant"},
		{[]string{"zh-HK"}, "zh-Hant"},
		{[]string{"ja-JP"}, "ja"},
		{[]string{"ko-KR"}, "ko"},
		{[]string{"vi-VN"}, "vi"},
		{[]string{"id-ID"}, "id"},
		{[]string{"fr-CA"}, "fr"},
		{[]string{"yue-HK"}, "yue"},
		{[]string{"pt-BR", "ja"}, "ja"},
	}
	for _, tc := range cases {
		if got := ResolveLocale(tc.accepted); got != tc.want {
			t.Errorf("ResolveLocale(%v) = %q, want %q", tc.accepted, got, tc.want)
		}
	}
}

func TestVerificationEmailMultipartHTMLAndPlainText(t *testing.T) {
	catalog := New()
	if err := catalog.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, locale := range supportedLocales {
		for _, scenario := range scenarios {
			mail, err := catalog.RenderMail([]string{locale}, scenario, "001239", 15*time.Minute)
			if err != nil {
				t.Fatalf("%s/%s render error: %v", locale, scenario, err)
			}
			if !strings.HasPrefix(mail.Subject, "Kanri") || !strings.Contains(mail.HTML, ">001239<") || !strings.Contains(mail.Text, "001239") {
				t.Fatalf("%s/%s missing subject/html/text content: %+v", locale, scenario, mail)
			}
		}
	}
	mail, err := catalog.RenderMail([]string{"en-US"}, "SendLoginVerificationCode", "<b>01</b>", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mail.HTML, "<b>01</b>") || !strings.Contains(mail.HTML, "&lt;b&gt;01&lt;/b&gt;") {
		t.Fatal("HTML did not escape the supplied code")
	}
	if !strings.Contains(mail.Text, "This code expires in 10 minutes.") {
		t.Fatalf("plain-text missing expiry notice: %q", mail.Text)
	}
	if _, err := catalog.RenderMail([]string{"en"}, "unknown", "000000", time.Minute); err == nil {
		t.Fatal("unknown email scenario was accepted")
	}
}

func TestEffectiveExpiryUsesLocaleUnitsAndExactDurations(t *testing.T) {
	const scenario = "SendLoginVerificationCode"
	catalog := New()
	for _, tc := range []struct {
		lang string
		ttl  time.Duration
		want string
	}{
		{"en", 75 * time.Millisecond, "This code expires in 75 milliseconds."},
		{"en", time.Minute, "This code expires in 1 minute."},
		{"en", 90 * time.Second, "This code expires in 90 seconds."},
		{"fr", 2 * time.Second, "Ce code est valable 2 secondes."},
		{"fr", time.Second, "Ce code est valable 1 seconde."},
		{"yue-HK", 125 * time.Millisecond, "呢個驗證碼喺 125 毫秒內有效"},
		{"zh-Hans", 125 * time.Millisecond, "验证码 125 毫秒内有效"},
		{"zh-Hant", 125 * time.Millisecond, "驗證碼在 125 毫秒內有效"},
		{"ja", 125 * time.Millisecond, "このコードの有効期限は125ミリ秒です。"},
		{"ko", 125 * time.Millisecond, "이 코드는 125밀리초 동안 유효합니다."},
		{"id", 125 * time.Millisecond, "Kode ini berlaku selama 125 milidetik."},
		{"vi", 125 * time.Millisecond, "Mã có hiệu lực trong 125 mili giây."},
	} {
		t.Run(tc.lang+"/"+tc.ttl.String(), func(t *testing.T) {
			got, err := catalog.RenderMail([]string{tc.lang}, scenario, "<b>07</b>", tc.ttl)
			if err != nil || !strings.Contains(got.HTML, tc.want) || !strings.Contains(got.Text, tc.want) ||
				!strings.Contains(got.HTML, "&lt;b&gt;07&lt;/b&gt;") {
				t.Fatalf("incorrect localized notice or HTML escaping: err=%v html=%q text=%q want=%q", err, got.HTML, got.Text, tc.want)
			}
		})
	}
}
