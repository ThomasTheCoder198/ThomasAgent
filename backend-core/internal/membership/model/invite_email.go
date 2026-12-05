package model

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// InviteMailContext is what the invitation email needs besides the member row: the org's name and who invited.
// InviterName is empty when the inviter has no display name or no longer exists; the template then names no one.
type InviteMailContext struct {
	OrgName     string
	InviterName string
}

// InviteEmailData is everything an invitation email may show. There is no token: signing in with Google using the
// invited address is the whole acceptance.
type InviteEmailData struct {
	Locale      string
	OrgName     string
	InviterName string
	Email       string
	LoginURL    string
	ExpiresAt   time.Time
}

// InviteEmail is the rendered message; Subject is a single line.
type InviteEmail struct {
	Subject string
	Text    string
	HTML    string
}

const productName = "Thomas"

// inviteCopy is the wording of one language. The HTML version shares the same strings so the two never drift.
type inviteCopy struct {
	subjectWithInviter, subjectNoInviter string
	introWithInviter, introNoInviter     string
	loginLabel, signInLine, expiryLine   string
	ignoreLine                           string
	dateLayout                           string
}

var inviteCopies = map[string]inviteCopy{
	LocaleVI: {
		subjectWithInviter: "%s mời bạn tham gia %s trên " + productName,
		subjectNoInviter:   "Bạn được mời tham gia %s trên " + productName,
		introWithInviter:   "%s đã mời bạn tham gia tổ chức %s trên " + productName + ".",
		introNoInviter:     "Bạn được mời tham gia tổ chức %s trên " + productName + ".",
		loginLabel:         "Đăng nhập tại",
		signInLine:         "Bấm \"Đăng nhập với Google\" và dùng đúng địa chỉ email này: %s. Không cần mật khẩu hay mã nào khác.",
		expiryLine:         "Lời mời hết hạn vào %s (UTC).",
		ignoreLine:         "Nếu bạn không mong đợi thư này, hãy bỏ qua nó.",
		dateLayout:         "02/01/2006",
	},
	LocaleEN: {
		subjectWithInviter: "%s invited you to join %s on " + productName,
		subjectNoInviter:   "You are invited to join %s on " + productName,
		introWithInviter:   "%s invited you to join the organization %s on " + productName + ".",
		introNoInviter:     "You are invited to join the organization %s on " + productName + ".",
		loginLabel:         "Sign in at",
		signInLine:         "Choose \"Sign in with Google\" and use exactly this email address: %s. No password or other code is needed.",
		expiryLine:         "This invitation expires on %s (UTC).",
		ignoreLine:         "If you did not expect this email, you can ignore it.",
		dateLayout:         "2 January 2006",
	},
}

// oneLine collapses any whitespace, line breaks included: a name goes into the Subject header.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// lines are the plain-text paragraphs, in order; the HTML version is built from the same list.
func (c inviteCopy) lines(d InviteEmailData) (intro, login, signIn, expiry, ignore string) {
	org, inviter := oneLine(d.OrgName), oneLine(d.InviterName)
	if inviter == "" {
		intro = fmt.Sprintf(c.introNoInviter, org)
	} else {
		intro = fmt.Sprintf(c.introWithInviter, inviter, org)
	}
	return intro, c.loginLabel + ": " + d.LoginURL, fmt.Sprintf(c.signInLine, d.Email),
		fmt.Sprintf(c.expiryLine, d.ExpiresAt.UTC().Format(c.dateLayout)), c.ignoreLine
}

// htmlPage has no scripts, styles from the web, images or tracking links. html/template escapes every value.
var htmlPage = template.Must(template.New("invite").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><title>{{.Subject}}</title></head>
<body style="font-family: sans-serif; line-height: 1.5; color: #1a1a1a;">
<p>{{.Intro}}</p>
<p>{{.LoginLabel}}: <a href="{{.LoginURL}}">{{.LoginURL}}</a></p>
<p>{{.SignIn}}</p>
<p>{{.Expiry}}</p>
<p style="color: #666666;">{{.Ignore}}</p>
</body></html>
`))

// BuildInviteEmail renders the VI or EN invitation (anything else falls back to Vietnamese, the product default).
func BuildInviteEmail(d InviteEmailData) (InviteEmail, error) {
	d.Locale = NormalizeLocale(d.Locale)
	c := inviteCopies[d.Locale]
	org, inviter := oneLine(d.OrgName), oneLine(d.InviterName)
	subject := fmt.Sprintf(c.subjectNoInviter, org)
	if inviter != "" {
		subject = fmt.Sprintf(c.subjectWithInviter, inviter, org)
	}
	intro, login, signIn, expiry, ignore := c.lines(d)
	var page bytes.Buffer
	err := htmlPage.Execute(&page, map[string]string{
		"Lang": d.Locale, "Subject": subject, "Intro": intro, "LoginLabel": c.loginLabel, "LoginURL": d.LoginURL,
		"SignIn": signIn, "Expiry": expiry, "Ignore": ignore,
	})
	if err != nil {
		return InviteEmail{}, fmt.Errorf("render invite email: %w", err)
	}
	text := strings.Join([]string{intro, login, signIn, expiry, ignore}, "\n\n") + "\n"
	return InviteEmail{Subject: subject, Text: text, HTML: page.String()}, nil
}
