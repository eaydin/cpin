package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPinForSession(t *testing.T) {
	setup(t) // pins x1 (q3-report), x2 (api-logs), agent web-research
	p := os.Getenv("CPIN_DB")
	for sid, want := range map[string]string{
		"x1":           "q3-report",
		"x2":           "api-logs",
		"web-research": "", // agents are not sessions
		"nope":         "",
		"":             "",
	} {
		if got := pinForSession(p, sid); got != want {
			t.Errorf("pinForSession(%q) = %q, want %q", sid, got, want)
		}
	}
}

func TestPinForSessionNoDB(t *testing.T) {
	p := filepath.Join(t.TempDir(), "missing", "pins.db")
	if got := pinForSession(p, "x1"); got != "" {
		t.Fatalf("got %q", got)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("status must not create the database")
	}
}

func TestSessionFromStdin(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "in")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString(`{"session_id":"abc-123","model":{"display_name":"Opus"}}`)
	f.Seek(0, 0)
	if got := sessionFromStdin(f); got != "abc-123" {
		t.Fatalf("got %q", got)
	}
}

func TestAddStatusLine(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"missing", "", "{\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \"cpin status\"\n  }\n}\n"},
		{"empty object", "{}\n", "{\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \"cpin status\"\n  }\n}\n"},
		{"keeps the rest", "{\n  \"theme\": \"dark\",\n  \"x\": [1, 2]\n}\n",
			"{\n  \"theme\": \"dark\",\n  \"x\": [1, 2],\n  \"statusLine\": {\n    \"type\": \"command\",\n    \"command\": \"cpin status\"\n  }\n}\n"},
	} {
		out, existing, err := addStatusLine([]byte(tc.in), "cpin status")
		if err != nil || existing != "" || string(out) != tc.want {
			t.Errorf("%s: got %q, %q, %v", tc.name, out, existing, err)
		}
	}
}

func TestAddStatusLineKeepsExisting(t *testing.T) {
	out, existing, err := addStatusLine([]byte(`{"statusLine":{"type":"command","command":"my-line.sh"}}`), "cpin status")
	if err != nil || out != nil || existing != "my-line.sh" {
		t.Fatalf("got %q, %q, %v", out, existing, err)
	}
	for _, bad := range []string{`{"a":1,}`, `[1]`, `{"statusLine": null}`} {
		if _, _, err := addStatusLine([]byte(bad), "cpin status"); err == nil {
			t.Errorf("%s: want an error", bad)
		}
	}
}

func TestSetupStatusLineEndToEnd(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	p := filepath.Join(dir, "settings.json")
	os.WriteFile(p, []byte("{\n  \"model\": \"opus\"\n}\n"), 0o600)
	cmdSetupStatusLine()
	b, _ := os.ReadFile(p)
	var s struct {
		Model      string
		StatusLine struct{ Type, Command string } `json:"statusLine"`
	}
	if err := json.Unmarshal(b, &s); err != nil || s.Model != "opus" || s.StatusLine.Type != "command" || !strings.HasSuffix(s.StatusLine.Command, "status") {
		t.Fatalf("settings: %s (%v)", b, err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("mode changed to %v", st.Mode().Perm())
	}
	if bak, _ := os.ReadFile(p + ".cpin-backup"); string(bak) != "{\n  \"model\": \"opus\"\n}\n" {
		t.Errorf("backup: %q", bak)
	}
	cmdSetupStatusLine() // second run: already set, file unchanged
	if b2, _ := os.ReadFile(p); string(b2) != string(b) {
		t.Error("second run changed the file")
	}
}
