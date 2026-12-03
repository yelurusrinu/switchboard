package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type Vertex struct {
	Project  string
	Location string
}

func VertexFromEnv() *Vertex {
	p := strings.TrimSpace(os.Getenv("SWITCHBOARD_VERTEX_PROJECT"))
	if p == "" {
		return nil
	}
	l := strings.TrimSpace(os.Getenv("SWITCHBOARD_VERTEX_LOCATION"))
	if l == "" {
		l = "us-central1"
	}
	return &Vertex{Project: p, Location: l}
}

func VertexModel() string {
	if m := strings.TrimSpace(os.Getenv("SWITCHBOARD_VERTEX_MODEL")); m != "" {
		return m
	}
	return "gemini-live-2.5-flash-native-audio"
}

// "global" has no region prefix in its host. On 2026-12-03 gemini-3.8-live was served from asia-south1 and us-central1, not global.
func (v *Vertex) host() string {
	if v.Location == "global" {
		return "aiplatform.googleapis.com"
	}
	return v.Location + "-aiplatform.googleapis.com"
}

func (v *Vertex) LiveURL() string {
	return "wss://" + v.host() + "/ws/google.cloud.aiplatform.v1.LlmBidiService/BidiGenerateContent"
}

func (v *Vertex) ModelResource(model string) string {
	return "projects/" + v.Project + "/locations/" + v.Location + "/publishers/google/models/" + model
}

func (v *Vertex) GenerateContentURL(model string) string {
	return "https://" + v.host() + "/v1/" + v.ModelResource(model) + ":generateContent"
}

var metadataTokenURL = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token"

var tokenCache struct {
	sync.Mutex
	token string
	until time.Time
}

// SetMetadataURL points the token fetch at another server and clears the cache; tests use it.
func SetMetadataURL(u string) func() {
	old := metadataTokenURL
	metadataTokenURL = u
	tokenCache.Lock()
	tokenCache.token = ""
	tokenCache.Unlock()
	return func() {
		metadataTokenURL = old
		tokenCache.Lock()
		tokenCache.token = ""
		tokenCache.Unlock()
	}
}

// AccessToken returns a GCE service-account token, cached until 60s before expiry.
func AccessToken(ctx context.Context) (string, error) {
	tokenCache.Lock()
	defer tokenCache.Unlock()
	if tokenCache.token != "" && time.Now().Before(tokenCache.until) {
		return tokenCache.token, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, metadataTokenURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch Vertex token from metadata server: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch Vertex token from metadata server: %s", res.Status)
	}
	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("decode Vertex token: %w", err)
	}
	if body.AccessToken == "" {
		return "", fmt.Errorf("metadata server returned no access token")
	}
	tokenCache.token = body.AccessToken
	tokenCache.until = time.Now().Add(time.Duration(body.ExpiresIn)*time.Second - 60*time.Second)
	return body.AccessToken, nil
}
