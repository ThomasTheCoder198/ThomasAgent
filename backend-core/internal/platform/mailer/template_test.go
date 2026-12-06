package mailer

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type sampleTemplateData struct {
	Name string
	URL  string
}

func TestHTMLTemplate_EscapesHTMLAndCollapsesSubject(t *testing.T) {
	tmpl := MustHTMLTemplate("greeting", `<p>Hi {{.Name}}</p><a href="{{.URL}}">{{.URL}}</a>`,
		func(locale string, d sampleTemplateData) (Content, error) {
			prefix := "Xin chào "
			if locale == "en" {
				prefix = "Hello "
			}
			return Content{
				Subject:  prefix + OneLine(d.Name),
				Text:     prefix + d.Name + "\n" + d.URL,
				HTMLData: d,
			}, nil
		})

	rendered, err := tmpl.Render("en", sampleTemplateData{
		Name: "Alice\r\n<script>alert(1)</script>",
		URL:  "https://app.example.test/login",
	})
	require.NoError(t, err)
	require.Equal(t, "Hello Alice <script>alert(1)</script>", rendered.Subject)
	require.NotContains(t, rendered.HTML, "<script>")
	require.Contains(t, rendered.HTML, "&lt;script&gt;alert(1)&lt;/script&gt;")

	msg := rendered.Message("alice@example.test")
	require.Equal(t, "alice@example.test", msg.To)
	require.NoError(t, msg.Validate())
}

func TestNewHTMLTemplate_RejectsInvalidTemplateAndPropagatesBuildError(t *testing.T) {
	_, err := NewHTMLTemplate("bad", `{{.Unclosed`, func(_ string, _ sampleTemplateData) (Content, error) {
		return Content{}, nil
	})
	require.Error(t, err)

	sentinel := errors.New("boom")
	tmpl := MustHTMLTemplate("fail", `<p>{{.Name}}</p>`, func(_ string, _ sampleTemplateData) (Content, error) {
		return Content{}, sentinel
	})
	_, err = tmpl.Render("vi", sampleTemplateData{})
	require.ErrorIs(t, err, sentinel)
}
