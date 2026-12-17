package i18n

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"text/template"

	"go.yaml.in/yaml/v3"
	"golang.org/x/text/language"
)

// Option configures a catalog before any files are loaded.
type Option func(*options)

type options struct {
	dir, fallback string
}

// WithDirectory selects a directory relative to the supplied file system.
func WithDirectory(dir string) Option {
	return func(o *options) { o.dir = dir }
}

// WithDefaultLanguage selects the required fallback catalog (default en-US).
func WithDefaultLanguage(tag string) Option {
	return func(o *options) { o.fallback = tag }
}

type messages map[string]*template.Template

// Catalog contains immutable, precompiled message templates.
type Catalog struct {
	matcher language.Matcher
	locales []messages
}

var _ Translator = (*Catalog)(nil)

// New loads trusted <language>.yaml files from source. Each file is a flat
// mapping of stable keys to public text or Go text templates.
func New(source fs.FS, opts ...Option) (*Catalog, error) {
	cfg := options{dir: ".", fallback: "en-US"}
	for _, apply := range opts {
		if apply != nil {
			apply(&cfg)
		}
	}
	if source == nil {
		return nil, errors.New("i18n: missing language files")
	}
	base, err := language.Parse(cfg.fallback)
	if err != nil {
		return nil, fmt.Errorf("i18n: default language: %w", err)
	}
	entries, err := fs.ReadDir(source, cfg.dir)
	if err != nil {
		return nil, fmt.Errorf("i18n: read directory: %w", err)
	}
	tags := []language.Tag{base}
	locales := []messages{nil}
	seen := make(map[language.Tag]bool)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".yaml") {
			continue
		}
		tag, err := language.Parse(strings.TrimSuffix(name, ".yaml"))
		if err != nil {
			return nil, fmt.Errorf("i18n: %s: %w", name, err)
		}
		if seen[tag] {
			return nil, fmt.Errorf("i18n: duplicate language %s", tag)
		}
		seen[tag] = true
		table, err := load(source, path.Join(cfg.dir, name))
		if err != nil {
			return nil, fmt.Errorf("i18n: %s: %w", name, err)
		}
		if tag == base {
			locales[0] = table
			continue
		}
		tags = append(tags, tag)
		locales = append(locales, table)
	}
	if locales[0] == nil {
		return nil, fmt.Errorf("i18n: missing default language %s", base)
	}
	return &Catalog{matcher: language.NewMatcher(tags, language.PreferSameScript(false)), locales: locales}, nil
}

func load(source fs.FS, name string) (messages, error) {
	data, err := fs.ReadFile(source, name)
	if err != nil {
		return nil, err
	}
	var values map[string]string
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&values); err != nil {
		return nil, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, errors.New("expected one YAML document")
	}
	if len(values) == 0 {
		return nil, errors.New("empty language file")
	}
	table := make(messages, len(values))
	for key, value := range values {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(value) == "" {
			return nil, errors.New("empty key or message")
		}
		t, err := template.New(key).Option("missingkey=error").Parse(value)
		if err != nil {
			return nil, err
		}
		table[key] = t
	}
	return table, nil
}

// Translate tries the negotiated language and then the default. Missing keys
// and missing arguments never return a partially rendered message.
func (c *Catalog) Translate(ctx context.Context, key string, params map[string]any) string {
	_, index, _ := c.matcher.Match(Languages(ctx)...)
	if index != 0 {
		if text := c.locales[index].render(key, params); text != "" {
			return text
		}
	}
	return c.locales[0].render(key, params)
}

func (m messages) render(key string, params map[string]any) string {
	t := m[key]
	if t == nil {
		return ""
	}
	var b strings.Builder
	if err := t.Execute(&b, params); err != nil {
		return ""
	}
	return b.String()
}
