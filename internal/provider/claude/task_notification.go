package claude

import (
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ginkcode/agent-sessions/internal/model"
)

type notificationField struct{ name, value string }

// notificationFields reads the harness's XML-like envelope without interpreting
// report Markdown as XML. Ambiguous delimiters fail rather than silently
// discarding content. Strict reading accepts only the names in allowed, and
// repeats only of the names in repeatable. Otherwise any tag name is accepted
// and every field may repeat. Repeated values are joined with "\n" under the
// field's first position.
func notificationFields(s string, strict bool, allowed, repeatable map[string]bool) ([]notificationField, bool) {
	var fields []notificationField
	index := make(map[string]int)
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		if !strings.HasPrefix(s, "<") {
			return nil, false
		}
		end := strings.IndexByte(s, '>')
		if end < 0 {
			return nil, false
		}
		name := s[1:end]
		if !validFieldName(name) || strict && !allowed[name] {
			return nil, false
		}
		at, exists := index[name]
		canRepeat := !strict || repeatable[name]
		if exists && !canRepeat {
			return nil, false
		}
		closeTag := "</" + name + ">"
		body := s[end+1:]
		closeAt := strings.Index(body, closeTag)
		if closeAt < 0 {
			return nil, false
		}
		// A second closing tag makes the end ambiguous. For a field that may
		// repeat, only up to its next opening tag: later ones close the repeats.
		rest := body[closeAt+len(closeTag):]
		if next := strings.Index(rest, "<"+name+">"); canRepeat && next >= 0 {
			rest = rest[:next]
		}
		if strings.Contains(rest, closeTag) {
			return nil, false
		}
		value := strings.TrimSpace(body[:closeAt])
		if exists {
			fields[at].value += "\n" + value
		} else {
			index[name] = len(fields)
			fields = append(fields, notificationField{name, value})
		}
		s = body[closeAt+len(closeTag):]
	}
	return fields, true
}

func validFieldName(name string) bool {
	if name == "" {
		return false
	}
	return strings.IndexFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && !strings.ContainsRune("-_.:", r)
	}) < 0
}

var taskNotificationFields = map[string]bool{
	"task-id": true, "tool-use-id": true, "output-file": true,
	"status": true, "summary": true, "note": true, "result": true, "usage": true,
}

var taskUsageFields = map[string]bool{
	"subagent_tokens": true, "tool_uses": true, "duration_ms": true,
}

// A notification about tasks a previous run left behind lists one task-id
// per task.
var taskRepeatableFields = map[string]bool{"task-id": true}

// orphanMarker starts the internal ID the harness adds to an orphaned-tasks
// summary; its note says such IDs are scan markers, not tasks.
const orphanMarker = "__orphan_summary"

// taskIDs is the task IDs of a notification in order, decoded, without
// duplicates or orphan-summary markers.
func taskIDs(field string) []string {
	var ids []string
	seen := make(map[string]bool)
	for _, id := range strings.Split(field, "\n") {
		id = strings.TrimSpace(html.UnescapeString(id))
		if id == "" || seen[id] || strings.HasPrefix(id, orphanMarker) {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}

// fieldLabel turns a tag name into a heading: "exit-code" is "Exit code".
func fieldLabel(name string) string {
	label := strings.NewReplacer("-", " ", "_", " ").Replace(name)
	r, size := utf8.DecodeRuneInString(label)
	return string(unicode.ToUpper(r)) + label[size:]
}

// fenced wraps text in a code fence longer than any backtick run inside it,
// so log lines keep their breaks and are not read as Markdown.
func fenced(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + text + "\n" + fence
}

// taskNotificationParts recognizes only complete envelopes. An envelope with a
// task-id always comes from Claude Code running a task, so it is recognized
// whatever its fields: unknown ones show under their tag name, and a body that
// cannot be split into fields shows as it is. Without a task-id only the known
// fields are accepted. Field values are entity-decoded once, after parsing, so
// escaped code cannot become delimiters. Report text stays visible in Chat;
// diagnostic notices are Activity/All only.
func taskNotificationParts(text string) ([]model.Part, bool) {
	const openTag, closeTag = "<task-notification>", "</task-notification>"
	var parts []model.Part
	for s := strings.TrimSpace(text); s != ""; {
		if !strings.HasPrefix(s, openTag) {
			return nil, false
		}
		s = s[len(openTag):]
		end := strings.Index(s, closeTag)
		if end < 0 || strings.Contains(s[:end], openTag) {
			return nil, false
		}
		body := s[:end]
		s = strings.TrimSpace(s[end+len(closeTag):])

		envelope, ok := taskEnvelopeParts(body)
		if !ok {
			return nil, false
		}
		if len(parts) > 0 && envelope[0].Kind == model.PartText {
			envelope[0].Text = "---\n\n" + envelope[0].Text
		}
		parts = append(parts, envelope...)
	}
	return parts, len(parts) > 0
}

// taskEnvelopeParts formats the body of one envelope.
func taskEnvelopeParts(body string) ([]model.Part, bool) {
	if fields, ok := notificationFields(body, false, nil, nil); ok && hasField(fields, "task-id") {
		if parts := formatTaskNotification(fields, false); len(parts) > 0 {
			return parts, true
		}
	} else if fields, ok := notificationFields(body, true, taskNotificationFields, taskRepeatableFields); ok {
		parts := formatTaskNotification(fields, true)
		return parts, len(parts) > 0
	}
	if !strings.Contains(body, "<task-id>") {
		return nil, false
	}
	raw := "<task-notification>" + body + "</task-notification>"
	return []model.Part{{Kind: model.PartText, Text: "**Task notification**\n\n" + fenced(strings.TrimSpace(raw))}}, true
}

func hasField(fields []notificationField, name string) bool {
	for _, f := range fields {
		if f.name == name {
			return true
		}
	}
	return false
}

// formatTaskNotification gives the Chat text and the notice of one envelope,
// or nothing when strict reading rejects it.
func formatTaskNotification(fields []notificationField, strict bool) []model.Part {
	values := make(map[string]string, len(fields))
	for _, f := range fields {
		values[f.name] = f.value
	}

	var sections []string
	for _, field := range []struct{ name, label string }{
		{"summary", "Summary"}, {"result", "Result"}, {"note", "Note"},
	} {
		if value := values[field.name]; value != "" {
			sections = append(sections, "**"+field.label+"**\n\n"+html.UnescapeString(value))
		}
	}
	for _, f := range fields {
		if !taskNotificationFields[f.name] && f.value != "" {
			sections = append(sections, "**"+fieldLabel(f.name)+"**\n\n"+fenced(html.UnescapeString(f.value)))
		}
	}
	if strict && len(sections) == 0 && values["status"] == "" {
		return nil
	}
	var parts []model.Part
	if len(sections) > 0 {
		parts = append(parts, model.Part{Kind: model.PartText, Text: strings.Join(sections, "\n\n")})
	}

	sections = nil
	if value := values["status"]; value != "" {
		sections = append(sections, "**Status**\n\n"+html.UnescapeString(value))
	}
	if ids := taskIDs(values["task-id"]); len(ids) == 1 {
		sections = append(sections, "**Task ID**\n\n"+ids[0])
	} else if len(ids) > 1 {
		sections = append(sections, "**Task IDs**\n\n"+strings.Join(ids, ", "))
	}
	for _, field := range []struct{ name, label string }{
		{"tool-use-id", "Tool use ID"}, {"output-file", "Output file"},
	} {
		if value := values[field.name]; value != "" {
			sections = append(sections, "**"+field.label+"**\n\n"+html.UnescapeString(value))
		}
	}
	if usage, exists := values["usage"]; exists {
		details, ok := usageDetails(usage, strict)
		if !ok {
			if strict {
				return nil
			}
			details = []string{html.UnescapeString(usage)}
		}
		if len(details) > 0 && details[0] != "" {
			sections = append(sections, "**Usage**\n\n"+strings.Join(details, " · "))
		}
	}
	if len(sections) > 0 {
		parts = append(parts, model.Part{Kind: model.PartNotice, Text: strings.Join(sections, "\n\n")})
	}
	return parts
}

// usageDetails lists the known usage counters, then any others by tag name.
func usageDetails(usage string, strict bool) ([]string, bool) {
	fields, ok := notificationFields(usage, strict, taskUsageFields, nil)
	if !ok {
		return nil, false
	}
	values := make(map[string]string, len(fields))
	for _, f := range fields {
		values[f.name] = f.value
	}
	var details []string
	for _, field := range []struct{ name, label string }{
		{"subagent_tokens", "Subagent tokens"}, {"tool_uses", "Tool uses"}, {"duration_ms", "Duration (ms)"},
	} {
		if value := values[field.name]; value != "" {
			details = append(details, field.label+": "+html.UnescapeString(value))
		}
	}
	for _, f := range fields {
		if !taskUsageFields[f.name] && f.value != "" {
			details = append(details, f.name+": "+html.UnescapeString(f.value))
		}
	}
	return details, true
}
