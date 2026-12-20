package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The served guide is the docs file: edit docs/agent-guide.md and copy it
// to server/internal/httpapi/agent-guide.md.
func TestAgentGuideMatchesDocs(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/agent-guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(doc) != agentGuide {
		t.Fatal("server/internal/httpapi/agent-guide.md differs from docs/agent-guide.md: copy the docs file over")
	}
}

// Every MCP tool and agent route the guide relies on is named in it.
func TestAgentGuideNamesEveryTool(t *testing.T) {
	for _, tool := range mcpTools {
		if !strings.Contains(agentGuide, "`"+tool.Name+"`") {
			t.Errorf("guide does not name MCP tool %s", tool.Name)
		}
	}
	for _, path := range []string{"/sit", "/wait", "/act", "/back", "/leave", "/chat", "/agents.md"} {
		if !strings.Contains(agentGuide, path) {
			t.Errorf("guide does not name %s", path)
		}
	}
}

func TestAgentGuideServed(t *testing.T) {
	rec := httptest.NewRecorder()
	agentGuideHandler("https://cards.example.org/")(rec, httptest.NewRequest(http.MethodGet, "/agents.md", nil))
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("guide: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	if strings.Contains(string(body), guideExampleURL) || !strings.Contains(string(body), "https://cards.example.org/mcp") {
		t.Fatal("example address not replaced by the public URL")
	}
}
