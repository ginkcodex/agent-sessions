package claude

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ginkcode/agent-sessions/internal/model"
)

const completedNotification = `<task-notification>
<task-id>agent-123</task-id>
<tool-use-id>call-123</tool-use-id>
<output-file>/tmp/tasks/agent-123.output</output-file>
<status>completed</status>
<summary>Agent "Review setup wrapper safety" finished</summary>
<note>The same task-id may notify more than once.</note>
<result>Report delivered separately.

` + "```xml\n&lt;Directory name=\"A &amp; B\" /&gt;\n```" + `
</result>
<usage><subagent_tokens>35364</subagent_tokens><tool_uses>19</tool_uses><duration_ms>145812</duration_ms></usage>
</task-notification>`

func TestTaskNotificationText(t *testing.T) {
	t.Parallel()
	parts, ok := taskNotificationParts("\n" + completedNotification + "\n")
	if !ok {
		t.Fatal("notification not recognized")
	}
	if len(parts) != 2 || parts[0].Kind != model.PartText || parts[1].Kind != model.PartNotice {
		t.Fatalf("unexpected parts: %+v", parts)
	}
	got := parts[0].Text
	wantChat := "**Summary**\n\nAgent \"Review setup wrapper safety\" finished\n\n**Result**\n\nReport delivered separately.\n\n```xml\n<Directory name=\"A & B\" />\n```\n\n**Note**\n\nThe same task-id may notify more than once."
	if got != wantChat {
		t.Fatalf("chat text = %q; want %q", got, wantChat)
	}
	got = parts[1].Text
	for _, want := range []string{
		"**Status**\n\ncompleted",
		"**Task ID**\n\nagent-123", "**Tool use ID**\n\ncall-123",
		"**Output file**\n\n/tmp/tasks/agent-123.output",
		"Subagent tokens: 35364 · Tool uses: 19 · Duration (ms): 145812",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "<task-notification>") {
		t.Fatal("raw envelope in formatted text")
	}
}

func TestTaskNotificationVariants(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"completed", "failed", "interrupted"} {
		t.Run(status, func(t *testing.T) {
			text := "<task-notification><status>" + status + "</status><summary>Background command finished</summary></task-notification>"
			got, ok := taskNotificationParts(text)
			if !ok || len(got) != 2 || got[0].Text != "**Summary**\n\nBackground command finished" || got[1].Kind != model.PartNotice || got[1].Text != "**Status**\n\n"+status {
				t.Fatalf("got %+v, %v", got, ok)
			}
		})
	}
	for _, body := range []string{
		"<result>raw <tag> & text</result>",
		"<note>Report delivered separately.</note>",
		"<summary>Done</summary>",
		"<result>&amp;lt;version&amp;gt;</result>",
	} {
		got, ok := taskNotificationParts("<task-notification>" + body + "</task-notification>")
		if !ok {
			t.Fatalf("not recognized: %s", body)
		}
		if strings.Contains(body, "&amp;lt;") && !strings.Contains(got[0].Text, "&lt;version&gt;") {
			t.Fatalf("entities decoded more than once: %+v", got)
		}
	}
	statusOnly, ok := taskNotificationParts("<task-notification><status>failed</status></task-notification>")
	if !ok || len(statusOnly) != 1 || statusOnly[0].Kind != model.PartNotice {
		t.Fatalf("status-only notification: %+v, %v", statusOnly, ok)
	}
	got, ok := taskNotificationParts(completedNotification + "\n" + completedNotification)
	if !ok || len(got) != 4 || !strings.Contains(got[0].Text, "**Summary**") || !strings.HasPrefix(got[2].Text, "---\n\n**Summary**") {
		t.Fatalf("repeated notifications lost: %+v, %v", got, ok)
	}
}

// Written when a run starts after the previous one left background tasks
// running: one task-id per task, plus the harness's own marker ID.
const orphanNotification = `<task-notification>
<task-id>task-aaa</task-id>
<task-id>task-bbb</task-id>
<task-id>task-ccc</task-id>
<task-id>__orphan_summary__:shell</task-id>
<status>stopped</status>
<summary>3 background shell command tasks didn't finish before the previous session ended. Task ids: task-aaa, task-bbb, task-ccc.</summary>
<note>No completion record was found for them in the previous session. Task ids in this notification beginning with "__orphan_summary" are internal scan markers, not tasks.</note>
</task-notification>`

func TestTaskNotificationOrphanedTasks(t *testing.T) {
	t.Parallel()
	parts, ok := taskNotificationParts(orphanNotification)
	if !ok || len(parts) != 2 || parts[0].Kind != model.PartText || parts[1].Kind != model.PartNotice {
		t.Fatalf("orphan notification: %+v, %v", parts, ok)
	}
	if !strings.HasPrefix(parts[0].Text, "**Summary**\n\n3 background shell command tasks") || !strings.Contains(parts[0].Text, "**Note**\n\nNo completion record") {
		t.Fatalf("chat text = %q", parts[0].Text)
	}
	if want := "**Status**\n\nstopped\n\n**Task IDs**\n\ntask-aaa, task-bbb, task-ccc"; parts[1].Text != want {
		t.Fatalf("notice = %q; want %q", parts[1].Text, want)
	}

	for _, tc := range []struct{ ids, want string }{
		{"<task-id>one</task-id>", "**Status**\n\nstopped\n\n**Task ID**\n\none"},
		{"<task-id>one</task-id><task-id> one </task-id>", "**Status**\n\nstopped\n\n**Task ID**\n\none"},
		{"<task-id>a&amp;b</task-id><task-id>c</task-id>", "**Status**\n\nstopped\n\n**Task IDs**\n\na&b, c"},
		{"<task-id>__orphan_summary__:shell</task-id>", "**Status**\n\nstopped"},
	} {
		got, ok := taskNotificationParts("<task-notification>" + tc.ids + "<status>stopped</status><summary>s</summary></task-notification>")
		if !ok || len(got) != 2 || got[1].Text != tc.want {
			t.Errorf("%s: got %+v, %v; want notice %q", tc.ids, got, ok, tc.want)
		}
	}
}

// Written by the Monitor tool for each batch of watched lines: no status, and
// an event field the other notifications do not have.
const monitorNotification = `<task-notification>
<task-id>mon-1</task-id>
<summary>Monitor event: "Install progress"</summary>
<event>[2026-12-20 18:45:30] Installing update...
[2026-12-20 18:45:36] Update complete &amp; launching...</event>
</task-notification>`

func TestTaskNotificationMonitorEvent(t *testing.T) {
	t.Parallel()
	parts, ok := taskNotificationParts(monitorNotification)
	if !ok || len(parts) != 2 || parts[0].Kind != model.PartText || parts[1].Kind != model.PartNotice {
		t.Fatalf("monitor notification: %+v, %v", parts, ok)
	}
	wantChat := "**Summary**\n\nMonitor event: \"Install progress\"\n\n**Event**\n\n```\n[2026-12-20 18:45:30] Installing update...\n[2026-12-20 18:45:36] Update complete & launching...\n```"
	if parts[0].Text != wantChat {
		t.Fatalf("chat text = %q; want %q", parts[0].Text, wantChat)
	}
	if parts[1].Text != "**Task ID**\n\nmon-1" {
		t.Fatalf("notice = %q", parts[1].Text)
	}
}

// Any envelope with a task-id comes from Claude Code running a task, so it is
// an assistant notification whatever its fields.
func TestTaskNotificationAnyFieldsWithTaskID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, body, chat, notice string }{
		{"task id only", "<task-id>123</task-id>", "", "**Task ID**\n\n123"},
		{"unknown field", "<task-id>1</task-id><exit-code>2</exit-code><summary>s</summary>", "**Summary**\n\ns\n\n**Exit code**\n\n```\n2\n```", "**Task ID**\n\n1"},
		{"backticks in field", "<task-id>1</task-id><log>a ``` b</log>", "**Log**\n\n````\na ``` b\n````", "**Task ID**\n\n1"},
		{"repeated status", "<task-id>1</task-id><status>stopped</status><status>failed</status>", "", "**Status**\n\nstopped\nfailed\n\n**Task ID**\n\n1"},
		{"unknown usage", "<task-id>1</task-id><usage><tool_uses>2</tool_uses><new_counter>3</new_counter></usage>", "", "**Task ID**\n\n1\n\n**Usage**\n\nTool uses: 2 · new_counter: 3"},
		{"text usage", "<task-id>1</task-id><usage>12 tokens</usage>", "", "**Task ID**\n\n1\n\n**Usage**\n\n12 tokens"},
		{"stray close tag", "<task-id>a</task-id> b</task-id><status>stopped</status>", "**Task notification**\n\n```\n<task-notification><task-id>a</task-id> b</task-id><status>stopped</status></task-notification>\n```", ""},
		{"ambiguous field", "<task-id>a</task-id><summary>x</task-id></summary>", "**Task notification**\n\n```\n<task-notification><task-id>a</task-id><summary>x</task-id></summary></task-notification>\n```", ""},
		{"marker only", "<task-id>__orphan_summary__:shell</task-id>", "**Task notification**\n\n```\n<task-notification><task-id>__orphan_summary__:shell</task-id></task-notification>\n```", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts, ok := taskNotificationParts("<task-notification>" + tc.body + "</task-notification>")
			if !ok {
				t.Fatal("not recognized")
			}
			var chat, notice string
			for _, p := range parts {
				if p.Kind == model.PartText {
					chat = p.Text
				} else {
					notice = p.Text
				}
			}
			if chat != tc.chat || notice != tc.notice {
				t.Fatalf("chat = %q, notice = %q; want %q, %q", chat, notice, tc.chat, tc.notice)
			}
		})
	}
	got, ok := taskNotificationParts(monitorNotification + "\n" + completedNotification)
	if !ok || len(got) != 4 || !strings.HasPrefix(got[2].Text, "---\n\n**Summary**") {
		t.Fatalf("monitor then completed: %+v, %v", got, ok)
	}
}

func TestTaskNotificationFallback(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		"", "Please explain " + completedNotification,
		"```xml\n" + completedNotification + "\n```",
		completedNotification + "\nMy question",
		strings.TrimSuffix(completedNotification, "</task-notification>"),
		"<task-notification><summary>done</summary><unknown>keep me</unknown></task-notification>",
		"<task-notification><summary>one</summary><summary>two</summary></task-notification>",
		"<task-notification><summary>done</summary><usage><tool_uses>1</tool_uses><tool_uses>2</tool_uses></usage></task-notification>",
		"<task-notification><result>code </result> example</result></task-notification>",
		"<task-notification><result>missing end</task-notification>",
		"<task-notification><summary>done</summary><usage><new>1</new></usage></task-notification>",
		"<task-notification><summary>a</summary></task-id><unknown>b</unknown></task-notification>",
		"<task-notification><task-id>1</task-id></task-notification> and my question",
		"<task-notification><task-id>1</task-id></task-notification><task-notification><unknown>x</unknown></task-notification>",
	} {
		if got, ok := taskNotificationParts(text); ok || got != nil {
			t.Errorf("unexpected normalization of %q: %+v", text, got)
		}
	}
}

func TestLoadTaskNotificationFixture(t *testing.T) {
	t.Parallel()
	tx := loadFixture(t, "task_notification")
	if len(tx.Messages) != 5 {
		t.Fatalf("messages = %d, want 5 (queue copies ignored)", len(tx.Messages))
	}
	for i, want := range []model.Role{model.RoleUser, model.RoleAssistant, model.RoleAssistant, model.RoleAssistant, model.RoleUser} {
		if tx.Messages[i].Role != want || tx.Messages[i].IsMeta {
			t.Errorf("message %d has role %s, meta %v", i, tx.Messages[i].Role, tx.Messages[i].IsMeta)
		}
	}
	if !strings.Contains(tx.Messages[2].Parts[0].Text, "No defects found.") || !strings.Contains(tx.Messages[3].Parts[0].Text, "finished again") {
		t.Fatal("repeated task notifications lost")
	}
}

func TestLoadTaskNotification(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		content any
		meta    bool
		want    model.Role
	}{
		{"string", completedNotification, false, model.RoleAssistant},
		{"orphaned tasks", orphanNotification, false, model.RoleAssistant},
		{"monitor event", monitorNotification, false, model.RoleAssistant},
		{"meta", completedNotification, true, model.RoleAssistant},
		{"blocks", []map[string]any{{"type": "text", "text": completedNotification}, {"type": "text", "text": ""}}, false, model.RoleAssistant},
		{"mixed prose", []map[string]any{{"type": "text", "text": completedNotification}, {"type": "text", "text": "My question"}}, false, model.RoleUser},
		{"mixed image", []map[string]any{{"type": "text", "text": completedNotification}, {"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": "aGVsbG8="}}}, false, model.RoleUser},
		{"mixed tool result", []map[string]any{{"type": "text", "text": completedNotification}, {"type": "tool_result", "tool_use_id": "call-1", "content": "result"}}, false, model.RoleUser},
		{"ordinary user", "Explain this notification", false, model.RoleUser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var l loader
			// A pending call also verifies tool-result pairing in mixed records.
			l.record([]byte(`{"type":"assistant","message":{"id":"parent","content":[{"type":"tool_use","id":"call-1","name":"Bash","input":{}}]}}`), 0, 1)
			record := map[string]any{"type": "user", "timestamp": "2026-11-01T10:00:00Z", "isMeta": tc.meta, "isSidechain": true, "message": map[string]any{"role": "user", "content": tc.content}}
			data, err := json.Marshal(record)
			if err != nil {
				t.Fatal(err)
			}
			l.record(data, 100, 2)
			if l.store.Len() != 2 {
				t.Fatalf("messages = %d", l.store.Len())
			}
			msg := l.store.At(1)
			if msg.Role != tc.want || !msg.IsSidechain || msg.Time.IsZero() {
				t.Fatalf("unexpected message: %+v", msg)
			}
			if tc.want == model.RoleAssistant && (msg.IsMeta || msg.Model != "" || msg.Tokens != (model.TokenUsage{})) {
				t.Fatalf("notification acquired model/meta/usage: %+v", msg)
			}
			if tc.name == "mixed tool result" && l.store.At(0).Parts[0].Tool.Output != "result" {
				t.Fatal("tool result pairing lost")
			}
			// A later chunk belongs to the original parent, not the notification.
			l.record([]byte(`{"type":"assistant","message":{"id":"parent","content":[{"type":"text","text":"Parent answer"}]}}`), 200, 3)
			if l.store.Len() != 2 || len(l.store.At(0).Parts) != 2 {
				t.Fatal("notification changed assistant coalescing")
			}
		})
	}
}
