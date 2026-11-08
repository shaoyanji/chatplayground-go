package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/shaoyanji/chatplayground-go/pkg/auth"
)

// DefaultBaseURL is the web app that serves the model catalog, the chat route
// and the file endpoint. Overridable for tests and for relays.
const DefaultBaseURL = "https://web.chatplayground.ai"

const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"

// BaseURL returns the ChatPlayground origin to talk to.
func BaseURL() string {
	if v := strings.TrimRight(os.Getenv("CHATPLAYGROUND_BASE_URL"), "/"); v != "" {
		return v
	}
	return DefaultBaseURL
}

var (
	catalogMu     sync.Mutex
	catalog       []ModelInfo
	catalogExpiry time.Time
)

// FetchCatalog reads the public model list. It needs no token: the web app
// serves it to anyone, which is why discovery works before login.
func FetchCatalog(ctx context.Context) ([]ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, BaseURL()+"/api/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("model catalog: status %d", resp.StatusCode)
	}
	var models []ModelInfo
	if err := json.NewDecoder(resp.Body).Decode(&models); err != nil {
		return nil, err
	}
	return models, nil
}

func cachedCatalog(ctx context.Context) []ModelInfo {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	if len(catalog) > 0 && time.Now().Before(catalogExpiry) {
		return catalog
	}
	models, err := FetchCatalog(ctx)
	if err != nil {
		return catalog
	}
	catalog = models
	catalogExpiry = time.Now().Add(10 * time.Minute)
	return catalog
}

// ResolveSlug maps an OpenAI-style model id onto the slug the web app routes
// on. The catalog is authoritative: ids are retired without notice, and the
// chat route only accepts the slug it lists.
func ResolveSlug(ctx context.Context, model string) string {
	want := strings.ToLower(strings.TrimSpace(model))
	models := cachedCatalog(ctx)
	for _, m := range models {
		if strings.ToLower(m.Slug) == want || strings.ToLower(m.BotID) == want || strings.ToLower(m.ModelName) == want {
			return m.Slug
		}
	}
	if want != "" {
		for _, m := range models {
			if strings.Contains(strings.ToLower(m.Slug), want) {
				return m.Slug
			}
		}
		return model
	}
	return "gemini-3.8-flash-l"
}

// newSubmissionID is the idempotency key the route requires: a v4 UUID, one per
// message, so a retried request is not charged twice.
func newSubmissionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// chatBody is the whole request the route accepts: a slug, a submission id, the
// new message text, and the conversation to continue. Unknown keys are rejected,
// so nothing else belongs here.
func chatBody(slug, text, conversationID string) []byte {
	payload := map[string]any{
		"modelSlug":    slug,
		"submissionId": newSubmissionID(),
		"message":      map[string]string{"text": text},
	}
	if conversationID != "" {
		payload["conversationId"] = conversationID
	}
	body, _ := json.Marshal(payload)
	return body
}

func (c *Client) postChat(ctx context.Context, body []byte, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, BaseURL()+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Cookie", "__session="+token)
	req.Header.Set("Origin", BaseURL())
	req.Header.Set("Referer", BaseURL()+"/")
	req.Header.Set("User-Agent", userAgent)
	return c.HTTPClient.Do(req)
}

// refreshToken uses the pure-REST Clerk refresh. The browser helper is a Node
// script with a hardcoded Windows path, so the server never falls back to it:
// on a headless host it cannot work, and a missing runtime must not be the
// difference between a clear 401 and a hang.
func refreshToken(c *Client, current string) (string, error) {
	data := &auth.AuthData{Token: current, SessionCookie: current}
	if stored, err := auth.ReadAuth(); err == nil {
		data = stored
	}
	return auth.RefreshClerkTokenREST(data)
}

// streamChat sends one message and reads the reply back. The route answers an
// SSE stream of typed events; the text is the `delta` of each `text-delta`, and
// the conversation to continue is on the `start` event's metadata.
func streamChat(ctx context.Context, c *Client, slug, conversationID, text string, onChunk func(string)) (string, string, error) {
	token := c.Token
	if token == "" {
		t, err := auth.GetValidToken()
		if err != nil {
			return "", conversationID, err
		}
		token = t
	}

	body := chatBody(slug, text, conversationID)
	resp, err := c.postChat(ctx, body, token)
	if err != nil {
		return "", conversationID, err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		resp.Body.Close()
		fresh, rerr := refreshToken(c, token)
		if rerr != nil || fresh == "" {
			return "", conversationID, fmt.Errorf("authentication expired (401); run 'cpg refresh'")
		}
		c.Token = fresh
		if resp, err = c.postChat(ctx, body, fresh); err != nil {
			return "", conversationID, err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", conversationID, fmt.Errorf("chatplayground error %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var reply strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}
		var event struct {
			Type      string `json:"type"`
			Delta     string `json:"delta"`
			ErrorText string `json:"errorText"`
			Metadata  struct {
				ConversationID string `json:"conversationId"`
			} `json:"messageMetadata"`
		}
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			continue
		}
		switch event.Type {
		case "start":
			if event.Metadata.ConversationID != "" {
				conversationID = event.Metadata.ConversationID
			}
		case "text-delta":
			if event.Delta != "" {
				reply.WriteString(event.Delta)
				if onChunk != nil {
					onChunk(event.Delta)
				}
			}
		case "error":
			if event.ErrorText != "" {
				return reply.String(), conversationID, fmt.Errorf("chatplayground: %s", event.ErrorText)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return reply.String(), conversationID, err
	}
	return reply.String(), conversationID, nil
}

// Chat sends a conversation and streams the reply text back. The thread lives
// server side under a conversation id, so only the new text is sent: the route
// takes one message, not a transcript.
func Chat(ctx context.Context, c *Client, model string, messages []Message, onChunk func(string)) (string, error) {
	parts := make([]string, 0, len(messages))
	for _, m := range messages {
		if s, ok := m.Content.(string); ok && s != "" {
			parts = append(parts, s)
		}
	}
	text, conversationID, err := streamChat(ctx, c, ResolveSlug(ctx, model), c.ChatID, strings.Join(parts, "\n\n"), onChunk)
	c.ChatID = conversationID
	return text, err
}
