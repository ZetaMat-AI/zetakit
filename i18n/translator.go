// Package i18n resolves public messages using request language preferences.
package i18n

import (
	"context"

	"golang.org/x/text/language"
)

// Translator is safe for concurrent requests. Return "" for a missing translation.
type Translator interface {
	Translate(ctx context.Context, key string, params map[string]any) string
}

type languageKey struct{}

// WithAcceptLanguage parses the client's weighted language preferences once.
// Missing and malformed headers leave the existing context unchanged.
func WithAcceptLanguage(ctx context.Context, header string) context.Context {
	if header == "" {
		return ctx
	}
	tags, _, err := language.ParseAcceptLanguage(header)
	if err != nil || len(tags) == 0 {
		return ctx
	}
	return context.WithValue(ctx, languageKey{}, tags)
}

// Languages returns the read-only preferences, highest priority first.
func Languages(ctx context.Context) []language.Tag {
	tags, _ := ctx.Value(languageKey{}).([]language.Tag)
	return tags
}

// Message returns the reviewed fallback if the translator or translation is absent.
func Message(ctx context.Context, t Translator, key, fallback string, params map[string]any) string {
	if t != nil && key != "" {
		if text := t.Translate(ctx, key, params); text != "" {
			return text
		}
	}
	return fallback
}
