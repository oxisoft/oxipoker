package httpapi

import (
	_ "embed"
	"net/http"
	"strings"
)

// agentGuide is docs/agent-guide.md, the guide written for AI models that
// play (a test keeps this copy equal to the docs file). Served at /agents.md
// with the example address replaced by this server's public URL.
//
//go:embed agent-guide.md
var agentGuide string

const guideExampleURL = "https://poker.example.com"

func agentGuideHandler(publicURL string) http.HandlerFunc {
	body := agentGuide
	if u := strings.TrimRight(strings.TrimSpace(publicURL), "/"); strings.HasPrefix(u, "http") {
		body = strings.ReplaceAll(body, guideExampleURL, u)
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write([]byte(body))
	}
}
