package mailer

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
)

// Rendered holds the localized subject, plain-text, and HTML parts of a rendered email.
type Rendered struct {
	Subject string
	Text    string
	HTML    string
}

// Message addresses the rendered parts to a single recipient.
func (r Rendered) Message(to string) Message {
	return Message{To: to, Subject: r.Subject, Text: r.Text, HTML: r.HTML}
}

// Template renders localized email content from typed data.
type Template[T any] interface {
	Render(locale string, data T) (Rendered, error)
}

// Content is the unescaped subject, plain-text body, and view data a template passes into html/template.
type Content struct {
	Subject  string
	Text     string
	HTMLData any
}

// HTMLTemplate implements Template[T] with html/template escaping built in so interpolated values cannot inject HTML.
type HTMLTemplate[T any] struct {
	name  string
	tmpl  *template.Template
	build func(locale string, data T) (Content, error)
}

// NewHTMLTemplate parses htmlBody with html/template and returns a reusable localized Template[T].
func NewHTMLTemplate[T any](name, htmlBody string, build func(locale string, data T) (Content, error)) (Template[T], error) {
	parsed, err := template.New(name).Parse(htmlBody)
	if err != nil {
		return nil, fmt.Errorf("parse %s html template: %w", name, err)
	}
	return &HTMLTemplate[T]{name: name, tmpl: parsed, build: build}, nil
}

// MustHTMLTemplate is like NewHTMLTemplate but panics on an invalid static template definition.
func MustHTMLTemplate[T any](name, htmlBody string, build func(locale string, data T) (Content, error)) Template[T] {
	t, err := NewHTMLTemplate(name, htmlBody, build)
	if err != nil {
		panic(err)
	}
	return t
}

// Render builds the localized copy and renders the HTML part with automatic escaping.
func (t *HTMLTemplate[T]) Render(locale string, data T) (Rendered, error) {
	c, err := t.build(locale, data)
	if err != nil {
		return Rendered{}, err
	}
	var page bytes.Buffer
	if err := t.tmpl.Execute(&page, c.HTMLData); err != nil {
		return Rendered{}, fmt.Errorf("render %s html: %w", t.name, err)
	}
	return Rendered{Subject: c.Subject, Text: c.Text, HTML: page.String()}, nil
}

// OneLine collapses whitespace and line breaks so untrusted display or org names stay safe inside a Subject header.
func OneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
