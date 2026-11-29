package speech

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxTextRunes is the longest text one request may carry (OpenAI's limit).
const MaxTextRunes = 4096

// Errors from ParseText.
var (
	ErrEmptyText   = errors.New("input is empty")
	ErrTextTooLong = fmt.Errorf("input is longer than %d characters", MaxTextRunes)
)

// Text is what to speak: not empty, at most MaxTextRunes characters. It is private
// (chats, notes), so it prints redacted and only this package reads it.
type Text struct{ s string }

// ParseText accepts text with at least one non-space character and at most
// MaxTextRunes characters.
func ParseText(s string) (Text, error) {
	if utf8.RuneCountInString(s) > MaxTextRunes {
		return Text{}, ErrTextTooLong
	}
	if strings.TrimSpace(s) == "" {
		return Text{}, ErrEmptyText
	}
	return Text{s: s}, nil
}

// String is redacted: the text must never reach a log.
func (t Text) String() string {
	return fmt.Sprintf("[text, %d characters]", utf8.RuneCountInString(t.s))
}

// GoString is redacted too, for %#v.
func (t Text) GoString() string { return t.String() }

func (t Text) IsZero() bool { return t.s == "" }
