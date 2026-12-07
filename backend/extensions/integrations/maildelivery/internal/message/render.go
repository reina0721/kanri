package message

import (
	"errors"
	"strings"
	"unicode/utf8"

	mail "github.com/wneessen/go-mail"
)

// Render builds a MIME message. When both text and html are provided, it produces
// a multipart/alternative message with text/plain first and text/html alternative.
func Render(from, to, subject, text, html string) (*mail.Msg, error) {
	if strings.ContainsAny(from+to+subject, "\r\n") || subject == "" || utf8.RuneCountInString(subject) > 1000 || (text == "" && html == "") {
		return nil, errors.New("invalid message")
	}
	msg := mail.NewMsg(mail.WithNoDefaultUserAgent())
	if err := msg.From(from); err != nil {
		return nil, errors.New("invalid sender")
	}
	if err := msg.To(to); err != nil {
		return nil, errors.New("invalid recipient")
	}
	msg.Subject(subject)
	switch {
	case text != "" && html != "":
		msg.SetBodyString(mail.TypeTextPlain, text)
		msg.AddAlternativeString(mail.TypeTextHTML, html)
	case html != "":
		msg.SetBodyString(mail.TypeTextHTML, html)
	default:
		msg.SetBodyString(mail.TypeTextPlain, text)
	}
	return msg, nil
}
