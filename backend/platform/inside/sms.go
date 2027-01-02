package inside

import (
	"strings"
	"unicode/utf16"
)

// The letters of the SMS alphabet (GSM 03.38). The second list takes two
// places each. One letter outside both turns the whole message into a form
// with 70 letters. This is why ê costs money and é does not.
const (
	short  = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	double = "^{}\\[~]|€"
)

// Parts counts how many SMS a text needs. The screens count the same way
// (frontend/apps/office-portal/src/shared/sms.ts).
func Parts(text string) int {
	length, one, many := 0, 160, 153
	for _, r := range text {
		switch {
		case strings.ContainsRune(short, r):
			length++
		case strings.ContainsRune(double, r):
			length += 2
		default:
			length, one, many = len(utf16.Encode([]rune(text))), 70, 67
			return parts(length, one, many)
		}
	}
	return parts(length, one, many)
}

func parts(length, one, many int) int {
	if length <= one {
		return 1
	}
	return (length + many - 1) / many
}
