package voice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sync"

	"github.com/coder/websocket"
)

const defaultLiveURL = "wss://generativelanguage.googleapis.com/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent"

var liveURL = defaultLiveURL

type FunctionDecl struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters,omitempty"`
	Behavior    string         `json:"behavior,omitempty"`
}

type Config struct {
	APIKey       string
	Vertex       *Vertex
	Model        string
	Voice        string
	System       string
	Functions    []FunctionDecl
	ResumeHandle string
	Noisy        bool
}

type FunctionCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type Usage struct {
	PromptTokenCount   int `json:"promptTokenCount"`
	ResponseTokenCount int `json:"responseTokenCount"`
	TotalTokenCount    int `json:"totalTokenCount"`
}

type ServerMessage struct {
	SetupComplete *struct{} `json:"setupComplete"`
	ServerContent *struct {
		ModelTurn *struct {
			Parts []struct {
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"modelTurn"`
		Interrupted        bool `json:"interrupted"`
		TurnComplete       bool `json:"turnComplete"`
		GenerationComplete bool `json:"generationComplete"`
		InputTranscription *struct {
			Text         string `json:"text"`
			LanguageCode string `json:"languageCode"`
		} `json:"inputTranscription"`
		OutputTranscription *struct {
			Text         string `json:"text"`
			LanguageCode string `json:"languageCode"`
		} `json:"outputTranscription"`
	} `json:"serverContent"`
	ToolCall *struct {
		FunctionCalls []FunctionCall `json:"functionCalls"`
	} `json:"toolCall"`
	ToolCallCancellation *struct {
		IDs []string `json:"ids"`
	} `json:"toolCallCancellation"`
	GoAway *struct {
		TimeLeft string `json:"timeLeft"`
	} `json:"goAway"`
	SessionResumptionUpdate *struct {
		NewHandle string `json:"newHandle"`
		Resumable bool   `json:"resumable"`
	} `json:"sessionResumptionUpdate"`
	UsageMetadata *Usage `json:"usageMetadata"`
}

// Audio returns the PCM (24 kHz, 16-bit LE) carried by a model turn, if any.
func (m *ServerMessage) Audio() []byte {
	if m.ServerContent == nil || m.ServerContent.ModelTurn == nil {
		return nil
	}
	var out []byte
	for _, p := range m.ServerContent.ModelTurn.Parts {
		if p.InlineData == nil {
			continue
		}
		b, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
		if err == nil {
			out = append(out, b...)
		}
	}
	return out
}

type Session struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func Dial(ctx context.Context, cfg Config) (*Session, error) {
	endpoint := liveURL
	if cfg.Vertex != nil && endpoint == defaultLiveURL {
		endpoint = cfg.Vertex.LiveURL()
	}
	if u := os.Getenv("GEMINI_LIVE_URL"); u != "" {
		endpoint = u
	}
	model := "models/" + cfg.Model
	functions := cfg.Functions
	opts := &websocket.DialOptions{}
	if cfg.Vertex != nil {
		tok, err := AccessToken(ctx)
		if err != nil {
			return nil, err
		}
		opts.HTTPHeader = http.Header{"Authorization": {"Bearer " + tok}}
		model = cfg.Vertex.ModelResource(cfg.Model)
		// Vertex FunctionDeclaration has no "behavior" field; the setup is rejected if it is sent.
		functions = make([]FunctionDecl, len(cfg.Functions))
		for i, f := range cfg.Functions {
			f.Behavior = ""
			functions[i] = f
		}
	} else {
		if cfg.APIKey == "" {
			return nil, fmt.Errorf("no Gemini API key is set")
		}
		endpoint += "?key=" + url.QueryEscape(cfg.APIKey)
	}
	conn, _, err := websocket.Dial(ctx, endpoint, opts)
	if err != nil {
		return nil, fmt.Errorf("connect to Gemini Live: %w", err)
	}
	conn.SetReadLimit(32 << 20)
	s := &Session{conn: conn}

	resumption := map[string]any{}
	if cfg.ResumeHandle != "" {
		resumption["handle"] = cfg.ResumeHandle
	}
	setup := map[string]any{
		"model":                    model,
		"systemInstruction":        map[string]any{"parts": []map[string]string{{"text": cfg.System}}},
		"inputAudioTranscription":  map[string]any{},
		"outputAudioTranscription": map[string]any{},
		"contextWindowCompression": map[string]any{"slidingWindow": map[string]any{}},
		"sessionResumption":        resumption,
	}
	vad := map[string]any{"silenceDurationMs": 500}
	if cfg.Noisy {
		vad = map[string]any{"silenceDurationMs": 800, "startOfSpeechSensitivity": "START_SENSITIVITY_LOW", "endOfSpeechSensitivity": "END_SENSITIVITY_LOW", "prefixPaddingMs": 300}
	}
	setup["realtimeInputConfig"] = map[string]any{"automaticActivityDetection": vad}
	gen := map[string]any{"responseModalities": []string{"AUDIO"}}
	if cfg.Voice != "" {
		gen["speechConfig"] = map[string]any{"voiceConfig": map[string]any{"prebuiltVoiceConfig": map[string]any{"voiceName": cfg.Voice}}}
	}
	setup["generationConfig"] = gen
	if len(functions) > 0 {
		setup["tools"] = []map[string]any{{"functionDeclarations": functions}}
	}
	if err := s.send(ctx, map[string]any{"setup": setup}); err != nil {
		conn.CloseNow()
		return nil, err
	}
	return s, nil
}

// SetEndpoint points Dial at another server; tests use it for a stand-in Live API.
func SetEndpoint(u string) func() {
	old := liveURL
	liveURL = u
	return func() { liveURL = old }
}

func (s *Session) send(ctx context.Context, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn.Write(ctx, websocket.MessageText, b)
}

func (s *Session) SendAudio(ctx context.Context, pcm16k []byte) error {
	return s.send(ctx, map[string]any{"realtimeInput": map[string]any{
		"audio": map[string]string{"data": base64.StdEncoding.EncodeToString(pcm16k), "mimeType": "audio/pcm;rate=16000"},
	}})
}

func (s *Session) SendImage(ctx context.Context, jpeg []byte) error {
	return s.send(ctx, map[string]any{"realtimeInput": map[string]any{
		"video": map[string]string{"data": base64.StdEncoding.EncodeToString(jpeg), "mimeType": "image/jpeg"},
	}})
}

func (s *Session) SendText(ctx context.Context, text string) error {
	return s.send(ctx, map[string]any{"realtimeInput": map[string]any{"text": text}})
}

func (s *Session) EndAudio(ctx context.Context) error {
	return s.send(ctx, map[string]any{"realtimeInput": map[string]any{"audioStreamEnd": true}})
}

type FunctionResponse struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

func (s *Session) SendToolResponses(ctx context.Context, rs []FunctionResponse) error {
	return s.send(ctx, map[string]any{"toolResponse": map[string]any{"functionResponses": rs}})
}

func (s *Session) Read(ctx context.Context) (*ServerMessage, error) {
	_, b, err := s.conn.Read(ctx)
	if err != nil {
		return nil, err
	}
	var m ServerMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("decode Gemini message: %w", err)
	}
	return &m, nil
}

func (s *Session) Close() { _ = s.conn.Close(websocket.StatusNormalClosure, "") }
