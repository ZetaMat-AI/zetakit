package main

import (
	"strconv"
	"strings"
)

func (svc inboundService) guidePath() string {
	return "internal/modules/" + svc.Name + "/AGENTS.md"
}

// UseCasePath is shared by the starter writer and the module instructions.
func (op operation) UseCasePath() string {
	return "application/" + op.Package + "/" + methodFile(op.Name)
}

// Guide renders the validated rule tree as data inside a Markdown code span.
func (r accessRule) Guide() string {
	if r.Kind == "rules" {
		branches := make([]string, len(r.Rules))
		for i, branch := range r.Rules {
			branches[i] = branch.Guide()
		}
		return strings.Join(branches, " OR ")
	}
	text := r.Kind
	if len(r.Codes) > 0 {
		codes := make([]string, len(r.Codes))
		for i, code := range r.Codes {
			codes[i] = guideValue(code)
		}
		text += "(" + strings.Join(codes, ", ") + ")"
	}
	if r.Audience != "" {
		return guideValue(r.Audience) + " → " + text
	}
	return text
}

func guideValue(value string) string {
	// Permission codes can contain table separators and Markdown delimiters.
	s := strings.ReplaceAll(strconv.Quote(value), "`", `\u0060`)
	return strings.ReplaceAll(s, "|", `\u007c`)
}
